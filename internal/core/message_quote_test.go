package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"goim/internal/domain"
)

func TestQuoteReplyDirectGroupAndRestartPersistence(t *testing.T) {
	a, b := testNode(t, "张三"), testNode(t, "李四")
	connectNodes(t, a, b)
	conv := direct(t, a, b)
	dirB := b.dir

	// Verify local remark is never leaked in the wire quote snapshot.
	if err := b.execute(domain.Command{Kind: domain.SetContactRemark, PeerID: a.Snapshot().Self.ID, Value: "机密备注"}); err != nil {
		t.Fatal(err)
	}
	if err := a.sendText(conv, "第一行\n第二行\t内容"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "B receives original text", func() bool { return len(b.Snapshot().ChatMessages(conv)) == 1 })
	orig := b.Snapshot().ChatMessages(conv)[0]

	if err := b.execute(domain.Command{
		Kind:           domain.SendText,
		ConversationID: conv,
		Text:           "收到，马上处理",
		QuoteMessageID: orig.ID,
	}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "A receives quoted reply", func() bool { return len(a.Snapshot().ChatMessages(conv)) == 2 })

	for _, tc := range []struct {
		name string
		snap domain.State
	}{
		{"sender B", b.Snapshot()},
		{"receiver A", a.Snapshot()},
	} {
		msgs := tc.snap.ChatMessages(conv)
		if len(msgs) != 2 {
			t.Fatalf("%s: got %d messages, want 2", tc.name, len(msgs))
		}
		reply := msgs[1]
		if reply.Quote == nil {
			t.Fatalf("%s: missing Quote on reply %+v", tc.name, reply)
		}
		if reply.Quote.MessageID != orig.ID || reply.Quote.SenderID != a.Snapshot().Self.ID {
			t.Fatalf("%s: unexpected quote target %+v", tc.name, reply.Quote)
		}
		if reply.Quote.SenderName != "张三" {
			t.Fatalf("%s: Quote.SenderName = %q, want canonical name 张三 (must not leak remark)", tc.name, reply.Quote.SenderName)
		}
		if reply.Quote.Text != "第一行 第二行 内容" {
			t.Fatalf("%s: Quote.Text = %q, want normalized single-line text", tc.name, reply.Quote.Text)
		}
	}

	// Verify snapshot deep copy isolates Message.Quote mutations.
	snap1 := b.Snapshot()
	snap1.ChatMessages(conv)[1].Quote.Text = "mutated"
	if got := b.Snapshot().ChatMessages(conv)[1].Quote.Text; got != "第一行 第二行 内容" {
		t.Fatalf("snapshot mutation leaked into core state: %q", got)
	}

	// Verify quote survives BoltDB persistence across node restart.
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	reloaded := testNodeAt(t, "李四", dirB)
	got := reloaded.Snapshot().ChatMessages(conv)
	if len(got) != 2 || got[1].Quote == nil || got[1].Quote.MessageID != orig.ID {
		t.Fatalf("reloaded quote lost: %+v", got)
	}
}

