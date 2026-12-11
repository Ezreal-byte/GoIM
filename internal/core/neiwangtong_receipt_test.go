package core

import (
	"testing"
	"time"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

func TestNeiwangtongReadReceiptsAndPrivateChatNotice(t *testing.T) {
	n := testNode(t, "GoIM receipt & private")
	const wirePeer = "1234567890abcdef1234567890abcdef"
	n.receiveNeiwangtongPeer(neiwangtong.Peer{ID: wirePeer, Name: "原版同事", Online: true})
	convID := directID(n.Snapshot().Self.ID, wirePeer)

	// 1. Incoming type="8" read receipt must not add messages or increment unread.
	if err := n.receiveNeiwangtongMessage(wirePeer, neiwangtong.DirectMessage{
		PacketID: 10, ID: newID(), IsReadReceipt: true,
	}); err != nil {
		t.Fatal(err)
	}
	if msgs := n.Snapshot().ChatMessages(convID); len(msgs) != 0 {
		t.Fatalf("read receipt created visible chat message: %+v", msgs)
	}

	// 2. Incoming legacy RECEIPT=1 and modern type="1" enqueue pending receipts drained on MarkRead.
	if err := n.receiveNeiwangtongMessage(wirePeer, neiwangtong.DirectMessage{
		PacketID: 21, ID: newID(), ReceiptRequested: true, ReceiptModern: false,
		Parts: []neiwangtong.MessagePart{{Text: "老回执消息"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := n.receiveNeiwangtongMessage(wirePeer, neiwangtong.DirectMessage{
		PacketID: 22, ID: newID(), ReceiptRequested: true, ReceiptModern: true,
		Parts: []neiwangtong.MessagePart{{Text: "新回执消息"}},
	}); err != nil {
		t.Fatal(err)
	}
	n.mu.Lock()
	queued := append([]nativePendingReceipt(nil), n.nativePendingReceipts[convID]...)
	n.mu.Unlock()
	if len(queued) != 2 || queued[0].Modern || !queued[1].Modern || queued[0].PacketID != 21 || queued[1].PacketID != 22 {
		t.Fatalf("unexpected pending receipt queue: %+v", queued)
	}
	if err := n.execute(domain.Command{Kind: domain.MarkRead, ConversationID: convID}); err != nil {
		t.Fatal(err)
	}
	n.mu.Lock()
	remaining := len(n.nativePendingReceipts[convID])
	n.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("MarkRead did not drain pending native receipts: remaining=%d", remaining)
	}

	// 3. Incoming HIDE_RECORD=1 creates system notice (not raw private content) and records 30s reply throttle.
	if err := n.receiveNeiwangtongMessage(wirePeer, neiwangtong.DirectMessage{
		PacketID: 30, ID: newID(), HideRecord: true,
		Parts: []neiwangtong.MessagePart{{Text: "机密文本"}},
	}); err != nil {
		t.Fatal(err)
	}
	msgs := n.Snapshot().ChatMessages(convID)
	last := msgs[len(msgs)-1]
	if last.Kind != "system" || last.Text != "对方发起了密聊（暂不支持密聊）" {
		t.Fatalf("unexpected HIDE_RECORD handling: %+v", last)
	}
	n.mu.Lock()
	repliedAt := n.nativePrivateReplyAt[wirePeer]
	n.mu.Unlock()
	if repliedAt.IsZero() || time.Since(repliedAt) > 5*time.Second {
		t.Fatalf("expected private-chat throttle timestamp to be recorded, got %v", repliedAt)
	}
}
