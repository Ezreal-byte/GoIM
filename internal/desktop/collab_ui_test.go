package desktop

import (
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	vivaheadless "github.com/vivaui/viva/headless"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func TestPhase2CollabReactionsUIAndCompatGuards(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			state := shellTestState(t)
			state.Settings.Theme = theme
			state.Peers[0].ReactionSupported = true
			state.Messages[0].Reactions = []domain.MessageReaction{
				{Emoji: "👍", PeerIDs: []string{state.Self.ID, "peer-a"}},
				{Emoji: "❤️", PeerIDs: []string{"peer-b"}},
			}
			h := newShellTestHarness(t, state)
			h.ui.selected = "conv-group"
			h.ui.refresh()
			h.wake()

			// Reaction pills render and pass layout clean.
			thumbID := h.ui.messageReactionIDs[reactionKey(state.Messages[0].ID, "👍")]
			if !h.hasHit(thumbID) {
				t.Fatalf("[%s] missing thumbs-up reaction pill hit target", theme)
			}
			requireShellLayout(t, h.snapshot())

			// Clicking pill toggles reaction via backend command.
			h.clickID(thumbID)
			cmd, ok := findShellCommand(h.backend.commandLog(), domain.ToggleMessageReaction)
			if !ok || cmd.MessageID != state.Messages[0].ID || cmd.Value != "👍" {
				t.Fatalf("[%s] clicking reaction pill command = %+v", theme, cmd)
			}

			// Hovering GoIM group bubble exposes all 6 quick reaction buttons.
			hit, ok := h.findHit(h.ui.messageIDs[state.Messages[0].ID])
			if !ok {
				t.Fatal("message-1 bubble hit missing")
			}
			if err := h.driver.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			h.settle()
			for i, rid := range h.ui.ids.collab.hoverBarReact {
				if !h.hasHit(rid) {
					t.Fatalf("[%s] hover bar missing quick reaction button %d", theme, i)
				}
			}
			requireShellLayout(t, h.snapshot())
			h.clickID(h.ui.ids.collab.hoverBarReact[2]) // 😂
			last := h.lastCommand()
			if last.Kind != domain.ToggleMessageReaction || last.Value != "😂" {
				t.Fatalf("[%s] hover bar reaction click command = %+v", theme, last)
			}
		})
	}

	// Neiwangtong, FeiQ, and legacy GoIM (!ReactionSupported) direct chats must HIDE reaction buttons!
	cases := []struct {
		name      string
		transport string
		client    domain.ClientType
		supported bool
	}{
		{"neiwangtong", domain.TransportNeiwangtong, domain.ClientNeiwangtong, false},
		{"feiq", domain.TransportIPMSG, domain.ClientFeiQ, false},
		{"legacy-goim", domain.TransportGoIM, domain.ClientGoIM, false},
	}
	for _, tc := range cases {
		t.Run("guard-"+tc.name, func(t *testing.T) {
			state := shellTestState(t)
			state.Peers[0].Transport = tc.transport
			state.Peers[0].ClientType = tc.client
			state.Peers[0].ReactionSupported = tc.supported
			state.Messages = append(state.Messages, domain.Message{
				ID: "direct-compat-msg", ConversationID: "conv-alice", SenderID: "peer-a",
				Kind: "text", Text: "兼容客户端测试消息", CreatedAt: time.Now(), Status: "delivered",
			})
			h := newShellTestHarness(t, state)
			h.ui.selectConversation("conv-alice")
			h.wake()
			hit, ok := h.findHit(h.ui.messageIDs["direct-compat-msg"])
			if !ok {
				t.Fatal("direct compat bubble missing")
			}
			if err := h.driver.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if h.hasHit(h.ui.ids.collab.hoverBarReact[0]) {
				t.Fatalf("[%s] reaction button must be hidden on unsupported peer", tc.name)
			}
		})
	}
}

