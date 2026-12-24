package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"goim/internal/domain"
	"goim/internal/i18n"
)

func TestMessageQuoteContextMenuSendCancelAndRecallClear(t *testing.T) {
	state := shellTestState(t)
	for i := range state.Peers {
		state.Peers[i].QuoteSupported = true
	}
	h := newShellTestHarnessAtSize(t, state, 1440, 960)

	// Right-click peer message and click "引用".
	h.rightClickID(h.ui.messageIDs["message-1"])
	h.clickID(h.ui.ids.messageMenuQuote)

	if got := h.ui.replyTargets["conv-group"]; got != "message-1" {
		t.Fatalf("replyTargets[conv-group] = %q, want message-1", got)
	}
	if _, ok := h.findHit(h.ui.ids.composerQuoteBar); !ok {
		t.Fatal("composer quote bar did not appear after selecting quote")
	}
	if !h.hasText("回复 Alice：看一下最新预览。") {
		t.Fatal("composer quote bar did not show quoted sender and summary")
	}
	requireShellLayout(t, h.snapshot())

	// Pressing Escape cancels the quote.
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if got := h.ui.replyTargets["conv-group"]; got != "" {
		t.Fatalf("Escape did not clear active quote: %q", got)
	}
	if _, ok := h.findHit(h.ui.ids.composerQuoteBar); ok {
		t.Fatal("composer quote bar remained visible after Escape")
	}

	// Escape while on another panel must NOT consume Escape or clear the chat's active quote.
	h.ui.setReplyTarget("conv-group", "message-1")
	h.settle()
	h.ui.setSection(sectionSettings)
	h.settle()
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if got := h.ui.replyTargets["conv-group"]; got != "message-1" {
		t.Fatalf("Escape on settings panel cleared active chat quote: %q", got)
	}
	h.ui.setSection(sectionMessages)
	h.settle()

	// Re-select quote and cancel with close button.
	h.clickID(h.ui.ids.composerQuoteClose)
	if got := h.ui.replyTargets["conv-group"]; got != "" {
		t.Fatalf("close button did not clear active quote: %q", got)
	}

	// Re-select quote, type reply, and send: command carries QuoteMessageID and clears quote on success.
	h.ui.setReplyTarget("conv-group", "message-1")
	h.settle()
	h.typeIntoLabel("消息输入框", "好的，我来跟进")
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	cmd := h.lastCommand()
	if cmd.Kind != domain.SendText || cmd.Text != "好的，我来跟进" || cmd.QuoteMessageID != "message-1" {
		t.Fatalf("send command = %+v, want SendText with QuoteMessageID=message-1", cmd)
	}
	if got := h.ui.replyTargets["conv-group"]; got != "" {
		t.Fatalf("quote target was not cleared after accepted send: %q", got)
	}

	// If the targeted message is recalled, the active composer quote clears automatically.
	h.ui.setReplyTarget("conv-group", "message-2")
	h.settle()
	state.Messages[1].Recalled = true
	state.Messages[1].Text = ""
	state.Revision++
	h.publish(state)
	if got := h.ui.replyTargets["conv-group"]; got != "" {
		t.Fatalf("recalled target did not clear active quote: %q", got)
	}
}

