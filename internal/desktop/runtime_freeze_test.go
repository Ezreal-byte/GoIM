package desktop

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"

	"goim/internal/domain"
)

func TestSendNotificationDoesNotBlockUIThreadWhenDaemonStalls(t *testing.T) {
	done := make(chan struct{})
	defer close(done)

	gate := make(chan struct{})
	var calls atomic.Int32
	r := &desktopRuntime{
		notifyQueue: make(chan queuedNotification, 4),
		notifyFn: func(app.Notification) error {
			calls.Add(1)
			<-gate
			return errors.New("dbus notification daemon stalled")
		},
	}
	go r.runNotificationWorker(done)

	start := time.Now()
	for range 20 {
		r.sendNotification(app.Notification{Title: "GoIM", Body: "hello"}, true)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("sendNotification blocked UI thread for %v", elapsed)
	}

	close(gate)
	deadline := time.Now().Add(2 * time.Second)
	for (calls.Load() == 0 || !r.notificationError.Load()) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if calls.Load() == 0 {
		t.Fatal("notification worker never processed queued items")
	}
	if !r.notificationError.Load() {
		t.Fatal("expected notification error latch to be recorded")
	}
}

func TestAutostartArgsPreserveSoftwareRendering(t *testing.T) {
	if args := autostartArgs(false, false); len(args) != 0 {
		t.Fatalf("hardware acceleration enabled should not add args: %v", args)
	}
	if args := autostartArgs(true, false); len(args) != 1 || args[0] != "--software-rendering" {
		t.Fatalf("disabled hardware acceleration must add --software-rendering, got %v", args)
	}
	if args := autostartArgs(false, true); len(args) != 1 || args[0] != "--software-rendering" {
		t.Fatalf("active VIVA_SOFTWARE_RENDERING env must add --software-rendering, got %v", args)
	}
}

func TestSyncAutostartModeTracksHardwareAccelerationToggle(t *testing.T) {
	t.Setenv("VIVA_SOFTWARE_RENDERING", "")
	var mu sync.Mutex
	var calls []bool
	ch := make(chan bool, 4)

	shell := &UI{}
	shell.panels.settingsExtra.autostart = panelAutostartState{
		known: true, available: true, on: true,
	}
	r := &desktopRuntime{
		ui: shell,
		autostartSetSW: func(enabled, software bool) error {
			if !enabled {
				t.Errorf("unexpected disable call")
			}
			mu.Lock()
			calls = append(calls, software)
			mu.Unlock()
			ch <- software
			return nil
		},
	}

	// Hardware mode on startup: no redundant rewrite.
	r.syncAutostartMode(domain.Settings{DisableHardwareAcceleration: false})
	select {
	case got := <-ch:
		t.Fatalf("unexpected autostart rewrite when hardware mode unchanged: %v", got)
	case <-time.After(50 * time.Millisecond):
	}

	// User disables hardware acceleration: autostart refreshes with software flag.
	r.syncAutostartMode(domain.Settings{DisableHardwareAcceleration: true})
	select {
	case got := <-ch:
		if !got {
			t.Fatal("expected software=true autostart refresh")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for software=true autostart refresh")
	}

	// Repeated observe with same state must not rewrite again.
	r.syncAutostartMode(domain.Settings{DisableHardwareAcceleration: true})
	select {
	case got := <-ch:
		t.Fatalf("unexpected duplicate autostart rewrite: %v", got)
	case <-time.After(50 * time.Millisecond):
	}

	// Re-enabling hardware acceleration refreshes back to software=false.
	r.syncAutostartMode(domain.Settings{DisableHardwareAcceleration: false})
	select {
	case got := <-ch:
		if got {
			t.Fatal("expected software=false autostart refresh")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for software=false autostart refresh")
	}
}

func TestPostOnUIRoutesCallbackAndRespectsShutdown(t *testing.T) {
	done := make(chan struct{})
	posted := 0
	ran := 0
	r := &desktopRuntime{
		ui: &UI{done: done},
		post: func(fn func()) {
			posted++
			fn()
		},
	}
	r.postOnUI(func() { ran++ })
	if posted != 1 || ran != 1 {
		t.Fatalf("expected callback posted and run once, got posted=%d ran=%d", posted, ran)
	}
	close(done)
	r.postOnUI(func() { ran++ })
	if posted != 2 || ran != 1 {
		t.Fatalf("closed UI should skip posted callback, got posted=%d ran=%d", posted, ran)
	}
}
