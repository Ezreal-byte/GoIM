package desktop

import (
	"bytes"
	"testing"
	"time"

	"github.com/vivaui/viva/app"

	"goim/internal/domain"
)

func TestUnreadBadgeIconDrawsRedDotOnTopRight(t *testing.T) {
	size := 32
	base := app.StatusIcon{Size: size, RGBA: make([]byte, size*size*4)}
	for i := 0; i < len(base.RGBA); i += 4 {
		base.RGBA[i] = 30
		base.RGBA[i+1] = 100
		base.RGBA[i+2] = 220
		base.RGBA[i+3] = 255
	}
	badged := unreadBadgeIcon(base)
	if bytes.Equal(base.RGBA, badged.RGBA) {
		t.Fatal("unreadBadgeIcon did not modify icon pixels")
	}
	// Verify a pixel near the top-right badge center is bright red.
	redFound := false
	for y := 0; y < size/2; y++ {
		for x := size / 2; x < size; x++ {
			i := (y*size + x) * 4
			if badged.RGBA[i] > 220 && badged.RGBA[i+1] < 90 && badged.RGBA[i+2] < 90 && badged.RGBA[i+3] == 255 {
				redFound = true
				break
			}
		}
	}
	if !redFound {
		t.Fatal("expected vivid red unread dot in top-right quadrant")
	}
	// Original base buffer must remain immutable.
	if base.RGBA[0] != 30 || base.RGBA[2] != 220 {
		t.Fatal("unreadBadgeIcon mutated source icon RGBA")
	}

	// macOS template icon must drop Template:true so the red dot is never tinted monochrome (Critical #4).
	macTemplate := app.StatusIcon{Size: 44, RGBA: make([]byte, 44*44*4), Template: true}
	macBadged := unreadBadgeIcon(macTemplate)
	if macBadged.Template {
		t.Fatal("unreadBadgeIcon must clear Template on macOS so red dot renders in color")
	}
}

