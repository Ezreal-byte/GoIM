//go:build linux

package desktop

import "testing"

func TestLinuxNotificationIDTrackingAndEviction(t *testing.T) {
	var activated string
	client := &linuxNotificationClient{
		byID:       make(map[uint32]string),
		onActivate: func(convID string) { activated = convID },
	}

	// Track more than maxTrackedNotifications and verify oldest are evicted cleanly.
	for i := uint32(1); i <= maxTrackedNotifications+5; i++ {
		client.trackNotificationIDLocked(i, "conv-"+string(rune('a'+(i%26))))
	}
	if len(client.byID) != maxTrackedNotifications {
		t.Fatalf("tracked count = %d, want %d", len(client.byID), maxTrackedNotifications)
	}
	if _, exists := client.byID[1]; exists {
		t.Fatal("oldest notification ID 1 should have been evicted")
	}

	// Distinct conversations map independently and consume cleanly.
	client.trackNotificationIDLocked(9001, "conv-alice")
	client.trackNotificationIDLocked(9002, "conv-group")
	convID, cb := client.consumeNotificationID(9002)
	if convID != "conv-group" || cb == nil {
		t.Fatalf("consume(9002) = %q, cb=%v", convID, cb != nil)
	}
	cb(convID)
	if activated != "conv-group" {
		t.Fatalf("activated = %q, want conv-group", activated)
	}
	// Consuming a second time returns empty.
	if again, _ := client.consumeNotificationID(9002); again != "" {
		t.Fatalf("expected consumed ID to be cleared, got %q", again)
	}
	// Forget cleans up on NotificationClosed.
	client.forgetNotificationID(9001)
	if _, exists := client.byID[9001]; exists {
		t.Fatal("expected forgotten ID 9001 removed")
	}
}
