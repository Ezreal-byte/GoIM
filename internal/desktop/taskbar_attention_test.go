package desktop

import (
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/app"

	"goim/internal/domain"
)

func TestTaskbarFlashSettingDefaultsOnAndToggles(t *testing.T) {
	prevSupported := taskbarFlashSupported
	taskbarFlashSupported = func() bool { return true }
	t.Cleanup(func() { taskbarFlashSupported = prevSupported })

	for _, disabled := range []bool{false, true} {
		state := panelTestDefaultState(t)
		if state.Settings.DisableTaskbarFlash {
			t.Fatal("new profiles must enable taskbar flashing by default")
		}
		state.Settings.DisableTaskbarFlash = disabled
		h := panelTestNewHarness(t, panelModuleSettings, state)
		h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNotifications)))
		hit, ok := h.findHit(h.panels.settingsExtra.taskbarFlash)
		if !ok || hit.Label != "任务栏闪动" || hit.Checked == disabled {
			t.Fatalf("disabled=%v: taskbar flash switch %+v", disabled, hit)
		}
		h.click(h.panels.settingsExtra.taskbarFlash)
		command := h.requireLastCommand()
		if command.Kind != domain.SetSetting || command.Setting != "disable_taskbar_flash" || command.Bool == disabled {
			t.Fatalf("disabled=%v: command %+v", disabled, command)
		}
	}
}

func TestTaskbarFlashBehaviorAcrossWindowStatesAndSettings(t *testing.T) {
	state := shellTestState(t)
	state.Settings.Shortcuts = nil
	state.Settings.Sound, state.Settings.DesktopNotifications = false, false
	state.Conversations[1].Unread = 0
	h := newShellTestHarness(t, state)
	h.ui.selectConversation("conv-alice")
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

		normal := app.StatusIcon{Size: 1, RGBA: []byte{0, 0, 0, 255}}
		tray, err := application.AddStatusItem(app.StatusItemConfig{Icon: normal})
		if err != nil {
			return err
		}

		var flashed, stopped []string
		r := desktopRuntime{
			ui: h.ui, backend: h.ui.backend, application: application, window: window, tray: tray,
			post: func(func()) {}, seen: make(map[string]bool), heardTransfers: make(map[string]bool),
			conversationWindows: make(map[string]*detachedConversationWindow),
			trayNormal:          normal, trayFlash: attentionIcon(normal),
			flashTaskbarHook: func(target string, _ windowGeometry, _ string) {
				flashed = append(flashed, target)
			},
			stopTaskbarFlashHook: func(target string, _ windowGeometry, _ string) {
				stopped = append(stopped, target)
			},
		}
		defer r.stopAttention()
		for _, message := range h.ui.state.Messages {
			r.seen[message.ID] = true
		}
		for _, transfer := range h.ui.state.Transfers {
			r.heardTransfers[transfer.ID] = true
		}

		arrive := func(id string) {
			c := &h.ui.state.Conversations[1]
			c.Unread++
			h.ui.state.Messages = append(h.ui.state.Messages, domain.Message{
				ID: id, ConversationID: c.ID, SenderID: c.PeerID, Kind: "text", Text: "hello",
			})
			h.ui.state.Revision++
			r.observe()
		}

		// 1. Background main window flashes the taskbar on incoming message.
		h.ui.windowFocusKnown, h.ui.windowActive = true, false
		arrive("bg-1")
		if !slices.Equal(flashed, []string{"main"}) || !r.taskbarFlashing {
			t.Fatalf("background incoming message: flashed=%v taskbarFlashing=%v", flashed, r.taskbarFlashing)
		}

		// 2. Expiring the 12s tray blink keeps the taskbar highlight until the user activates or reads.
		now := time.Now()
		r.tickAttention(now)
		r.tickAttention(now.Add(15 * time.Second))
		if r.flashOn || !r.taskbarFlashing || len(stopped) != 0 {
			t.Fatalf("tray blink timeout should not clear taskbar highlight: flashOn=%v taskbarFlashing=%v stopped=%v", r.flashOn, r.taskbarFlashing, stopped)
		}

		// 3. Disabling taskbar flash in settings immediately stops flashing and prevents future flashes.
		flashed, stopped = nil, nil
		h.ui.state.Settings.DisableTaskbarFlash = true
		r.observe()
		if !slices.Equal(stopped, []string{"main"}) || r.taskbarFlashing {
			t.Fatalf("disabling setting did not stop flash: stopped=%v taskbarFlashing=%v", stopped, r.taskbarFlashing)
		}
		arrive("disabled-1")
		if len(flashed) != 0 {
			t.Fatalf("flashed while disabled: %v", flashed)
		}

		// 4. Re-enabling flash: hidden (closed-to-tray) window must NOT flash taskbar.
		h.ui.state.Settings.DisableTaskbarFlash = false
		window.Hide()
		arrive("hidden-1")
		if len(flashed) != 0 {
			t.Fatalf("hidden window should not flash taskbar: %v", flashed)
		}

		// 5. Detached conversation window in background flashes on message for that conversation.
		detachedUI := newDetachedConversationView(h.ui.backend, "conv-alice")
		defer detachedUI.Close()
		detachedUI.windowFocusKnown, detachedUI.windowActive = true, false
		detachedWin, err := application.OpenWindow(app.Config{Title: detachedUI.detachedTitle()}, nil)
		if err != nil {
			return err
		}
		defer detachedWin.Close()
		r.conversationWindows["conv-alice"] = &detachedConversationWindow{
			id: "conv-alice", ui: detachedUI, window: detachedWin,
		}
		arrive("detached-1")
		if !slices.Equal(flashed, []string{"conv-alice"}) {
			t.Fatalf("detached background window flash = %v, want [conv-alice]", flashed)
		}

		// 6. Clearing unread stops all taskbar flashes.
		stopped = nil
		h.ui.state.Conversations[0].Unread = 0
		h.ui.state.Conversations[1].Unread = 0
		r.observe()
		if !slices.Equal(stopped, []string{"conv-alice"}) {
			t.Fatalf("clearing unread stopped = %v, want [conv-alice]", stopped)
		}

		// 7. Incoming file offer while main window is visible in background flashes taskbar.
		flashed, stopped = nil, nil
		delete(r.conversationWindows, "conv-alice")
		window.Show()
		h.ui.windowFocusKnown, h.ui.windowActive = true, false
		h.ui.state.Transfers = append(h.ui.state.Transfers, domain.Transfer{
			ID: "transfer-offer-new", ConversationID: "conv-alice", PeerID: "peer-a",
			Direction: "receive", Status: "offered", Name: "report.pdf", Size: 1024,
		})
		r.observe()
		if !slices.Equal(flashed, []string{"main"}) {
			t.Fatalf("incoming file offer flashed = %v, want [main]", flashed)
		}

		// 8. Activating / stopAttention clears the taskbar flash.
		r.stopAttention()
		if !slices.Equal(stopped, []string{"main"}) || r.taskbarFlashing {
			t.Fatalf("stopAttention stopped = %v taskbarFlashing=%v", stopped, r.taskbarFlashing)
		}

		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
