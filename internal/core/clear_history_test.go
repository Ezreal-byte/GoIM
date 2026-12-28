package core

import (
	"testing"
	"time"

	"goim/internal/domain"
)

func TestClearConversationHistoryPreservesSessionPrefsAndDraft(t *testing.T) {
	dir := t.TempDir()
	n := testNodeAt(t, "甲", dir)

	now := time.Now()
	if err := n.durable(func(p *persisted) []pending {
		s := &p.State
		s.Conversations = append(s.Conversations,
			domain.Conversation{
				ID: "direct:a:b", Kind: "direct", PeerID: "peer-b", Title: "乙",
				Pinned: true, Muted: true, Hidden: false, Opened: true,
				Unread: 3, Draft: "未发送的草稿", Preview: "最后一条", UpdatedAt: now,
			},
			domain.Conversation{
				ID: "direct:a:c", Kind: "direct", PeerID: "peer-c", Title: "丙",
				Unread: 1, Preview: "保留的会话", UpdatedAt: now,
			},
		)
		s.Messages = append(s.Messages,
			domain.Message{ID: "m1", ConversationID: "direct:a:b", SenderID: "peer-b", Kind: "text", Text: "你好", CreatedAt: now},
			domain.Message{ID: "m2", ConversationID: "direct:a:b", SenderID: s.Self.ID, Kind: "text", Text: "最后一条", CreatedAt: now},
			domain.Message{ID: "m3", ConversationID: "direct:a:c", SenderID: "peer-c", Kind: "text", Text: "保留的会话", CreatedAt: now},
		)
		p.MessageTargets["m2"] = []string{"peer-b"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := n.execute(domain.Command{Kind: domain.ClearConversationHistory, ConversationID: "direct:a:b"}); err != nil {
		t.Fatal(err)
	}

	snap := n.Snapshot()
	conv := snap.Conversation("direct:a:b")
	if conv.ID == "" || conv.Hidden || !conv.Pinned || !conv.Muted || !conv.Opened {
		t.Fatalf("session flags were altered: %+v", conv)
	}
	if conv.Unread != 0 || conv.Preview != "" || conv.Draft != "未发送的草稿" {
		t.Fatalf("unexpected cleared conversation state: %+v", conv)
	}
	if len(snap.ChatMessages("direct:a:b")) != 0 {
		t.Fatalf("expected target conversation messages empty, got %+v", snap.ChatMessages("direct:a:b"))
	}
	if len(snap.ChatMessages("direct:a:c")) != 1 {
		t.Fatalf("unrelated conversation messages altered: %+v", snap.ChatMessages("direct:a:c"))
	}

	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := testNodeAt(t, "甲", dir)
	rsnap := reopened.Snapshot()
	rconv := rsnap.Conversation("direct:a:b")
	if rconv.Hidden || !rconv.Pinned || !rconv.Muted || rconv.Draft != "未发送的草稿" || len(rsnap.ChatMessages("direct:a:b")) != 0 {
		t.Fatalf("cleared state did not persist cleanly across restart: conv=%+v msgs=%d", rconv, len(rsnap.ChatMessages("direct:a:b")))
	}
}
