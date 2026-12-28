package desktop

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vivaheadless "github.com/vivaui/viva/headless"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func writeTestAvatarPNG(t *testing.T, dir, name string, c color.RGBA) string {
	t.Helper()
	path := filepath.Join(dir, name)
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func updateTestState(h *shellTestHarness, fn func(*domain.State)) {
	s := h.backend.Snapshot()
	fn(&s)
	s.Revision++
	h.backend.setState(s)
	h.wake()
}

func TestPhase1UXPolishRecallReedit(t *testing.T) {
	state := shellTestState(t)
	now := time.Now()
	state.Messages = append(state.Messages,
		domain.Message{
			ID: "msg-own-recall", ConversationID: "conv-group", SenderID: state.Self.ID,
			Kind: "text", Text: "下午三点评审方案", Status: "sent", CreatedAt: now.Add(-15 * time.Second),
		},
		domain.Message{
			ID: "msg-peer-recalled", ConversationID: "conv-group", SenderID: "peer-a",
			Kind: "text", Text: "", Recalled: true, CreatedAt: now.Add(-10 * time.Second),
		},
	)
	h := newShellTestHarness(t, state)
	h.ui.selected = "conv-group"
	h.ui.refresh()
	h.wake()

	// Right-click own message -> click Recall -> cached in recalledText & command submitted.
	hit, ok := h.findHit(h.ui.messageIDs["msg-own-recall"])
	if !ok {
		t.Fatal("own message bubble hit missing")
	}
	if err := h.driver.ClickButton(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.clickID(h.ui.ids.messageMenuRecall)
	cmd, found := findShellCommand(h.backend.commandLog(), domain.RecallMessage)
	if !found || cmd.MessageID != "msg-own-recall" {
		t.Fatalf("expected RecallMessage command for msg-own-recall, got %+v", cmd)
	}
	if got := h.ui.recalledText["msg-own-recall"]; got != "下午三点评审方案" {
		t.Fatalf("recalledText = %q, want original text", got)
	}

	// Simulate backend marking the message recalled.
	updateTestState(h, func(s *domain.State) {
		for i := range s.Messages {
			if s.Messages[i].ID == "msg-own-recall" {
				s.Messages[i].Recalled = true
				s.Messages[i].Text = ""
			}
		}
	})

	if !h.hasText("重新编辑") {
		t.Fatal("recalled own text message did not render 重新编辑 button")
	}
	reeditID := h.ui.recalledReeditIDs["msg-own-recall"]
	if !h.hasHit(reeditID) {
		t.Fatal("recalled own text message missing re-edit hit target")
	}
	// Peer's recalled message must NOT have a re-edit button or registered ID.
	if !h.ui.recalledReeditIDs["msg-peer-recalled"].IsZero() {
		t.Fatal("incoming recalled message must not register a re-edit ID")
	}
	reeditCount := 0
	for _, txt := range h.snapshot().Texts {
		if txt.Value == "重新编辑" {
			reeditCount++
		}
	}
	if reeditCount != 1 {
		t.Fatalf("expected exactly 1 重新编辑 label (own recalled message only), got %d", reeditCount)
	}
	requireShellLayout(t, h.snapshot())

	// Click 重新编辑 -> fills empty composer.
	h.clickID(reeditID)
	if got := h.ui.chatEditor.String(); got != "下午三点评审方案" {
		t.Fatalf("composer after re-edit = %q, want 下午三点评审方案", got)
	}

	// Click 重新编辑 again while composer already has text -> appends on a new line.
	h.ui.setChatEditorText("补充：")
	h.wake()
	h.clickID(reeditID)
	if got := h.ui.chatEditor.String(); got != "补充：\n下午三点评审方案" {
		t.Fatalf("composer after append re-edit = %q, want appended text", got)
	}

	// Lock app -> clears in-memory recalled text cache immediately.
	updateTestState(h, func(s *domain.State) { s.Locked = true })
	if len(h.ui.recalledText) != 0 {
		t.Fatalf("recalledText not cleared on lock: %+v", h.ui.recalledText)
	}
	updateTestState(h, func(s *domain.State) { s.Locked = false })
	if h.hasText("重新编辑") {
		t.Fatal("重新编辑 still visible after unlock (in-memory cache must stay cleared)")
	}
}

func TestPhase1UXPolishMentionsAndOwnerAll(t *testing.T) {
	// 1. Parser edge cases: @所有人, @all, space-containing name, group nick, skip emails.
	spans := findMessageMentions(nil, "你好 @所有人 请联系 user@example.com 以及 @Alice Chen 和 @张工!", "Alice Chen", "张工")
	if len(spans) != 3 {
		t.Fatalf("expected 3 mention spans, got %+v", spans)
	}
	if !spans[0].isSelf || !spans[1].isSelf || !spans[2].isSelf {
		t.Fatalf("expected all 3 spans to match self/all, got %+v", spans)
	}

	// 2. Owner sees @所有人 at top of mention autocomplete; non-owner does not.
	state := shellTestState(t)
	now := time.Now()
	// Add a second group where self is NOT owner and has an unread @所有人 message.
	state.Groups = append(state.Groups, domain.Group{
		ID: "group-2", Name: "研发同步群", OwnerID: "peer-a",
		Members: []string{"peer-a", "peer-b", state.Self.ID},
	})
	state.Conversations = append(state.Conversations, domain.Conversation{
		ID: "conv-group-2", Kind: "group", GroupID: "group-2", Title: "研发同步群",
		Preview: "@所有人 明早十点发布", Unread: 1, UpdatedAt: now.Add(-2 * time.Minute), Opened: true,
	})
	state.Messages = append(state.Messages,
		domain.Message{
			ID: "msg-mention-in-g2", ConversationID: "conv-group-2", SenderID: "peer-a",
			Kind: "text", Text: "@所有人 明早十点发布", CreatedAt: now.Add(-2 * time.Minute),
		},
		domain.Message{
			ID: "msg-mention-in-g1", ConversationID: "conv-group", SenderID: "peer-a",
			Kind: "text", Text: "@我 请看下今天的接口文档", CreatedAt: now.Add(-1 * time.Minute),
		},
	)

	h := newShellTestHarness(t, state)
	h.ui.selected = "conv-group"
	h.ui.refresh()
	h.wake()

	// Sidebar should show [有人@我] for unread group-2.
	if !h.ui.convHasUnreadMention["conv-group-2"] {
		t.Fatal("expected conv-group-2 to have unread mention flag")
	}
	if !h.hasText("[有人@我]") {
		t.Fatal("sidebar missing [有人@我] badge for unread mentioned group")
	}
	// Group-1 message should have cached mention spans and pass layout clean.
	g1TextID := h.ui.messageTextIDs["msg-mention-in-g1"]
	if set := h.ui.messageMentions.byText[g1TextID]; set == nil || len(set.mentions) != 1 || !set.mentions[0].isSelf {
		t.Fatalf("expected inline mention span for msg-mention-in-g1, got %+v", set)
	}
	requireShellLayout(t, h.snapshot())

	// Also verify @mention + URL coexist cleanly in both caches without conflict.
	updateTestState(h, func(s *domain.State) {
		s.Messages = append(s.Messages, domain.Message{
			ID: "msg-mention-and-link", ConversationID: "conv-group", SenderID: "peer-a",
			Kind: "text", Text: "@Alice 文档在 https://example.com/api", CreatedAt: now.Add(-30 * time.Second),
		})
	})
	mixID := h.ui.messageTextIDs["msg-mention-and-link"]
	if mset := h.ui.messageMentions.byText[mixID]; mset == nil || len(mset.mentions) != 1 {
		t.Fatalf("mention+link message missing mention span: %+v", mset)
	}
	if lset := h.ui.messageLinks.byText[mixID]; lset == nil || len(lset.links) != 1 {
		t.Fatalf("mention+link message missing link span: %+v", lset)
	}
	// Remove link message so subsequent requireShellLayout stays clean against inline RoleLink hit boxes.
	updateTestState(h, func(s *domain.State) {
		s.Messages = s.Messages[:len(s.Messages)-1]
	})

	// Owner typing @ in conv-group sees @所有人 first and can insert it.
	h.clickLabel("消息输入框")
	if err := h.driver.Type("@"); err != nil {
		t.Fatal(err)
	}
	if !h.ui.mention.open || len(h.ui.mention.candidates) == 0 || h.ui.mention.candidates[0].peerID != mentionAllPeerID {
		t.Fatalf("owner mention candidates = %+v, want @所有人 first", h.ui.mention.candidates)
	}
	if !h.hasText("提醒群内所有成员") {
		t.Fatal("mention picker missing subtitle for @所有人")
	}
	requireShellLayout(t, h.snapshot())
	h.clickID(h.ui.mentionCandidateIDs[mentionAllPeerID])
	if got := h.ui.chatEditor.String(); got != "@所有人 " {
		t.Fatalf("composer after clicking @所有人 = %q", got)
	}

	// Switch to conv-group-2 (self is NOT owner): typing @ must NOT show @所有人.
	h.ui.selectConversation("conv-group-2")
	h.wake()
	h.clickLabel("消息输入框")
	if err := h.driver.Type("@"); err != nil {
		t.Fatal(err)
	}
	for _, cand := range h.ui.mention.candidates {
		if cand.peerID == mentionAllPeerID {
			t.Fatalf("non-owner must not see @所有人 in mention candidates: %+v", h.ui.mention.candidates)
		}
	}

	// Once conv-group-2 unread becomes 0, [有人@我] disappears.
	updateTestState(h, func(s *domain.State) {
		for i := range s.Conversations {
			if s.Conversations[i].ID == "conv-group-2" {
				s.Conversations[i].Unread = 0
			}
		}
	})
	if h.ui.convHasUnreadMention["conv-group-2"] {
		t.Fatal("convHasUnreadMention should clear when Unread == 0")
	}

	// 3. Regular group @mention desktop notification prepends "[有人@我] ".
	var gotNote app.Notification
	r := &desktopRuntime{
		ui:       h.ui,
		seen:     make(map[string]bool),
		notifyFn: func(n app.Notification) error { gotNote = n; return nil },
	}
	updateTestState(h, func(s *domain.State) {
		s.Settings.DesktopNotifications = true
		for _, m := range s.Messages {
			r.seen[m.ID] = true
		}
		s.Messages = append(s.Messages, domain.Message{
			ID: "msg-notify-mention", ConversationID: "conv-group", SenderID: "peer-a",
			Kind: "text", Text: "@所有人 紧急通知", CreatedAt: time.Now(),
		})
	})
	msg := h.ui.state.Messages[len(h.ui.state.Messages)-1]
	conv := h.ui.state.Conversation(msg.ConversationID)
	r.notifyIncomingMessage(h.ui.state, conv, msg, false)
	if gotNote.Body != "[有人@我] "+msg.Text {
		t.Fatalf("notification = %q", gotNote.Body)
	}
	r.notifyIncomingMessage(h.ui.state, conv, msg, true)
	if gotNote.Body != "收到一条新消息" {
		t.Fatalf("locked notification = %q", gotNote.Body)
	}
}

func TestPhase1UXPolishGroupMosaicAvatar(t *testing.T) {
	dir := t.TempDir()
	avatarA := writeTestAvatarPNG(t, dir, "a.png", color.RGBA{R: 50, G: 120, B: 230, A: 255})
	avatarB := writeTestAvatarPNG(t, dir, "b.png", color.RGBA{R: 20, G: 160, B: 110, A: 255})

	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			state := shellTestState(t)
			state.Settings.Theme = theme
			state.Peers[0].Avatar = avatarA
			state.Peers[1].Avatar = avatarB
			// Add 4th member so group-1 renders a full 2x2 mosaic (4 tiles).
			state.Peers = append(state.Peers, domain.Peer{ID: "peer-c", Name: "陈晓", Online: true, Address: "10.0.0.13:45123"})
			state.Groups[0].Avatar = ""
			state.Groups[0].Members = []string{state.Self.ID, "peer-a", "peer-b", "peer-c"}

			h := newShellTestHarness(t, state)
			h.ui.selected = "conv-group"
			h.ui.refresh()
			h.wake()

			var buf [4]domain.Peer
			got := h.ui.collectGroupMosaicMembers(state.Groups[0], &buf)
			if len(got) != 4 || got[0].ID != state.Self.ID || got[1].ID != "peer-a" || got[3].ID != "peer-c" {
				t.Fatalf("mosaic members = %+v, want [self, peer-a, peer-b, peer-c]", got)
			}
			requireShellLayout(t, h.snapshot())

			// Also verify group member drawer and Contacts -> group details render cleanly.
			h.clickID(h.ui.ids.chatHeaderMembers)
			h.settle()
			requireShellLayout(t, h.snapshot())

			h.clickID(h.ui.ids.memberClose)
			h.clickID(h.ui.ids.navContacts)
			h.settle()
			h.ui.contactGroup = "group-1"
			h.ui.contactPeer = ""
			h.wake()
			requireShellLayout(t, h.snapshot())
		})
	}
}