func TestPersistentTrayUnreadBadgeAndClickableNotificationJump(t *testing.T) {
	state := shellTestState(t)
	state.Settings.Shortcuts = nil
	state.Settings.Sound, state.Settings.DesktopNotifications = false, false
	state.Conversations[0].Unread = 0
	state.Conversations[1].Unread = 0
	h := newShellTestHarness(t, state)
	h.ui.selectConversation("conv-group")
	h.settle()

	host := &trayReminderTestHost{}
	app.UseApplicationRunner(func(start func(app.Host) error) error { return start(host) })
	t.Cleanup(func() { app.UseApplicationRunner(nil) })

	if err := app.RunApplication(func(application *app.Application) error {
		window, err := application.OpenWindow(app.Config{Title: "GoIM"}, nil)
		if err != nil {
			return err
		}
		defer window.Close()

		size := 16
		normal := app.StatusIcon{Size: size, RGBA: bytes.Repeat([]byte{40, 110, 230, 255}, size*size)}
		unreadIcon := unreadBadgeIcon(normal)
		tray, err := application.AddStatusItem(app.StatusItemConfig{Icon: normal})
		if err != nil {
			return err
		}

		r := desktopRuntime{
			ui: h.ui, backend: h.ui.backend, application: application, window: window, tray: tray,
			post: func(func()) {}, seen: make(map[string]bool), heardTransfers: make(map[string]bool),
			conversationWindows: make(map[string]*detachedConversationWindow),
			trayNormal:          normal, trayUnread: unreadIcon, trayFlash: attentionIcon(normal),
		}
		defer r.stopAttention()
		for _, m := range h.ui.state.Messages {
			r.seen[m.ID] = true
		}
		for _, tr := range h.ui.state.Transfers {
			r.heardTransfers[tr.ID] = true
		}

		// 1. Hide window to tray and receive an incoming message in conv-alice.
		window.Hide()
		h.ui.windowFocusKnown, h.ui.windowActive = true, false
		h.ui.state.Conversations[1].Unread = 1
		h.ui.state.Messages = append(h.ui.state.Messages, domain.Message{
			ID: "msg-bg-alice", ConversationID: "conv-alice", SenderID: "peer-a", Kind: "text", Text: "在吗？",
		})
		h.ui.state.Revision++
		r.observe()

		if !r.trayHasUnread {
			t.Fatal("expected trayHasUnread=true after incoming unread message")
		}
		// 2. Blink for 12s and expire -> tray MUST settle on the persistent red-dot icon, NOT plain normal!
		now := time.Now()
		r.tickAttention(now)
		r.tickAttention(now.Add(15 * time.Second))
		if r.flashOn {
			t.Fatal("expected blink timer stopped after 12s")
		}
		if !bytes.Equal(host.tray.icon.RGBA, unreadIcon.RGBA) {
			t.Fatal("expected tray icon to remain on persistent unread red-dot icon after blink ends")
		}

		// 3. Clicking notification for conv-alice while hidden restores window and opens conv-alice directly!
		r.openNotificationChat("conv-alice")
		if window.Hidden() {
			t.Fatal("clicking notification did not show main window")
		}
		if h.ui.section != sectionMessages || h.ui.selected != "conv-alice" {
			t.Fatalf("clicking notification opened section=%s selected=%s, want messages/conv-alice", h.ui.section, h.ui.selected)
		}

		// 4. Clearing unread restores plain trayNormal icon.
		h.ui.state.Conversations[1].Unread = 0
		h.ui.state.Revision++
		r.observe()
		if r.trayHasUnread || !bytes.Equal(host.tray.icon.RGBA, normal.RGBA) {
			t.Fatal("expected plain normal tray icon once all unread messages are cleared")
		}

		// 5. Clicking a notification while locked (even if a profile popover was open before lock)
		// records pendingNotificationConv, and unlocking jumps directly without being blocked!
		h.ui.openMemberProfile("peer-a", h.ui.lastBody)
		lockedState := h.ui.state
		lockedState.Locked = true
		lockedState.Conversations[0].Unread = 2
		lockedState.Revision++
		h.backend.setState(lockedState)
		h.ui.refresh()
		r.observe()
		if h.ui.memberProfile != "" {
			t.Fatal("locking must clear open memberProfile popover")
		}
		r.openNotificationChat("conv-group")
		if r.pendingNotificationConv != "conv-group" {
			t.Fatalf("expected pendingNotificationConv=conv-group while locked, got %q", r.pendingNotificationConv)
		}
		unlockedState := lockedState
		unlockedState.Locked = false
		unlockedState.Revision++
		h.backend.setState(unlockedState)
		h.ui.refresh()
		r.observe()
		if r.pendingNotificationConv != "" || h.ui.selected != "conv-group" {
			t.Fatalf("unlocking did not jump to pending notification conversation: pending=%q selected=%q",
				r.pendingNotificationConv, h.ui.selected)
		}

		// 5b. Clicking notification for already-selected conversation while chatFind is open closes search and scrolls to end.
		h.ui.chatFind.open = true
		h.ui.chatScrollToEnd = false
		r.openNotificationChat("conv-group")
		if h.ui.chatFind.open || !h.ui.chatScrollToEnd {
			t.Fatalf("openNotificationChat on active chat should close search & scroll to end: find=%v scroll=%v",
				h.ui.chatFind.open, h.ui.chatScrollToEnd)
		}

		// 5c. Hidden conversation notification is ignored safely.
		h.ui.state.Conversations[1].Hidden = true
		r.openNotificationChat("conv-alice")
		if h.ui.selected != "conv-group" {
			t.Fatalf("hidden conversation should not be selected, got %q", h.ui.selected)
		}
		h.ui.state.Conversations[1].Hidden = false

		// 6. Dismissing unread tray reminder clears the persistent red-dot icon immediately.
		r.dismissUnreadTrayReminder()
		if r.trayHasUnread || !bytes.Equal(host.tray.icon.RGBA, normal.RGBA) {
			t.Fatal("dismissUnreadTrayReminder did not restore plain tray icon")
		}

		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