func TestPhase2CollabGroupAnnouncementOwnerMemberAndNWT(t *testing.T) {
	for _, lang := range []string{"zh-CN", "en-US"} {
		t.Run(lang, func(t *testing.T) {
			defer i18n.SetLanguage("zh-CN")
			state := shellTestState(t)
			state.Settings.Language = lang
			state.GroupCollab = []domain.GroupCollab{{
				GroupID:  "group-1",
				Revision: 1,
				Announcement: &domain.GroupAnnouncement{
					Content:   "周五下午四点发布新版本，请提前完成回归测试",
					UpdatedBy: state.Self.ID,
					UpdatedAt: time.Now(),
				},
			}}
			h := newShellTestHarness(t, state)
			h.ui.selected = "conv-group"
			h.ui.refresh()
			h.wake()

			if !h.hasHit(h.ui.ids.collab.annBar) {
				t.Fatalf("[%s] group announcement sticky bar missing", lang)
			}
			requireShellLayout(t, h.snapshot())

			// Owner clicks sticky announcement bar -> editable modal opens with notify checkbox & Publish.
			h.clickID(h.ui.ids.collab.annBar)
			if !h.ui.groupAnnModal.open {
				t.Fatalf("[%s] clicking announcement bar did not open modal", lang)
			}
			if !h.hasHit(h.ui.ids.collab.annSave) || !h.hasHit(h.ui.ids.collab.annClear) {
				t.Fatalf("[%s] owner announcement modal missing Save/Clear actions", lang)
			}
			requireShellLayout(t, h.snapshot())

			h.ui.groupAnnModal.field.SetText("已更新公告内容")
			h.clickID(h.ui.ids.collab.annSave)
			cmd, ok := findShellCommand(h.backend.commandLog(), domain.SetGroupAnnouncement)
			if !ok || cmd.GroupID != "group-1" || cmd.Text != "已更新公告内容" || !cmd.Bool {
				t.Fatalf("[%s] SetGroupAnnouncement command = %+v", lang, cmd)
			}

			// Non-owner sees read-only modal with Copy and no Publish/Clear.
			updateTestState(h, func(s *domain.State) { s.Groups[0].OwnerID = "peer-a" })
			h.clickID(h.ui.ids.collab.annBar)
			if !h.hasHit(h.ui.ids.collab.annCopy) || h.hasHit(h.ui.ids.collab.annSave) {
				t.Fatalf("[%s] member announcement modal should be read-only with Copy", lang)
			}
			requireShellLayout(t, h.snapshot())
			h.clickID(h.ui.ids.collab.annCancel)
		})
	}

	// Neiwangtong owned group exposes editable announcement entry in drawer; FeiQ group hides it.
	state := shellTestState(t)
	state.Groups[0].Transport = domain.TransportNeiwangtong
	h := newShellTestHarness(t, state)
	h.ui.selected = "conv-group"
	h.ui.refresh()
	h.wake()
	h.clickID(h.ui.ids.chatHeaderMembers)
	h.settle()
	if !h.hasHit(h.ui.ids.collab.annDrawerEntry) {
		t.Fatal("Neiwangtong group drawer should expose Group Announcement entry")
	}
	h.clickID(h.ui.ids.collab.annDrawerEntry)
	if !h.ui.groupAnnModal.open || !h.hasHit(h.ui.ids.collab.annSave) {
		t.Fatal("Neiwangtong group owner should be able to edit announcement")
	}
	h.clickID(h.ui.ids.collab.annCancel)

	// Switch to FeiQ group -> drawer must hide announcement entry.
	updateTestState(h, func(s *domain.State) { s.Groups[0].Transport = domain.TransportIPMSG })
	if h.hasHit(h.ui.ids.collab.annDrawerEntry) {
		t.Fatal("FeiQ group drawer must hide Group Announcement entry")
	}
}