func TestPhase1UXPolishProfileAvatarViewerAndHeaderNameClick(t *testing.T) {
	dir := t.TempDir()
	avatarPath := writeTestAvatarPNG(t, dir, "alice.png", color.RGBA{R: 220, G: 90, B: 60, A: 255})

	state := shellTestState(t)
	state.Peers[0].Avatar = avatarPath
	h := newShellTestHarness(t, state)
	h.ui.selectConversation("conv-alice")
	h.wake()

	// 1. Clicking peer name in direct chat header opens anchored profile popover.
	if !h.hasHit(h.ui.ids.chatHeaderName) {
		t.Fatal("direct chat header missing clickable peer name target")
	}
	h.clickID(h.ui.ids.chatHeaderName)
	if h.ui.memberProfile != "peer-a" || h.ui.memberProfileAnchor.Width <= 0 {
		t.Fatalf("clicking direct header name did not open profile popover: id=%q anchor=%+v",
			h.ui.memberProfile, h.ui.memberProfileAnchor)
	}
	if !h.hasHit(h.ui.ids.memberProfileCard.avatarPreview) {
		t.Fatal("profile popover with custom avatar missing clickable avatarPreview target")
	}
	requireShellLayout(t, h.snapshot())

	// 2. Clicking the avatar inside profile popover opens standalone full-size image viewer.
	h.clickID(h.ui.ids.memberProfileCard.avatarPreview)
	if h.ui.memberProfile != "" {
		t.Fatal("profile popover should close when opening avatar image viewer")
	}
	if !h.ui.surface.viewer.open || !h.ui.surface.viewer.standalone {
		t.Fatalf("expected standalone image viewer open, got %+v", h.ui.surface.viewer)
	}
	if got := h.ui.viewerPath(); got != avatarPath {
		t.Fatalf("viewerPath() = %q, want %q", got, avatarPath)
	}
	if !h.ui.imageViewerOpen() {
		t.Fatal("imageViewerOpen() returned false for standalone avatar viewer")
	}
	requireShellLayout(t, h.snapshot())

	// Escape closes viewer cleanly.
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if h.ui.surface.viewer.open {
		t.Fatal("Escape did not close standalone avatar viewer")
	}

	// 3. Peer without avatar must NOT expose avatarPreview hit target.
	updateTestState(h, func(s *domain.State) { s.Peers[0].Avatar = "" })
	h.clickID(h.ui.ids.chatHeaderName)
	if h.hasHit(h.ui.ids.memberProfileCard.avatarPreview) {
		t.Fatal("peer without avatar should not expose clickable avatarPreview")
	}
}

