package core

import (
	"slices"
	"testing"
	"time"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

func TestGoIMNativeNudgeEndToEndAndCooldown(t *testing.T) {
	a := testNode(t, "Alice")
	b := testNode(t, "Bob")
	a.Connect(b.Address())
	aID, bID := a.Snapshot().Self.ID, b.Snapshot().Self.ID
	eventually(t, "both GoIM peers advertise NudgeSupported", func() bool {
		return a.Snapshot().Peer(bID).NudgeSupported && b.Snapshot().Peer(aID).NudgeSupported
	})

	convID := directID(aID, bID)
	if err := a.execute(domain.Command{Kind: domain.SendNudge, ConversationID: convID, PeerID: bID}); err != nil {
		t.Fatalf("SendNudge failed: %v", err)
	}
	// Sender records local system message.
	if !slices.ContainsFunc(a.Snapshot().ChatMessages(convID), func(m domain.Message) bool {
		return m.Kind == "system" && m.Text == "你发送了一个窗口抖动"
	}) {
		t.Fatal("sender did not record local nudge system message")
	}
	// Receiver records system message and increments NudgeEvent.
	eventually(t, "receiver records incoming nudge and increments NudgeEvent", func() bool {
		s := b.Snapshot()
		return s.NudgeEvent.Sequence == 1 &&
			s.NudgeEvent.ConversationID == convID &&
			s.NudgeEvent.FromID == aID &&
			slices.ContainsFunc(s.ChatMessages(convID), func(m domain.Message) bool {
				return m.Kind == "system" && m.Text == "对方发送了一个窗口抖动"
			})
	})

	// Second nudge within 5 seconds must be rate-limited.
	if err := a.execute(domain.Command{Kind: domain.SendNudge, ConversationID: convID, PeerID: bID}); err == nil {
		t.Fatal("expected 5s cooldown error on rapid second nudge")
	}
}

func TestNeiwangtongIncomingNudgeAndMutedSuppression(t *testing.T) {
	n := testNode(t, "GoIM nudge receiver")
	const wirePeer = "abcdef0123456789abcdef0123456789"
	n.receiveNeiwangtongPeer(neiwangtong.Peer{
		ID: wirePeer, Name: "原版同事", Online: true, NudgeSupported: true,
	})
	convID := directID(n.Snapshot().Self.ID, wirePeer)

	n.receiveNeiwangtongNudge(wirePeer)
	s := n.Snapshot()
	if s.NudgeEvent.Sequence != 1 || s.NudgeEvent.ConversationID != convID {
		t.Fatalf("expected NudgeEvent seq=1, got %+v", s.NudgeEvent)
	}
	// Rapid second incoming nudge within 5s must be dropped.
	n.receiveNeiwangtongNudge(wirePeer)
	if len(n.Snapshot().ChatMessages(convID)) != 1 {
		t.Fatalf("expected rapid incoming nudge to be throttled, got %d messages", len(n.Snapshot().ChatMessages(convID)))
	}

	// Mute conversation and clear receive cooldown: message is still recorded, but NudgeEvent does not fire.
	if err := n.execute(domain.Command{Kind: domain.ToggleMute, ConversationID: convID}); err != nil {
		t.Fatal(err)
	}
	n.mu.Lock()
	n.nudgeRecvAt[wirePeer] = time.Now().Add(-10 * time.Second)
	n.mu.Unlock()
	n.receiveNeiwangtongNudge(wirePeer)
	s = n.Snapshot()
	if s.NudgeEvent.Sequence != 1 {
		t.Fatalf("muted conversation should not trigger window shake, seq=%d", s.NudgeEvent.Sequence)
	}
	if len(s.ChatMessages(convID)) != 2 {
		t.Fatalf("expected muted nudge system message to still be logged, got %d", len(s.ChatMessages(convID)))
	}
}