func TestMessageQuoteBubbleJumpRecalledDeletedAndHistory(t *testing.T) {
	state := shellTestState(t)
	now := time.Now()
	extra := make([]domain.Message, 0, 28)
	extra = append(extra, domain.Message{
		ID: "orig-top", ConversationID: "conv-group", SenderID: "peer-a",
		Kind: "text", Text: "很早之前的需求原文", CreatedAt: now.Add(-60 * time.Minute), Status: "delivered",
	})
	for i := 0; i < 24; i++ {
		extra = append(extra, domain.Message{
			ID: fmt.Sprintf("pad-%02d", i), ConversationID: "conv-group", SenderID: "peer-a",
			Kind: "text", Text: fmt.Sprintf("过渡消息 %02d", i), CreatedAt: now.Add(-time.Duration(55-i) * time.Minute), Status: "delivered",
		})
	}
	state.Messages = append(extra, state.Messages...)
	state.Messages = append(state.Messages,
		domain.Message{
			ID: "reply-live", ConversationID: "conv-group", SenderID: "self",
			Kind: "text", Text: "同意这个方案", CreatedAt: now, Status: "sent",
			Quote: &domain.MessageQuote{
				MessageID: "orig-top", SenderID: "peer-a", SenderName: "Alice",
				Kind: "text", Text: "很早之前的需求原文",
			},
		},
		domain.Message{
			ID: "reply-missing", ConversationID: "conv-group", SenderID: "peer-a",
			Kind: "text", Text: "旧快照回复", CreatedAt: now.Add(time.Second), Status: "delivered",
			Quote: &domain.MessageQuote{
				MessageID: "deleted-id", SenderID: "self", SenderName: "林晨",
				Kind: "text", Text: "已被本机删除的原文",
			},
		},
	)

	for _, theme := range []string{"light", "dark"} {
		for _, fontSize := range []int{12, 14, 24} {
			t.Run(fmt.Sprintf("%s-%d", theme, fontSize), func(t *testing.T) {
				s := cloneShellState(state)
				s.Settings.Theme = theme
				s.Settings.ChatFontSize = fontSize
				h := newShellTestHarnessAtSize(t, s, 1440, 960)
				if !h.hasText("很早之前的需求原文") || !h.hasText("同意这个方案") {
					t.Fatal("quoted reply bubble did not render quote preview and reply text")
				}
				requireShellLayout(t, h.snapshot())
			})
		}
	}

	// Clicking quote block jumps to and highlights the original message.
	h := newShellTestHarnessAtSize(t, state, 1440, 960)
	h.clickID(h.ui.messageQuoteIDs["reply-live"])
	if h.ui.highlightMessageID != "orig-top" {
		t.Fatalf("highlightMessageID = %q, want orig-top", h.ui.highlightMessageID)
	}
	if _, ok := h.findHit(h.ui.messageIDs["orig-top"]); !ok {
		t.Fatal("clicking quote block did not scroll orig-top into view")
	}

	// Clicking a quote whose original message was deleted shows an info toast.
	h = newShellTestHarnessAtSize(t, state, 1440, 960)
	h.clickID(h.ui.messageQuoteIDs["reply-missing"])
	if h.ui.highlightMessageID == "deleted-id" {
		t.Fatal("missing quoted message should not be highlighted")
	}
	if !h.hasText(i18n.T("原消息已不存在")) {
		t.Fatal("clicking missing quote did not show unavailable toast")
	}

	// Recalling orig-top dynamically switches quote block display to "此消息已撤回".
	state.Messages[0].Recalled = true
	state.Messages[0].Text = ""
	state.Revision++
	h.publish(state)
	if !h.hasText("此消息已撤回") {
		t.Fatal("quote block did not reflect recalled original message")
	}

	// History window shows quote context (including recalled state).
	hist := newHistoryWindowView(newShellTestBackend(state), "conv-group")
	defer hist.Close()
	foundLive, foundMissing := false, false
	for _, r := range hist.rows {
		if r.message.ID == "reply-live" && strings.Contains(r.quote, "此消息已撤回") {
			foundLive = true
		}
		if r.message.ID == "reply-missing" && strings.Contains(r.quote, "已被本机删除的原文") {
			foundMissing = true
		}
	}
	if !foundLive || !foundMissing {
		t.Fatalf("history window missing expected quote context: foundLive=%v foundMissing=%v", foundLive, foundMissing)
	}
}