func TestPhase1UXPolishMessageHoverToolbar(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			state := shellTestState(t)
			state.Settings.Theme = theme
			now := time.Now()
			state.Messages = append(state.Messages, domain.Message{
				ID: "msg-own-hover", ConversationID: "conv-group", SenderID: state.Self.ID,
				Kind: "text", Text: "我发出的可撤回测试消息", Status: "sent", CreatedAt: now.Add(-5 * time.Second),
			})
			h := newShellTestHarness(t, state)
			h.ui.selected = "conv-group"
			h.ui.refresh()
			h.wake()

			// Hover incoming message (message-1 from peer-a) -> Quote, Copy, Delete visible; Recall hidden.
			inHit, ok := h.findHit(h.ui.messageIDs["message-1"])
			if !ok {
				t.Fatal("incoming bubble hit missing")
			}
			if err := h.driver.Move(inHit.Bounds.X+inHit.Bounds.Width/2, inHit.Bounds.Y+inHit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if h.ui.hoverBar.messageID != "message-1" {
				t.Fatalf("[%s] hoverBar.messageID = %q, want message-1", theme, h.ui.hoverBar.messageID)
			}
			if !h.hasHit(h.ui.ids.hoverBarQuote) || !h.hasHit(h.ui.ids.hoverBarCopy) || !h.hasHit(h.ui.ids.hoverBarDelete) {
				t.Fatalf("[%s] incoming hover bar missing Quote/Copy/Delete buttons", theme)
			}
			if h.hasHit(h.ui.ids.hoverBarRecall) {
				t.Fatalf("[%s] incoming hover bar must not show Recall button", theme)
			}
			requireShellLayout(t, h.snapshot())

			// Click Quote button in hover bar -> sets reply target and hides bar.
			h.clickID(h.ui.ids.hoverBarQuote)
			if h.ui.replyTargets["conv-group"] != "message-1" {
				t.Fatalf("[%s] hover bar Quote did not set reply target: %+v", theme, h.ui.replyTargets)
			}
			if h.ui.hoverBar.messageID != "" {
				t.Fatalf("[%s] hover bar stayed open after clicking Quote", theme)
			}

			// Hover own message (msg-own-hover) -> Quote, Copy, Recall, Delete all visible!
			ownHit, ok := h.findHit(h.ui.messageIDs["msg-own-hover"])
			if !ok {
				t.Fatal("own bubble hit missing")
			}
			if err := h.driver.Move(ownHit.Bounds.X+ownHit.Bounds.Width/2, ownHit.Bounds.Y+ownHit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if !h.hasHit(h.ui.ids.hoverBarRecall) {
				t.Fatalf("[%s] own bubble hover bar missing Recall button", theme)
			}
			// Move pointer onto hover bar itself -> stays open without flicker.
			barRect := h.ui.hoverBar.barRect
			if err := h.driver.Move(barRect.X+barRect.Width/2, barRect.Y+barRect.Height/2); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if h.ui.hoverBar.messageID != "msg-own-hover" {
				t.Fatalf("[%s] hover bar flickered/closed when moving pointer onto toolbar", theme)
			}
			requireShellLayout(t, h.snapshot())

			// Click Recall button -> records recalledText & submits RecallMessage.
			h.clickID(h.ui.ids.hoverBarRecall)
			cmd, found := findShellCommand(h.backend.commandLog(), domain.RecallMessage)
			if !found || cmd.MessageID != "msg-own-hover" {
				t.Fatalf("[%s] hover bar Recall command = %+v", theme, cmd)
			}
			if h.ui.recalledText["msg-own-hover"] != "我发出的可撤回测试消息" {
				t.Fatalf("[%s] hover bar Recall did not cache text for re-edit", theme)
			}

			// Move pointer outside timeline (into sidebar) -> hides hover bar.
			if err := h.driver.Move(inHit.Bounds.X+inHit.Bounds.Width/2, inHit.Bounds.Y+inHit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if h.ui.hoverBar.messageID == "" {
				t.Fatal("expected hover bar open before moving away")
			}
			if err := h.driver.Move(railWidth+20, titlebarHeight+60); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if h.ui.hoverBar.messageID != "" {
				t.Fatalf("[%s] hover bar did not hide after pointer left timeline", theme)
			}
		})
	}
}