func TestPhase2CollabGroupPinnedMessagesSyncAndLocalOnly(t *testing.T) {
	for _, lang := range []string{"zh-CN", "en-US"} {
		t.Run(lang, func(t *testing.T) {
			defer i18n.SetLanguage("zh-CN")
			state := shellTestState(t)
			state.Settings.Language = lang
			now := time.Now()
			state.Messages = append(state.Messages, domain.Message{
				ID: "msg-pin-2", ConversationID: "conv-group", SenderID: state.Self.ID,
				Kind: "text", Text: "第二条重要置顶消息", Status: "sent", CreatedAt: now.Add(-10 * time.Second),
			})
			state.GroupCollab = []domain.GroupCollab{{
				GroupID:  "group-1",
				Revision: 2,
				Pins: []domain.GroupPinnedMessage{
					{MessageID: "msg-pin-2", SenderID: state.Self.ID, SenderName: "我", Kind: "text", Preview: "第二条重要置顶消息", PinnedBy: state.Self.ID, PinnedAt: now},
					{MessageID: "message-1", SenderID: "peer-a", SenderName: "Alice", Kind: "text", Preview: state.Messages[0].Text, PinnedBy: state.Self.ID, PinnedAt: now.Add(-time.Minute)},
				},
			}}
			h := newShellTestHarness(t, state)
			h.ui.selected = "conv-group"
			h.ui.refresh()
			h.wake()

			// Sticky pin bar + multi-pin toggle button render cleanly.
			if !h.hasHit(h.ui.ids.collab.pinBarJump) || !h.hasHit(h.ui.ids.collab.pinBarToggle) {
				t.Fatalf("[%s] sticky pin bar or toggle button missing", lang)
			}
			requireShellLayout(t, h.snapshot())

			// Expand pin list popover -> jump & unpin actions work.
			h.clickID(h.ui.ids.collab.pinBarToggle)
			if !h.ui.groupPinList.open || !h.hasHit(h.ui.ids.collab.pinJumpIDs[1]) || !h.hasHit(h.ui.ids.collab.pinUnpinIDs[0]) {
				t.Fatalf("[%s] pin list popover missing expected jump/unpin controls", lang)
			}
			requireShellLayout(t, h.snapshot())

			h.clickID(h.ui.ids.collab.pinJumpIDs[1])
			if h.ui.highlightMessageID != "message-1" || h.ui.groupPinList.open {
				t.Fatalf("[%s] clicking pin jump did not highlight message-1: highlight=%q open=%v", lang, h.ui.highlightMessageID, h.ui.groupPinList.open)
			}

			// Re-open & unpin first item -> submits UnpinGroupMessage.
			h.clickID(h.ui.ids.collab.pinBarToggle)
			h.clickID(h.ui.ids.collab.pinUnpinIDs[0])
			cmd, ok := findShellCommand(h.backend.commandLog(), domain.UnpinGroupMessage)
			if !ok || cmd.MessageID != "msg-pin-2" {
				t.Fatalf("[%s] unpin command = %+v", lang, cmd)
			}
		})
	}

	// Neiwangtong group non-owner member can still perform Local-Only Pin with "[本机]" badge!
	state := shellTestState(t)
	state.Groups[0].Transport = domain.TransportNeiwangtong
	state.Groups[0].OwnerID = "peer-a" // self is NOT owner
	state.GroupCollab = []domain.GroupCollab{{
		GroupID: "group-1",
		Pins: []domain.GroupPinnedMessage{
			{MessageID: "message-1", SenderID: "peer-a", SenderName: "Alice", Kind: "text", Preview: "内网通本机收藏消息", PinnedBy: state.Self.ID, PinnedAt: time.Now(), LocalOnly: true},
		},
	}}
	h := newShellTestHarness(t, state)
	h.ui.selected = "conv-group"
	h.ui.refresh()
	h.wake()
	if !h.hasText("本机") {
		t.Fatal("local-only pin bar in Neiwangtong group missing 本机 badge")
	}
	// Right-click message -> shows 取消本机置顶.
	hit, ok := h.findHit(h.ui.messageIDs["message-1"])
	if !ok {
		t.Fatal("message-1 bubble missing")
	}
	if err := h.driver.ClickButton(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !h.hasHit(h.ui.ids.collab.messageMenuPin) || !h.hasText("取消本机置顶") {
		t.Fatal("context menu missing 取消本机置顶 for NWT local-only pin")
	}
	requireShellLayout(t, h.snapshot())
}

func TestPhase2CollabTypingIndicatorUIAndFeiQ(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			state := shellTestState(t)
			state.Settings.Theme = theme
			state.Peers[0].TypingSupported = true
			state.TypingPeers = []string{"peer-a"}

			h := newShellTestHarness(t, state)
			h.ui.selectConversation("conv-alice")
			h.wake()

			// Both chat header subtitle and sidebar conversation card show "对方正在输入…".
			count := 0
			for _, txt := range h.snapshot().Texts {
				if txt.Value == "对方正在输入…" {
					count++
				}
			}
			if count < 2 {
				t.Fatalf("[%s] expected 对方正在输入… in both header and sidebar, got count=%d", theme, count)
			}
			requireShellLayout(t, h.snapshot())

			// Typing in composer emits ReportTyping(true); switching conversation emits ReportTyping(false).
			h.backend.clearCommands()
			h.clickLabel("消息输入框")
			if err := h.driver.Type("你好"); err != nil {
				t.Fatal(err)
			}
			cmd, ok := findShellCommand(h.backend.commandLog(), domain.ReportTyping)
			if !ok || cmd.ConversationID != "conv-alice" || !cmd.Bool {
				t.Fatalf("[%s] typing did not emit ReportTyping(true): %+v", theme, h.backend.commandLog())
			}

			h.backend.clearCommands()
			h.ui.selectConversation("conv-group")
			h.wake()
			cmd, ok = findShellCommand(h.backend.commandLog(), domain.ReportTyping)
			if !ok || cmd.ConversationID != "conv-alice" || cmd.Bool {
				t.Fatalf("[%s] switching away did not emit ReportTyping(false): %+v", theme, h.backend.commandLog())
			}
		})
	}
}

