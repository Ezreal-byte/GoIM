//go:build linux

package desktop

import (
	"testing"
	"time"
)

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

	// Early NotificationClosed racing ahead of trackNotificationIDLocked suppresses stale tracking.
	client.closedEarly = make(map[uint32]time.Time)
	client.forgetNotificationID(9999)
	client.trackNotificationIDLocked(9999, "conv-dnd")
	if _, exists := client.byID[9999]; exists {
		t.Fatal("expected early-closed notification 9999 not to be tracked")
	}

	// Markup escaping and NUL byte stripping.
	if got := sanitizeDBusNotificationText("a < b && c > d\x00!", true); got != "a &lt; b &amp;&amp; c &gt; d!" {
		t.Fatalf("sanitizeDBusNotificationText(markup=true) = %q", got)
	}
	if got := sanitizeDBusNotificationText("raw <ok>\x00", false); got != "raw <ok>" {
		t.Fatalf("sanitizeDBusNotificationText(markup=false) = %q", got)
	}
}