func TestMessageQuoteUnsupportedPeerShowsWarningToast(t *testing.T) {
	cases := []struct {
		name      string
		convID    string
		messageID string
		mutate    func(*domain.State)
		wantText  string
	}{
		{
			name:      "offline GoIM peer unconfirmed",
			convID:    "conv-alice",
			messageID: "message-4",
			mutate: func(s *domain.State) {
				s.Peers[0].Online = false
				s.Peers[0].QuoteSupported = false
			},
			wantText: "对方当前离线，暂无法确认是否支持引用回复",
		},
		{
			name:      "legacy GoIM direct peer",
			convID:    "conv-alice",
			messageID: "message-4",
			mutate: func(s *domain.State) {
				s.Peers[0].Online = true
				s.Peers[0].QuoteSupported = false
			},
			wantText: "对方 GoIM 版本低于 0.3.4，无法查看引用回复",
		},
		{
			name:      "neiwangtong direct peer",
			convID:    "conv-alice",
			messageID: "message-4",
			mutate: func(s *domain.State) {
				s.Peers[0].Transport = domain.TransportNeiwangtong
			},
			wantText: "对方使用内网通客户端，无法查看引用回复",
		},
		{
			name:      "feiq ipmsg direct peer",
			convID:    "conv-alice",
			messageID: "message-4",
			mutate: func(s *domain.State) {
				s.Peers[0].Transport = domain.TransportIPMSG
			},
			wantText: "对方使用飞秋／飞鸽客户端，无法查看引用回复",
		},
		{
			name:      "group with legacy GoIM member",
			convID:    "conv-group",
			messageID: "message-1",
			mutate: func(s *domain.State) {
				s.Peers[0].QuoteSupported = true
				s.Peers[1].QuoteSupported = false
			},
			wantText: "群内有成员 GoIM 版本低于 0.3.4，无法查看引用回复",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := shellTestState(t)
			tc.mutate(&state)
			h := newShellTestHarnessAtSize(t, state, 1440, 960)
			h.ui.selectConversation(tc.convID)
			h.settle()
			h.rightClickID(h.ui.messageIDs[tc.messageID])
			h.clickID(h.ui.ids.messageMenuQuote)
			if got := h.ui.replyTargets[tc.convID]; got != tc.messageID {
				t.Fatalf("unsupported conversation reply target = %q, want %q (plain-text fallback mode)", got, tc.messageID)
			}
			if !strings.Contains(h.ui.composerQuote.label, "对方将以文本引用查看") {
				t.Fatalf("composer quote label = %q, want plain-text fallback hint", h.ui.composerQuote.label)
			}
		})
	}
}

func TestMessageQuoteAntiSpoofingAndEnglishFormatting(t *testing.T) {
	state := shellTestState(t)
	for i := range state.Peers {
		state.Peers[i].QuoteSupported = true
	}
	now := time.Now()
	// Spoofed SenderName/SenderID in wire quote must be ignored when orig message exists locally.
	state.Messages = append(state.Messages, domain.Message{
		ID: "spoof-reply", ConversationID: "conv-group", SenderID: "peer-b",
		Kind: "text", Text: "核对完毕", CreatedAt: now, Status: "delivered",
		Quote: &domain.MessageQuote{
			MessageID: "message-1", SenderID: "self", SenderName: "假冒发送者",
			Kind: "text", Text: "伪造摘要",
		},
	})

	h := newShellTestHarnessAtSize(t, state, 1440, 960)
	if h.hasText("假冒发送者") || h.hasText("伪造摘要") {
		t.Fatal("spoofed quote sender or summary rendered instead of local authoritative original message")
	}
	if got := h.ui.messageQuotes["spoof-reply"]; got.sender != "Alice" || got.summary != "看一下最新预览。" {
		t.Fatalf("authoritative quote view = %+v, want sender=Alice summary=看一下最新预览。", got)
	}

	// Verify English locale uses ASCII colon separator cleanly without Chinese colon.
	state.Settings.Language = i18n.English
	eh := newShellTestHarnessAtSize(t, state, 1440, 960)
	eh.ui.setReplyTarget("conv-group", "message-1")
	eh.settle()
	if !strings.HasPrefix(eh.ui.composerQuote.label, "Replying to Alice: ") {
		t.Fatalf("english composer quote label = %q, want prefix 'Replying to Alice: '", eh.ui.composerQuote.label)
	}
	if strings.Contains(eh.ui.composerQuote.label, "：") {
		t.Fatalf("english composer quote label contains Chinese colon: %q", eh.ui.composerQuote.label)
	}
}