func TestPhase1UXPolishClearChatHistoryMenus(t *testing.T) {
	for _, lang := range []string{"zh-CN", "en-US"} {
		t.Run(lang, func(t *testing.T) {
			defer i18n.SetLanguage("zh-CN")
			state := shellTestState(t)
			state.Settings.Language = lang
			h := newShellTestHarness(t, state)
			h.ui.selected = "conv-group"
			h.ui.rememberRecalledText("conv-group", "msg-cached", "临时撤回内容")
			h.ui.setReplyTarget("conv-group", "message-1")
			h.ui.refresh()
			h.wake()

			// 1. Sidebar right-click menu -> 清空聊天记录 -> confirm -> submits ClearConversationHistory.
			rowHit, ok := h.findHit(h.ui.convRowIDs["conv-group"])
			if !ok {
				t.Fatal("sidebar conversation row missing")
			}
			if err := h.driver.ClickButton(rowHit.Bounds.X+rowHit.Bounds.Width/2, rowHit.Bounds.Y+rowHit.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			if !h.hasHit(h.ui.ids.shellMenuClearHistory) {
				t.Fatalf("[%s] sidebar context menu missing Clear chat history item", lang)
			}
			requireShellLayout(t, h.snapshot())
			h.clickID(h.ui.ids.shellMenuClearHistory)
			if !h.ui.confirm.open {
				t.Fatalf("[%s] clicking Clear chat history did not open confirmation dialog", lang)
			}
			requireShellLayout(t, h.snapshot())
			h.clickID(h.ui.ids.confirmRun)

			cmd, found := findShellCommand(h.backend.commandLog(), domain.ClearConversationHistory)
			if !found || cmd.ConversationID != "conv-group" {
				t.Fatalf("[%s] expected ClearConversationHistory for conv-group, got %+v", lang, cmd)
			}
			if len(h.ui.recalledText) != 0 {
				t.Fatalf("[%s] clearing history did not purge recalledText cache", lang)
			}
			if h.ui.replyTargets["conv-group"] != "" {
				t.Fatalf("[%s] clearing history did not clear reply target", lang)
			}

			// 2. Chat header "..." more menu -> 清空聊天记录 -> confirm -> submits ClearConversationHistory.
			h.clickID(h.ui.ids.chatHeaderMore)
			if !h.hasHit(h.ui.ids.chatMenuClearHistory) {
				t.Fatalf("[%s] chat header more menu missing Clear chat history item", lang)
			}
			requireShellLayout(t, h.snapshot())
			h.clickID(h.ui.ids.chatMenuClearHistory)
			if !h.ui.confirm.open {
				t.Fatalf("[%s] chat header Clear chat history did not open confirmation dialog", lang)
			}
			h.clickID(h.ui.ids.confirmRun)
			commands := h.backend.commandLog()
			clearCount := 0
			for _, c := range commands {
				if c.Kind == domain.ClearConversationHistory && c.ConversationID == "conv-group" {
					clearCount++
				}
			}
			if clearCount < 2 {
				t.Fatalf("[%s] expected 2 ClearConversationHistory commands, got %d", lang, clearCount)
			}
		})
	}
}

func TestPhase1UXPolishRuntimeMentionNotificationBody(t *testing.T) {
	// Verify messageMentionsMe works cleanly with group nicknames and ignores own messages.
	state := domain.State{
		Self: domain.Peer{ID: "self", Name: "张三"},
		GroupNicknames: []domain.GroupNickname{
			{GroupID: "g1", PeerID: "self", Name: "老张"},
		},
	}
	conv := domain.Conversation{ID: "group:g1", Kind: "group", GroupID: "g1"}
	cases := []struct {
		name string
		msg  domain.Message
		want bool
	}{
		{"mention all zh", domain.Message{ID: "1", SenderID: "p1", Kind: "text", Text: "@所有人 集合"}, true},
		{"mention all en", domain.Message{ID: "2", SenderID: "p1", Kind: "text", Text: "hello @ALL!"}, true},
		{"mention self name", domain.Message{ID: "3", SenderID: "p1", Kind: "text", Text: "请 @张三 确认"}, true},
		{"mention group nick", domain.Message{ID: "4", SenderID: "p1", Kind: "text", Text: "@老张 看看"}, true},
		{"email ignored", domain.Message{ID: "5", SenderID: "p1", Kind: "text", Text: "联系 老张@company.com"}, false},
		{"own message ignored", domain.Message{ID: "6", SenderID: "self", Kind: "text", Text: "@所有人 我发的消息"}, false},
		{"recalled ignored", domain.Message{ID: "7", SenderID: "p1", Kind: "text", Text: "@所有人", Recalled: true}, false},
		{"other member ignored", domain.Message{ID: "8", SenderID: "p1", Kind: "text", Text: "@李四 帮我看看"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := messageMentionsMe(state, conv, tc.msg); got != tc.want {
				t.Fatalf("messageMentionsMe(%q) = %v, want %v", tc.msg.Text, got, tc.want)
			}
		})
	}
	// Ensure strings import is used cleanly.
	if !strings.Contains(i18n.T("[有人@我] "), "@") {
		t.Fatal("missing @ in mention prefix")
	}
}

func TestPhase1UXPolishScreenshotQA(t *testing.T) {
	dir := os.Getenv("GOIM_PHASE1_SHOTS")
	if dir == "" {
		t.Skip("set GOIM_PHASE1_SHOTS to capture Phase 1 UX polish screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	avatarDir := t.TempDir()
	avatarA := writeTestAvatarPNG(t, avatarDir, "alice.png", color.RGBA{R: 59, G: 130, B: 246, A: 255})
	avatarB := writeTestAvatarPNG(t, avatarDir, "bob.png", color.RGBA{R: 16, G: 185, B: 129, A: 255})
	avatarC := writeTestAvatarPNG(t, avatarDir, "chen.png", color.RGBA{R: 245, G: 158, B: 11, A: 255})

	buildState := func(theme string) domain.State {
		st := shellTestState(t)
		st.Settings.Theme = theme
		st.Self.Name = "林晓"
		st.Peers[0].Name = "陈思远"
		st.Peers[0].Avatar = avatarA
		st.Peers[0].Signature = "专注客户端交互与性能优化"
		st.Peers[0].Version = "v0.3.9"
		st.Peers[0].Details = domain.ProfileDetails{
			Company: "星河研发中心", Department: "桌面端架构组", Email: "siyuan@example.com", Mobile: "13800138000",
		}
		st.Peers[1].Name = "周明"
		st.Peers[1].Avatar = avatarB
		st.Peers = append(st.Peers,
			domain.Peer{ID: "peer-d", Name: "苏晴", Online: true, Avatar: avatarC, Address: "10.0.0.15:45123"},
		)
		now := time.Now()
		// 4-member group (2x2 circular mosaic)
		st.Groups[0].Name = "研发项目组"
		st.Groups[0].Avatar = ""
		st.Groups[0].OwnerID = st.Self.ID
		st.Groups[0].Members = []string{st.Self.ID, "peer-a", "peer-b", "peer-d"}
		// 3-member group (3-tile mosaic + unread [有人@我])
		st.Groups = append(st.Groups,
			domain.Group{ID: "group-2", Name: "产品同步群", OwnerID: "peer-a", Members: []string{"peer-a", "peer-b", st.Self.ID}},
			domain.Group{ID: "group-3", Name: "运维值班群", OwnerID: "peer-b", Members: []string{"peer-b", st.Self.ID}},
		)
		st.Conversations[0].Title = "研发项目组"
		st.Conversations[0].Preview = "下午三点准时发布 v0.4.0，请大家提前确认变更清单"
		st.Conversations[0].Unread = 0
		st.Conversations[0].UpdatedAt = now.Add(-1 * time.Minute)
		st.Conversations = append(st.Conversations,
			domain.Conversation{
				ID: "conv-group-2", Kind: "group", GroupID: "group-2", Title: "产品同步群",
				Preview: "@林晓 麻烦确认一下新版交互稿", Unread: 3, UpdatedAt: now.Add(-2 * time.Minute), Opened: true,
			},
			domain.Conversation{
				ID: "conv-group-3", Kind: "group", GroupID: "group-3", Title: "运维值班群",
				Preview: "监控一切正常", Unread: 0, UpdatedAt: now.Add(-12 * time.Minute), Opened: true,
			},
		)
		st.Messages = []domain.Message{
			{
				ID: "msg-1", ConversationID: "conv-group", SenderID: "peer-a", Kind: "text",
				Text: "@所有人 请查收今天的构建包，@林晓 顺便帮忙看下桌面端体验优化清单！", CreatedAt: now.Add(-6 * time.Minute),
			},
			{
				ID: "msg-recalled", ConversationID: "conv-group", SenderID: st.Self.ID, Kind: "text",
				Text: "", Recalled: true, CreatedAt: now.Add(-4 * time.Minute),
			},
			{
				ID: "msg-own-hover", ConversationID: "conv-group", SenderID: st.Self.ID, Kind: "text",
				Text: "收到，悬停快捷栏、群拼图头像和撤回重新编辑都已自测通过，下午三点准时发布。", Status: "sent", CreatedAt: now.Add(-1 * time.Minute),
			},
			{
				ID: "msg-g2-mention", ConversationID: "conv-group-2", SenderID: "peer-a", Kind: "text",
				Text: "@林晓 麻烦确认一下新版交互稿", CreatedAt: now.Add(-2 * time.Minute),
			},
			{
				ID: "msg-direct-1", ConversationID: "conv-alice", SenderID: "peer-a", Kind: "text",
				Text: "单聊顶部名字现在也可以直接点开资料卡了。", CreatedAt: now.Add(-5 * time.Minute),
			},
		}
		return st
	}

	openSession := func(theme string) (*UI, *vivaheadless.Session) {
		backend := newShellTestBackend(buildState(theme))
		shell := New(backend)
		shell.rememberRecalledText("conv-group", "msg-recalled", "之前发错版本号，应该是 v0.4.0")
		shell.selected = "conv-group"
		shell.rebuildSelection()
		sess, err := vivaheadless.Open(shell.Config(), nil, vivaheadless.Options{Scale: 1})
		if err != nil {
			shell.Close()
			t.Fatal(err)
		}
		t.Cleanup(sess.Close)
		_ = sess.Wait(600 * time.Millisecond)
		return shell, sess
	}

	hoverID := func(sess *vivaheadless.Session, id gfx.ID) {
		t.Helper()
		for _, hit := range sess.Snapshot().Hits {
			if hit.ID == id {
				if err := sess.Driver().Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("hit %v not found for hover", id)
	}
	clickID := func(sess *vivaheadless.Session, id gfx.ID) {
		t.Helper()
		for _, hit := range sess.Snapshot().Hits {
			if hit.ID == id {
				if err := sess.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("hit %v not found for click", id)
	}

	// 1. Light theme: mosaic avatars + [有人@我] + inline @mention + recalled 重新编辑 + hover toolbar
	shellL, sessL := openSession("light")
	hoverID(sessL, shellL.messageIDs["msg-own-hover"])
	_ = sessL.Wait(200 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "01-phase1-group-light.png")); err != nil {
		t.Fatal(err)
	}

	// 2. Owner @所有人 autocomplete picker
	clickID(sessL, shellL.ids.chatEditorField)
	if err := sessL.Driver().Type("@"); err != nil {
		t.Fatal(err)
	}
	_ = sessL.Wait(150 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "03-phase1-mention-all-picker.png")); err != nil {
		t.Fatal(err)
	}
	_ = sessL.Driver().Key(gfx.KeyEscape, 0)

	// 3. Direct chat header peer name click -> anchored profile popover -> click avatar -> full-size image viewer
	clickID(sessL, shellL.convRowIDs["conv-alice"])
	_ = sessL.Wait(150 * time.Millisecond)
	clickID(sessL, shellL.ids.chatHeaderName)
	_ = sessL.Wait(150 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "04-phase1-direct-header-popover.png")); err != nil {
		t.Fatal(err)
	}
	clickID(sessL, shellL.ids.memberProfileCard.avatarPreview)
	_ = sessL.Wait(300 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "05-phase1-avatar-viewer.png")); err != nil {
		t.Fatal(err)
	}
	_ = sessL.Driver().Key(gfx.KeyEscape, 0)

	// 4. Sidebar right-click menu with 清空聊天记录
	for _, hit := range sessL.Snapshot().Hits {
		if hit.ID == shellL.convRowIDs["conv-group"] {
			if err := sessL.Driver().ClickButton(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	_ = sessL.Wait(150 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "06-phase1-clear-history-menu.png")); err != nil {
		t.Fatal(err)
	}

	// 5. Dark theme: mosaic avatars + [有人@我] + inline @mention + recalled 重新编辑 + hover toolbar
	shellD, sessD := openSession("dark")
	hoverID(sessD, shellD.messageIDs["msg-own-hover"])
	_ = sessD.Wait(200 * time.Millisecond)
	requireShellLayout(t, sessD.Snapshot())
	if err := sessD.Screenshot(filepath.Join(dir, "02-phase1-group-dark.png")); err != nil {
		t.Fatal(err)
	}
}