func TestQuoteReplyFileRecalledAndInvalidTargets(t *testing.T) {
	a, b := testNode(t, "甲"), testNode(t, "乙")
	connectNodes(t, a, b)
	conv := direct(t, a, b)

	path := filepath.Join(t.TempDir(), "计划.pdf")
	if err := os.WriteFile(path, []byte("pdf-bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.sendFile(conv, path, false, ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "B receives file offer", func() bool { return len(b.Snapshot().ChatMessages(conv)) == 1 })
	fileMsg := b.Snapshot().ChatMessages(conv)[0]

	if err := b.sendTextQuoted(conv, "文件我看了", fileMsg.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "A receives file quote reply", func() bool { return len(a.Snapshot().ChatMessages(conv)) == 2 })
	reply := a.Snapshot().ChatMessages(conv)[1]
	if reply.Quote == nil || reply.Quote.Kind != "file" || reply.Quote.FileName != "计划.pdf" || reply.Quote.Text != "[文件] 计划.pdf" {
		t.Fatalf("unexpected file quote: %+v", reply.Quote)
	}

	// Recalled or nonexistent message cannot be quoted.
	if err := a.execute(domain.Command{Kind: domain.RecallMessage, ConversationID: conv, MessageID: fileMsg.ID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "B sees recall", func() bool { return b.Snapshot().ChatMessages(conv)[0].Recalled })
	if err := b.sendTextQuoted(conv, "再引用一次", fileMsg.ID); err == nil {
		t.Fatal("quoting a recalled message succeeded unexpectedly")
	}
	if err := b.sendTextQuoted(conv, "引用不存在", "nonexistent-id"); err == nil {
		t.Fatal("quoting a nonexistent message succeeded unexpectedly")
	}
}

func TestQuoteReplyRejectedForLegacyGoIMAndCompatPeers(t *testing.T) {
	a, b := testNode(t, "新版"), testNode(t, "旧版")
	connectNodes(t, a, b)
	conv := direct(t, b, a)
	_ = direct(t, a, b)
	peerB := b.Snapshot().Self.ID

	if err := b.sendText(conv, "旧版本原文"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "A receives B text", func() bool { return len(a.Snapshot().ChatMessages(conv)) == 1 })
	orig := a.Snapshot().ChatMessages(conv)[0]

	// Legacy GoIM (< 0.3.4): rejected with clear version message.
	a.mu.Lock()
	if i := peerIndex(&a.data.State, peerB); i >= 0 {
		a.data.State.Peers[i].QuoteSupported = false
	}
	a.mu.Unlock()
	err := a.sendTextQuoted(conv, "尝试引用", orig.ID)
	if err == nil || !strings.Contains(err.Error(), "低于 0.3.4") {
		t.Fatalf("legacy GoIM quote err = %v, want version unsupported error", err)
	}

	// Neiwangtong peer: rejected with Neiwangtong reason.
	a.mu.Lock()
	if i := peerIndex(&a.data.State, peerB); i >= 0 {
		a.data.State.Peers[i].Transport = transportNWT
	}
	a.mu.Unlock()
	err = a.sendTextQuoted(conv, "尝试引用内网通", orig.ID)
	if err == nil || !strings.Contains(err.Error(), "内网通") {
		t.Fatalf("neiwangtong quote err = %v, want neiwangtong unsupported error", err)
	}

	// IPMSG/FeiQ peer: rejected with FeiQ/IPMSG reason.
	a.mu.Lock()
	if i := peerIndex(&a.data.State, peerB); i >= 0 {
		a.data.State.Peers[i].Transport = legacyIPMSG
	}
	a.mu.Unlock()
	err = a.sendTextQuoted(conv, "尝试引用飞秋", orig.ID)
	if err == nil || !strings.Contains(err.Error(), "飞秋") {
		t.Fatalf("ipmsg quote err = %v, want feiq/ipmsg unsupported error", err)
	}

	// Ensure none of the rejected replies were persisted or delivered.
	if got := len(a.Snapshot().ChatMessages(conv)); got != 1 {
		t.Fatalf("rejected replies polluted sender history: got %d messages", got)
	}
}

func TestQuoteSanitizationOnReceive(t *testing.T) {
	a, b := testNode(t, "A"), testNode(t, "B")
	connectNodes(t, a, b)
	conv := direct(t, a, b)
	peerA := a.Snapshot().Self.ID

	dirty := domain.Message{
		ID:             newID(),
		ConversationID: conv,
		SenderID:       peerA,
		Kind:           "text",
		Text:           "hello",
		Quote: &domain.MessageQuote{
			MessageID:  "id-1\x00\n",
			SenderID:   peerA,
			SenderName: "A\x07\tName",
			Kind:       "unknown-kind",
			Text:       strings.Repeat("汉", 600),
		},
	}
	if err := b.receiveMessage(peerA, envelope{Type: "message", Message: dirty}); err != nil {
		t.Fatal(err)
	}
	got := b.Snapshot().ChatMessages(conv)[0]
	if got.Quote == nil {
		t.Fatal("sanitized quote unexpectedly nil")
	}
	if got.Quote.MessageID != "id-1" || got.Quote.SenderName != "A Name" || got.Quote.Kind != "text" {
		t.Fatalf("unexpected sanitized quote metadata: %+v", got.Quote)
	}
	if len([]rune(got.Quote.Text)) > maxWireQuoteRunes {
		t.Fatalf("sanitized quote text too long: %d runes", len([]rune(got.Quote.Text)))
	}
}

func TestQuoteReplyMixedDraftOfflineAndRecallClear(t *testing.T) {
	a, b := testNode(t, "A"), testNode(t, "B")
	connectNodes(t, a, b)
	conv := direct(t, a, b)
	_ = direct(t, b, a)
	peerA := a.Snapshot().Self.ID

	if err := a.sendText(conv, "需要回复的原文"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "B receives original", func() bool { return len(b.Snapshot().ChatMessages(conv)) == 1 })
	orig := b.Snapshot().ChatMessages(conv)[0]

	// Pure attachment draft with QuoteMessageID must fail cleanly without sending the file.
	attachment := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(attachment, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	onlyFile := []domain.ChatDraftPart{{Path: attachment}}
	if err := b.execute(domain.Command{Kind: domain.SaveDraft, ConversationID: conv, DraftParts: onlyFile}); err != nil {
		t.Fatal(err)
	}
	err := b.execute(domain.Command{Kind: domain.SendChatDraft, ConversationID: conv, DraftParts: onlyFile, QuoteMessageID: orig.ID})
	if err == nil || !strings.Contains(err.Error(), "需要包含文字内容") {
		t.Fatalf("pure attachment quoted draft err = %v, want text-required error", err)
	}
	if len(b.Snapshot().ChatMessages(conv)) != 1 {
		t.Fatalf("failed quoted draft unexpectedly sent attachment: %+v", b.Snapshot().ChatMessages(conv))
	}

	// Mixed draft (attachment + text) attaches Quote to the text message.
	mixed := []domain.ChatDraftPart{{Path: attachment}, {Text: "附上说明"}}
	if err := b.execute(domain.Command{Kind: domain.SaveDraft, ConversationID: conv, DraftParts: mixed}); err != nil {
		t.Fatal(err)
	}
	if err := b.execute(domain.Command{Kind: domain.SendChatDraft, ConversationID: conv, DraftParts: mixed, QuoteMessageID: orig.ID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "A receives mixed draft with quote", func() bool { return len(a.Snapshot().ChatMessages(conv)) == 3 })
	reply := a.Snapshot().ChatMessages(conv)[2]
	if reply.Kind != "text" || reply.Quote == nil || reply.Quote.MessageID != orig.ID {
		t.Fatalf("mixed draft text missing quote: %+v", reply)
	}

	// Recalling the quoted reply clears persisted Message.Quote.
	if err := b.execute(domain.Command{Kind: domain.RecallMessage, ConversationID: conv, MessageID: reply.ID}); err != nil {
		t.Fatal(err)
	}
	if recalled := b.Snapshot().ChatMessages(conv)[2]; recalled.Quote != nil {
		t.Fatalf("recalled reply retained Quote: %+v", recalled.Quote)
	}

	// Offline GoIM peer without QuoteSupported reports the offline unconfirmed reason.
	b.mu.Lock()
	if i := peerIndex(&b.data.State, peerA); i >= 0 {
		b.data.State.Peers[i].Online = false
		b.data.State.Peers[i].QuoteSupported = false
	}
	b.mu.Unlock()
	err = b.sendTextQuoted(conv, "离线引用", orig.ID)
	if err == nil || !strings.Contains(err.Error(), "当前离线") {
		t.Fatalf("offline unconfirmed peer quote err = %v, want offline reason", err)
	}
}