func TestPhase2CollabScreenshotQA(t *testing.T) {
	dir := os.Getenv("GOIM_PHASE2_SHOTS")
	if dir == "" {
		t.Skip("set GOIM_PHASE2_SHOTS to capture Phase 2 collaboration screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	avatarDir := t.TempDir()
	avatarA := writeTestAvatarPNG(t, avatarDir, "alice.png", color.RGBA{R: 59, G: 130, B: 246, A: 255})
	avatarB := writeTestAvatarPNG(t, avatarDir, "bob.png", color.RGBA{R: 16, G: 185, B: 129, A: 255})
	avatarC := writeTestAvatarPNG(t, avatarDir, "su.png", color.RGBA{R: 245, G: 158, B: 11, A: 255})

	buildState := func(theme string) domain.State {
		st := shellTestState(t)
		st.Settings.Theme = theme
		st.Self.Name = "林晓"
		st.Peers[0].Name = "陈思远"
		st.Peers[0].Avatar = avatarA
		st.Peers[0].ReactionSupported = true
		st.Peers[0].TypingSupported = true
		st.Peers[0].GroupCollabSupported = true
		st.Peers[1].Name = "周明"
		st.Peers[1].Avatar = avatarB
		st.Peers[1].ReactionSupported = true
		st.Peers[1].GroupCollabSupported = true
		st.Peers = append(st.Peers,
			domain.Peer{ID: "peer-d", Name: "苏晴", Online: true, Avatar: avatarC, Address: "192.0.2.15:45123", ReactionSupported: true, GroupCollabSupported: true},
			domain.Peer{ID: "peer-nwt", Name: "内网通王工", Online: true, Transport: domain.TransportNeiwangtong, ClientType: domain.ClientNeiwangtong, Version: "3.4.3055", Address: "192.0.2.31:9012"},
			domain.Peer{ID: "peer-feiq", Name: "飞秋李工", Online: true, Transport: domain.TransportIPMSG, ClientType: domain.ClientFeiQ, TypingSupported: true, Address: "192.0.2.32:2425"},
		)
		now := time.Now()
		st.Groups[0].Name = "研发协作群"
		st.Groups[0].OwnerID = st.Self.ID
		st.Groups[0].Members = []string{st.Self.ID, "peer-a", "peer-b", "peer-d"}
		st.Groups = append(st.Groups, domain.Group{
			ID: "group-nwt", Name: "内网通联调群", OwnerID: "peer-nwt",
			Transport: domain.TransportNeiwangtong,
			Members:   []string{"peer-nwt", st.Self.ID},
		})
		st.Conversations[0].Title = "研发协作群"
		st.Conversations[0].Preview = "👍 3  收到，已确认上线窗口"
		st.Conversations[0].Unread = 0
		st.Conversations[0].UpdatedAt = now.Add(-1 * time.Minute)
		st.Conversations = append(st.Conversations,
			domain.Conversation{
				ID: "conv-nwt-group", Kind: "group", GroupID: "group-nwt", Title: "内网通联调群",
				Preview: "测试服务器地址：192.0.2.88:8080", UpdatedAt: now.Add(-3 * time.Minute), Opened: true,
			},
			domain.Conversation{
				ID: "conv-feiq", Kind: "direct", PeerID: "peer-feiq", Title: "飞秋李工",
				Preview: "麻烦看下接口日志", UpdatedAt: now.Add(-2 * time.Minute), Opened: true,
			},
		)
		st.TypingPeers = []string{"peer-feiq"}
		st.GroupCollab = []domain.GroupCollab{
			{
				GroupID:  "group-1",
				Revision: 3,
				Announcement: &domain.GroupAnnouncement{
					Content:   "本周五 16:00 进行 v0.4.0 封版与局域网灰度推送，请各位同学在 15:00 前完成联调验证。",
					UpdatedBy: st.Self.ID,
					UpdatedAt: now.Add(-20 * time.Minute),
				},
				Pins: []domain.GroupPinnedMessage{
					{MessageID: "m-pin-1", SenderID: "peer-a", SenderName: "陈思远", Kind: "text", Preview: "测试环境入口：192.0.2.8:8080 · 账号 dev / 密码见群文件", PinnedBy: st.Self.ID, PinnedAt: now.Add(-10 * time.Minute)},
					{MessageID: "m-pin-2", SenderID: "peer-b", SenderName: "周明", Kind: "text", Preview: "本周值班安排：周一二陈思远、周三四周明、周五林晓", PinnedBy: st.Self.ID, PinnedAt: now.Add(-30 * time.Minute)},
				},
			},
			{
				GroupID:  "group-nwt",
				Revision: 2,
				Announcement: &domain.GroupAnnouncement{
					Content:   "内网通原生群公告已双向同步：联调环境每日 19:00 自动重启。",
					UpdatedBy: "peer-nwt",
					UpdatedAt: now.Add(-15 * time.Minute),
				},
				Pins: []domain.GroupPinnedMessage{
					{MessageID: "m-nwt-1", SenderID: "peer-nwt", SenderName: "内网通王工", Kind: "text", Preview: "测试服务器地址：192.0.2.88:8080", PinnedBy: st.Self.ID, PinnedAt: now.Add(-3 * time.Minute), LocalOnly: true},
				},
			},
		}
		st.Messages = []domain.Message{
			{
				ID: "m-pin-1", ConversationID: "conv-group", SenderID: "peer-a", Kind: "text",
				Text: "测试环境入口：192.0.2.8:8080 · 账号 dev / 密码见群文件", CreatedAt: now.Add(-10 * time.Minute),
				Reactions: []domain.MessageReaction{
					{Emoji: "👍", PeerIDs: []string{st.Self.ID, "peer-b", "peer-d"}},
					{Emoji: "❤️", PeerIDs: []string{"peer-a", "peer-d"}},
					{Emoji: "🫡", PeerIDs: []string{st.Self.ID}},
				},
			},
			{
				ID: "m-own-hover", ConversationID: "conv-group", SenderID: st.Self.ID, Kind: "text",
				Text: "好的，表情回应、群公告与置顶消息都已就绪，发版前大家点个赞确认即可！", Status: "sent", CreatedAt: now.Add(-1 * time.Minute),
				Reactions: []domain.MessageReaction{
					{Emoji: "👍", PeerIDs: []string{"peer-a", "peer-b"}},
					{Emoji: "🥳", PeerIDs: []string{"peer-d"}},
				},
			},
			{
				ID: "m-nwt-1", ConversationID: "conv-nwt-group", SenderID: "peer-nwt", Kind: "text",
				Text: "测试服务器地址：192.0.2.88:8080", CreatedAt: now.Add(-3 * time.Minute), Status: "delivered",
			},
			{
				ID: "m-feiq-1", ConversationID: "conv-feiq", SenderID: "peer-feiq", Kind: "text",
				Text: "刚从飞秋发了份排查日志，正在补充复现步骤…", CreatedAt: now.Add(-2 * time.Minute), Status: "delivered",
			},
		}
		return st
	}

	openSession := func(theme string) (*UI, *vivaheadless.Session) {
		backend := newShellTestBackend(buildState(theme))
		shell := New(backend)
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
		t.Fatalf("hit %v not found", id)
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
		t.Fatalf("hit %v not found", id)
	}

	// 1. Light theme: GoIM group collab (announcement + pins + reactions + reaction/pin hover bar)
	shellL, sessL := openSession("light")
	hoverID(sessL, shellL.messageIDs["m-own-hover"])
	_ = sessL.Wait(200 * time.Millisecond)
	if err := sessL.Screenshot(filepath.Join(dir, "01-phase2-collab-group-light.png")); err != nil {
		t.Fatal(err)
	}

	// 2. Expanded pinned list popover
	clickID(sessL, shellL.ids.collab.pinBarToggle)
	_ = sessL.Wait(150 * time.Millisecond)
	if err := sessL.Screenshot(filepath.Join(dir, "03-phase2-pin-list-popover.png")); err != nil {
		t.Fatal(err)
	}
	_ = sessL.Driver().Key(gfx.KeyEscape, 0)

	// 3. Announcement edit modal
	clickID(sessL, shellL.ids.collab.annBar)
	_ = sessL.Wait(150 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "04-phase2-announcement-modal.png")); err != nil {
		t.Fatal(err)
	}
	_ = sessL.Driver().Key(gfx.KeyEscape, 0)

	// 4. Neiwangtong group: native synced announcement + local-only pin + reaction-free hover bar
	clickID(sessL, shellL.convRowIDs["conv-nwt-group"])
	_ = sessL.Wait(150 * time.Millisecond)
	hoverID(sessL, shellL.messageIDs["m-nwt-1"])
	_ = sessL.Wait(150 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "05-phase2-nwt-local-pin-and-ann.png")); err != nil {
		t.Fatal(err)
	}

	// 5. FeiQ direct chat: live green typing indicator in header & sidebar
	clickID(sessL, shellL.convRowIDs["conv-feiq"])
	_ = sessL.Wait(150 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "06-phase2-typing-direct-light.png")); err != nil {
		t.Fatal(err)
	}

	// 6. Dark theme: GoIM group collab
	shellD, sessD := openSession("dark")
	hoverID(sessD, shellD.messageIDs["m-own-hover"])
	_ = sessD.Wait(200 * time.Millisecond)
	if err := sessD.Screenshot(filepath.Join(dir, "02-phase2-collab-group-dark.png")); err != nil {
		t.Fatal(err)
	}
}
