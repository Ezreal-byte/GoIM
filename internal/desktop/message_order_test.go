package desktop

import (
	"testing"
	"time"

	"goim/internal/domain"
)

func TestChatAndHistoryPreserveAppendOrderUnderSkewedTimestamps(t *testing.T) {
	state := shellTestState(t)
	base := time.Date(2026, 12, 19, 17, 53, 55, 0, time.Local)
	state.Messages = []domain.Message{
		{ID: "b1", ConversationID: "conv-alice", SenderID: "self", Kind: "text", Text: "测试一下-B1", CreatedAt: base, Status: "sent"},
		{ID: "a1", ConversationID: "conv-alice", SenderID: "peer-a", Kind: "text", Text: "测试一下-A1", CreatedAt: base.Add(52 * time.Second), Status: "delivered"},
		{ID: "b2", ConversationID: "conv-alice", SenderID: "self", Kind: "text", Text: "测试222-B2", CreatedAt: base.Add(7 * time.Second), Status: "sent"},
		{ID: "a2", ConversationID: "conv-alice", SenderID: "peer-a", Kind: "text", Text: "cesium-A2", CreatedAt: base.Add(60 * time.Second), Status: "delivered"},
		{ID: "b3", ConversationID: "conv-alice", SenderID: "self", Kind: "text", Text: "111-B3", CreatedAt: base.Add(14 * time.Second), Status: "sent"},
	}

	h := newShellTestHarnessAtSize(t, state, 1440, 960)
	h.ui.selectConversation("conv-alice")
	h.settle()

	wantChat := []string{"b1", "a1", "b2", "a2", "b3"}
	if len(h.ui.messages) != len(wantChat) {
		t.Fatalf("chat message count = %d, want %d", len(h.ui.messages), len(wantChat))
	}
	prevY := float32(-1)
	for i, id := range wantChat {
		if h.ui.messages[i].ID != id {
			t.Fatalf("chat messages[%d].ID = %q, want %q", i, h.ui.messages[i].ID, id)
		}
		hit, ok := h.findHit(h.ui.messageIDs[id])
		if !ok {
			t.Fatalf("message %q was not rendered in chat timeline", id)
		}
		if prevY >= 0 && hit.Bounds.Y <= prevY {
			t.Fatalf("message %q rendered at Y=%v, expected strictly below previous Y=%v", id, hit.Bounds.Y, prevY)
		}
		prevY = hit.Bounds.Y
	}

	hist := newHistoryWindowView(newShellTestBackend(state), "conv-alice")
	defer hist.Close()
	wantHistory := []string{"b3", "a2", "b2", "a1", "b1"}
	if len(hist.rows) != len(wantHistory) {
		t.Fatalf("history row count = %d, want %d", len(hist.rows), len(wantHistory))
	}
	for i, id := range wantHistory {
		if hist.rows[i].message.ID != id {
			t.Fatalf("history rows[%d].ID = %q, want %q", i, hist.rows[i].message.ID, id)
		}
	}
}
