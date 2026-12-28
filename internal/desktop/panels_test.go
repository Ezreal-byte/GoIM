package desktop

import (
	"encoding/json"
	"fmt"
	"github.com/vivaui/viva/gfx"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	vivaheadless "github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type panelTestHarness struct {
	t        *testing.T
	panels   *Panels
	tree     gfx.Tree
	driver   *app.Driver
	wake     app.Invalidator
	module   string
	state    domain.State
	theme    ui.Theme
	bounds   ui.Rect
	commands []domain.Command
	media    *mediaWorker
	mediaGen uint64
}

func panelTestDefaultState(t *testing.T) domain.State {
	t.Helper()
	return domain.State{
		Self:     domain.Peer{ID: "self", Name: "我"},
		Settings: domain.DefaultSettings(t.TempDir()),
		Version:  "test-build",
		Revision: 1,
	}
}

func panelTestNewHarness(t *testing.T, module string, state domain.State) *panelTestHarness {
	t.Helper()
	return panelTestNewHarnessBounds(t, module, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 960,
	})
}

func panelTestNewHarnessBounds(t *testing.T, module string, state domain.State, bounds ui.Rect) *panelTestHarness {
	t.Helper()
	h := &panelTestHarness{
		t:      t,
		panels: &Panels{},
		module: module,
		state:  state,
		theme:  ui.LightTheme(),
		bounds: bounds,
	}
	h.panels.Init(&h.tree, &h.wake)
	t.Cleanup(h.panels.page.Close)
	h.panels.OnWake(state)
	h.panels.updateLists(state)
	h.media = newMediaWorker(func() { h.wake.Invalidate() })
	h.panels.setMediaSubmit(h.media.submitOne)
	t.Cleanup(h.media.close)
	driver, err := app.NewDriver(app.Config{
		Title:  "panel driver test",
		Width:  int(bounds.X + bounds.Width),
		Height: int(bounds.Y + bounds.Height),
		Tree:   &h.tree,
		Paint: func(canvas *gfx.Canvas, _ ui.Size) {
			h.panels.Draw(canvas, h.theme, h.bounds, h.module, h.state, h.submit)
		},
		OnKey:       h.panels.Key,
		OnShortcut:  h.panels.Shortcut,
		OnPointer:   h.panels.Pointer,
		OnScroll:    h.panels.Wheel,
		TextInput:   h.panels.TextInput,
		OnWake:      h.onWake,
		Invalidator: &h.wake,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.driver = driver
	t.Cleanup(driver.Close)
	h.requestMediaAvailability()
	h.waitMedia()
	return h
}

func (h *panelTestHarness) submit(command domain.Command) {
	h.commands = append(h.commands, command)
}

func (h *panelTestHarness) clearCommands() {
	h.commands = nil
}

func (h *panelTestHarness) snapshotCommands() []domain.Command {
	return slices.Clone(h.commands)
}

func (h *panelTestHarness) publish(state domain.State) {
	h.t.Helper()
	h.state = state
	h.panels.OnWake(state)
	h.requestMediaAvailability()
	h.wake.Invalidate()
	if err := h.driver.Pump(); err != nil {
		h.t.Fatal(err)
	}
	h.waitMedia()
}

func (h *panelTestHarness) onWake() {
	h.panels.OnWake(h.state)
	if batch, ok := h.media.take(); ok {
		h.panels.setLocalFileAvailability(batch.files)
		h.panels.applyMediaActions(batch.actions)
	}
	h.panels.updateLists(h.state)
}

func (h *panelTestHarness) requestMediaAvailability() {
	for fileID, file := range h.panels.localFiles {
		if file.path == "" {
			continue
		}
		h.mediaGen++
		h.media.submitOne(mediaJob{
			key:  mediaJobKey{kind: mediaJobFileAvailability, name: fileID},
			kind: mediaJobFileAvailability, path: file.path, fileID: fileID,
			generation:        h.mediaGen,
			previousAvailable: file.available, previousAvailableSet: file.known,
		})
	}
}

func (h *panelTestHarness) waitMedia() {
	h.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !h.media.settled() {
		select {
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				h.t.Fatal(err)
			}
		case <-time.After(time.Millisecond):
		}
		if time.Now().After(deadline) {
			h.t.Fatal("media worker did not settle")
		}
	}
	h.wake.Invalidate()
	if err := h.driver.Pump(); err != nil {
		h.t.Fatal(err)
	}
}

func (h *panelTestHarness) showModule(module string) {
	h.t.Helper()
	if h.module != module && module == panelModuleSettings {
		h.panels.refreshNetwork = true
	}
	h.module = module
	h.wake.Invalidate()
	if err := h.driver.Pump(); err != nil {
		h.t.Fatal(err)
	}
}

func (h *panelTestHarness) findHit(id gfx.ID) (gfx.Hit, bool) {
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.ID == id {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

func (h *panelTestHarness) findHitLabelRole(label string, role gfx.Role) (gfx.Hit, bool) {
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == label && hit.Role == role {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

func (h *panelTestHarness) clickLabelRole(label string, role gfx.Role) {
	h.t.Helper()
	hit, ok := h.findHitLabelRole(label, role)
	if !ok {
		h.t.Fatalf("control %q with role %s is not on screen", label, role)
	}
	h.clickHit(hit)
}

func (h *panelTestHarness) chooseSelect(trigger, option string) {
	h.t.Helper()
	h.clickLabelRole(trigger, gfx.RoleCombobox)
	h.clickLabelRole(option, gfx.RoleOption)
}

func (h *panelTestHarness) click(id gfx.ID) {
	h.t.Helper()
	hit, ok := h.findHit(id)
	if !ok {
		h.t.Fatalf("control %v is not on screen", id)
	}
	h.clickHit(hit)
}

func (h *panelTestHarness) clickHit(hit gfx.Hit) {
	h.t.Helper()
	bounds := hit.Bounds
	if err := h.driver.Click(bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2); err != nil {
		h.t.Fatal(err)
	}
}

func (h *panelTestHarness) hasText(value string) bool {
	h.t.Helper()
	for _, label := range h.driver.Snapshot().Labels {
		if strings.Contains(label.Value, value) {
			return true
		}
	}
	for _, hit := range h.driver.Snapshot().Hits {
		if strings.Contains(hit.Label, value) {
			return true
		}
	}
	return false
}

func (h *panelTestHarness) findText(value string) (gfx.Text, bool) {
	h.t.Helper()
	for _, text := range h.driver.Snapshot().Texts {
		if text.Value == value {
			return text, true
		}
	}
	return gfx.Text{}, false
}

func (h *panelTestHarness) typeInto(id gfx.ID, value string) {
	h.t.Helper()
	h.click(id)
	if err := h.driver.Type(value); err != nil {
		h.t.Fatal(err)
	}
}

func TestTransferAndShareTabsUseTheSameFontSize(t *testing.T) {
	state := transferDesignState(t.TempDir())
	h := panelTestNewHarness(t, panelModuleTransfers, state)
	transfer, ok := h.findText(h.panels.transferLabels[panelTransferPending])
	if !ok {
		t.Fatal("transfer tab is not visible")
	}

	h.showModule(panelModuleShares)
	share, ok := h.findText(h.panels.shareLabels[panelSharesMine])
	if !ok {
		t.Fatal("share tab is not visible")
	}
	if share.Style.Size != transfer.Style.Size {
		t.Fatalf("share tab font size = %.1f, transfer tab = %.1f", share.Style.Size, transfer.Style.Size)
	}
}

func (h *panelTestHarness) requireLastCommand() domain.Command {
	h.t.Helper()
	if len(h.commands) == 0 {
		h.t.Fatal("no command was submitted")
	}
	return h.commands[len(h.commands)-1]
}

func (h *panelTestHarness) requireLayout() {
	h.t.Helper()
	snapshot := h.driver.Snapshot()
	for _, hit := range snapshot.Hits {
		if hit.Bounds.X < h.bounds.X-0.01 ||
			hit.Bounds.Y < h.bounds.Y-0.01 ||
			hit.Bounds.X+hit.Bounds.Width > h.bounds.X+h.bounds.Width+0.01 ||
			hit.Bounds.Y+hit.Bounds.Height > h.bounds.Y+h.bounds.Height+0.01 {
			h.t.Fatalf("control %v is drawn outside supplied bounds: %+v, bounds %+v",
				hit.ID, hit.Bounds, h.bounds)
		}
	}
	for _, problem := range vivaheadless.CheckLayout(snapshot) {
		if problem.Kind != vivaheadless.LayoutClipped {
			h.t.Fatalf("layout %s at %+v for %q: %s",
				problem.Kind, problem.Bounds, problem.Text, problem.Detail)
		}
	}
}

func (h *panelTestHarness) requireDisabled(id gfx.ID) {
	h.t.Helper()
	hit, ok := h.findHit(id)
	if !ok {
		h.t.Fatalf("control %v is not on screen", id)
	}
	if !hit.Disabled {
		h.t.Fatalf("control %v is not disabled", id)
	}
}

func TestPanelSettingsLayoutAndCategorySwitch(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarness(t, panelModuleSettings, state)

	if !h.hasText("界面语言") || !h.hasText("关闭主窗口") {
		t.Fatal("general settings are not visible")
	}
	snapshot := h.driver.Snapshot()
	for _, hit := range snapshot.Hits {
		if hit.Bounds.X < h.bounds.X-0.01 ||
			hit.Bounds.Y < h.bounds.Y-0.01 ||
			hit.Bounds.X+hit.Bounds.Width > h.bounds.X+h.bounds.Width+0.01 ||
			hit.Bounds.Y+hit.Bounds.Height > h.bounds.Y+h.bounds.Height+0.01 {
			t.Fatalf("control %v is drawn outside supplied bounds: %+v, bounds %+v", hit.ID, hit.Bounds, h.bounds)
		}
	}
	for _, problem := range vivaheadless.CheckLayout(snapshot) {
		if problem.Kind != vivaheadless.LayoutClipped {
			t.Fatalf("layout %s at %+v for %q: %s", problem.Kind, problem.Bounds, problem.Text, problem.Detail)
		}
	}

	category, ok := h.findHit(h.panels.ids.settingsCategories.At(0))
	if !ok {
		t.Fatal("general category is not interactive")
	}
	if category.Bounds.X < h.bounds.X || category.Bounds.X+category.Bounds.Width > h.bounds.X+panelSettingsWidth+0.01 {
		t.Fatalf("category control is outside the 300px rail: %+v", category.Bounds)
	}
	contentFound := false
	for _, label := range snapshot.Labels {
		if label.Value == "界面语言" {
			contentFound = true
			if label.Bounds.X <= h.bounds.X+panelSettingsWidth {
				t.Fatalf("settings content starts inside the category rail: %+v", label.Bounds)
			}
			break
		}
	}
	if !contentFound {
		t.Fatal("language row is not visible")
	}
	fullHeight := h.bounds.Height
	h.bounds.Height = 420
	h.publish(state)
	beforeScroll := h.panels.settingsScroll[panelSettingsGeneral]
	if err := h.driver.Scroll(gfx.ScrollEvent{
		X: h.bounds.X + panelSettingsWidth + 400, Y: h.bounds.Y + 300,
		DeltaY: 240, Precise: true,
	}); err != nil {
		t.Fatal(err)
	}
	if h.panels.settingsScroll[panelSettingsGeneral] <= beforeScroll {
		t.Fatal("wheel input did not scroll the settings content")
	}
	h.bounds.Height = fullHeight
	h.publish(state)

	h.click(h.panels.ids.settingsCategories.At(1))
	if !h.hasText("恢复默认") || !h.hasText("点击键帽录制组合键") {
		t.Fatal("shortcuts page did not replace the general page")
	}
	if h.hasText("界面语言") {
		t.Fatal("general settings remained visible after switching category")
	}

	h.click(h.panels.ids.settingsCategories.At(2))
	if !h.hasText("软件更新与局域网更新源") || !h.hasText("复制版本信息") || !h.hasText("开源许可") {
		t.Fatal("about page is incomplete")
	}
	if h.hasText("界面语言") {
		t.Fatal("general settings remained visible on the about page")
	}
	h.click(h.panels.ids.aboutCopyVersion)
	if clipboard := h.driver.Clipboard(); !strings.Contains(clipboard, "GoIM test-build") ||
		!strings.Contains(clipboard, "Go ") || !strings.Contains(clipboard, "Viva ") {
		t.Fatalf("version copy = %q", clipboard)
	}
	if err := h.driver.Scroll(gfx.ScrollEvent{
		X: h.bounds.X + panelSettingsWidth + 400, Y: h.bounds.Y + 300,
		DeltaY: 320, Precise: true,
	}); err != nil {
		t.Fatal(err)
	}
	if !h.hasText("应用版本") {
		t.Fatal("about page build info is incomplete after scrolling")
	}
	if err := h.driver.Scroll(gfx.ScrollEvent{
		X: h.bounds.X + panelSettingsWidth + 400, Y: h.bounds.Y + 300,
		DeltaY: -320, Precise: true,
	}); err != nil {
		t.Fatal(err)
	}
	h.click(h.panels.ids.aboutLicense)
	if !h.hasText("GoIM 应用许可证") {
		t.Fatal("license page did not open")
	}
	h.click(h.panels.ids.aboutCopyLicense)
	if clipboard := h.driver.Clipboard(); !strings.Contains(clipboard, "GoIM — Apache License 2.0") {
		t.Fatalf("license copy = %q", clipboard)
	}
	if h.panels.TextInput(app.TextInputContext{}) != nil {
		t.Fatal("panels unexpectedly supplied native text editing")
	}
}

func TestPanelSettingsSubmitsSettingCommands(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1500,
	})

	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsAppearance)))
	h.click(h.panels.ids.settingsThemeTiles[1])
	command := h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "color_scheme" || command.Value != "dark" {
		t.Fatalf("dark scheme command = %+v", command)
	}
	h.clearCommands()
	h.click(h.panels.ids.settingsThemeTiles[2])
	command = h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "color_scheme" || command.Value != "cobalt" {
		t.Fatalf("color_scheme command = %+v", command)
	}

	h.clearCommands()
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNotifications)))
	h.click(h.panels.ids.settingsNotification)
	command = h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "desktop_notifications" || command.Bool {
		t.Fatalf("notification command = %+v", command)
	}

	h.clearCommands()
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsTransfers)))
	h.chooseSelect("同名文件", "每次询问")
	command = h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "duplicate_policy" || command.Value != "ask" {
		t.Fatalf("duplicate-policy command = %+v", command)
	}

	h.clearCommands()
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsChat)))
	h.clickLabelRole("Ctrl+Enter 发送", gfx.RoleRadio)
	command = h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "send_key" || command.Value != "Ctrl+Enter" {
		t.Fatalf("send-key command = %+v", command)
	}

	h.clearCommands()
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNotifications)))
	h.click(h.panels.ids.settingsSound)
	command = h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "sound" || !command.Bool {
		t.Fatalf("sound command = %+v", command)
	}

	h.clearCommands()
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsGeneral)))
	h.click(h.panels.ids.settingsCloseToTray)
	command = h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "close_to_tray" || command.Bool {
		t.Fatalf("close-to-tray command = %+v", command)
	}

	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	h.clickLabelRole("使用的网络", gfx.RoleCombobox)
	if _, open := h.findHitLabelRole("自动选择", gfx.RoleOption); !open {
		t.Fatal("network select did not open")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if _, open := h.findHitLabelRole("自动选择", gfx.RoleOption); open {
		t.Fatal("Escape did not close the network select")
	}
	h.clearCommands()
	h.chooseSelect("使用的网络", "自动选择")
	if len(h.commands) != 0 {
		t.Fatalf("selecting the current network mode submitted %+v", h.commands)
	}
}

func TestPanelSettingsRefreshesNetworkAdaptersOnEntryAndRequest(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarnessBounds(t, panelModuleTransfers, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1500,
	})

	adapters := []net.Interface{{Name: "Panel Ethernet", Flags: net.FlagUp}}
	calls := 0
	h.panels.listNetworks = func() ([]net.Interface, error) {
		calls++
		return append([]net.Interface(nil), adapters...), nil
	}
	h.panels.refreshNetworks()
	if calls != 1 || len(h.panels.networks) != 1 {
		t.Fatalf("initial adapter refresh: calls=%d networks=%+v", calls, h.panels.networks)
	}

	h.publish(state)
	if calls != 1 {
		t.Fatalf("an ordinary repaint re-enumerated adapters: calls=%d", calls)
	}

	adapters = append(adapters, net.Interface{Name: "Panel Wi-Fi", Flags: net.FlagUp})
	h.showModule(panelModuleSettings)
	if calls != 2 {
		t.Fatalf("entering Settings did not refresh adapters: calls=%d", calls)
	}
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	if len(h.panels.networkChoices) != 3 ||
		h.panels.networkChoices[1].value != "Panel Ethernet" ||
		h.panels.networkChoices[2].value != "Panel Wi-Fi" {
		t.Fatalf("adapter change was not reflected after Settings entry: %+v", h.panels.networkChoices)
	}
	h.requireLayout()

	adapters = adapters[:1]
	h.click(h.panels.ids.settingsRefreshNet)
	if calls != 3 {
		t.Fatalf("explicit refresh did not enumerate adapters: calls=%d", calls)
	}
	if len(h.panels.networks) != 1 || h.panels.networks[0].value != "Panel Ethernet" {
		t.Fatalf("removed adapter remained listed: %+v", h.panels.networks)
	}
	h.requireLayout()
}

func TestPanelSettingsDefersNetworkChangeDuringTransfers(t *testing.T) {
	state := panelTestDefaultState(t)
	state.Transfers = []domain.Transfer{
		{ID: "active-send", Direction: "send", Status: "transferring", Name: "a.bin", Size: 100, Done: 10},
		{ID: "active-receive", Direction: "receive", Status: "verifying", Name: "b.bin", Size: 100, Done: 100},
	}
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 932, Height: 1800,
	})
	h.panels.listNetworks = func() ([]net.Interface, error) {
		return []net.Interface{
			{Name: "Alpha", Flags: net.FlagUp},
			{Name: "Beta", Flags: net.FlagUp},
		}, nil
	}
	h.panels.refreshNetworks()
	h.publish(state)
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	if len(h.panels.networkChoices) != 3 {
		t.Fatalf("network choices = %+v", h.panels.networkChoices)
	}

	choose := func(index int) {
		t.Helper()
		h.clearCommands()
		h.chooseSelect("使用的网络", h.panels.networkChoices[index].label)
	}
	choose(2)
	if len(h.commands) != 0 {
		t.Fatalf("an active transfer allowed an immediate network command: %+v", h.commands)
	}
	if h.panels.networkChange.value != "Beta" {
		t.Fatalf("network mediation state = %+v", h.panels.networkChange)
	}
	for _, text := range []string{"有 2 个传输正在进行", "如需立即切换请先取消相关传输", "传输结束后切换"} {
		if !h.hasText(text) {
			t.Fatalf("network mediation prompt is missing %q: %+v", text, h.panels.networkChange)
		}
	}
	h.requireLayout()

	h.click(h.panels.ids.networkCancel)
	if h.panels.networkChange.value != "" || len(h.commands) != 0 {
		t.Fatalf("canceling the network change submitted work: %+v", h.commands)
	}

	choose(2)
	h.click(h.panels.ids.networkDefer)
	command := h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "network" || command.Value != "Beta" {
		t.Fatalf("deferred network command = %+v", command)
	}

	state.Settings.Network = "auto"
	state.Settings.PendingNetwork = "Beta"
	state.Revision++
	h.publish(state)
	if !h.hasText("传输结束后将切换至 Beta · 已连接") {
		t.Fatal("pending network was not shown as deferred")
	}
	if state.Settings.Network != "auto" {
		t.Fatalf("UI applied the pending network locally: %+v", state.Settings)
	}

	state.Transfers = nil
	state.Settings.PendingNetwork = ""
	state.Revision++
	h.publish(state)
	h.clearCommands()
	h.chooseSelect("使用的网络", h.panels.networkChoices[1].label)
	command = h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "network" || command.Value != "Alpha" {
		t.Fatalf("idle network command = %+v", command)
	}
}

func TestPanelSettingsDirectoryPickerSuccessAndCancel(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1080,
	})
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsTransfers)))
	directory := t.TempDir()
	if err := h.driver.QueueOpenDirectory(directory, nil); err != nil {
		t.Fatal(err)
	}

	h.click(h.panels.ids.settingsChooseDir)
	command := h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "download_dir" || command.Value != directory {
		t.Fatalf("directory command = %+v", command)
	}
	request, ok := h.driver.LastOpenDirectoryRequest()
	if !ok || request.Title == "" {
		t.Fatalf("directory picker request = %+v, observed %v", request, ok)
	}

	h.clearCommands()
	var shown []string
	h.panels.toast = func(title, detail string, tone components.ToastType) { shown = append(shown, title) }
	if err := h.driver.QueueOpenDirectory("", app.ErrCanceled); err != nil {
		t.Fatal(err)
	}
	h.click(h.panels.ids.settingsChooseDir)
	if len(h.commands) != 0 {
		t.Fatalf("canceling the directory picker submitted commands: %+v", h.commands)
	}
	if len(shown) != 0 {
		t.Fatalf("canceling the directory picker produced an error: %v", shown)
	}
}

func TestPanelShortcutRecordingConflictAndDefaults(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1080,
	})
	h.click(h.panels.ids.settingsCategories.At(1))
	if h.panels.shortcutEdit != -1 {
		t.Fatalf("a shortcut row started in recording mode: index %d", h.panels.shortcutEdit)
	}

	h.click(h.panels.ids.shortcutRecord.At(1))
	if h.panels.shortcutEdit != 1 {
		t.Fatalf("recording did not start on the chosen row: index %d", h.panels.shortcutEdit)
	}
	handled, err := h.driver.ShortcutChord(gfx.ModifierControl, 'f')
	if err != nil || !handled {
		t.Fatalf("recording Ctrl+F: handled=%v err=%v", handled, err)
	}
	if h.panels.shortcutKeys != "Ctrl+F" {
		t.Fatalf("recorded keys = %q", h.panels.shortcutKeys)
	}
	if !h.hasText("与“会话内搜索”冲突") {
		t.Fatal("conflicting shortcut was not explained")
	}

	h.clearCommands()
	if _, ok := h.findHit(h.panels.ids.shortcutSave.At(1)); ok {
		h.click(h.panels.ids.shortcutSave.At(1))
	}
	if h.panels.shortcutEdit != 1 {
		t.Fatalf("a conflicted shortcut closed the recording dialog: index %d", h.panels.shortcutEdit)
	}
	if len(h.commands) != 0 {
		t.Fatalf("conflicting shortcut was saved: %+v", h.commands)
	}

	handled, err = h.driver.ShortcutChord(gfx.ModifierControl|gfx.ModifierShift, 'x')
	if err != nil || !handled {
		t.Fatalf("recording Ctrl+Shift+X: handled=%v err=%v", handled, err)
	}
	if h.panels.shortcutEdit != 1 || h.panels.shortcutKeys != "Ctrl+Shift+X" {
		t.Fatalf("second recording closed or missed the dialog: index=%d keys=%q", h.panels.shortcutEdit, h.panels.shortcutKeys)
	}
	h.clearCommands()
	h.click(h.panels.ids.shortcutSave.At(1))
	command := h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "shortcuts" {
		t.Fatalf("shortcut save command = %+v", command)
	}
	var shortcuts []domain.Shortcut
	if err := json.Unmarshal([]byte(command.Value), &shortcuts); err != nil {
		t.Fatalf("shortcut JSON: %v\n%s", err, command.Value)
	}
	if len(shortcuts) != len(state.Settings.Shortcuts) || shortcuts[1].Keys != "Ctrl+Shift+X" {
		t.Fatalf("saved shortcuts = %+v", shortcuts)
	}
	if h.panels.shortcutEdit != -1 {
		t.Fatal("shortcut recording remained active after save")
	}

	h.clearCommands()
	h.click(h.panels.ids.shortcutReset)
	if !h.panels.resetShortcuts || !h.hasText("恢复默认只会重置快捷键") {
		t.Fatal("reset confirmation was not shown")
	}
	h.click(h.panels.ids.shortcutConfirmReset)
	command = h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "reset_shortcuts" {
		t.Fatalf("shortcut reset command = %+v", command)
	}
}

func panelTestTransferIndex(entries []panelTransferEntry, id string) int {
	for index, entry := range entries {
		if entry.transfer.ID == id {
			return index
		}
	}
	return -1
}

func TestPanelTransfersSubmitActionsAndOpenCompletedFiles(t *testing.T) {
	completedPath := filepath.Join(t.TempDir(), "received.txt")
	if err := os.WriteFile(completedPath, []byte("received"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	state := panelTestDefaultState(t)
	state.Settings.DownloadDir = filepath.Join(state.Settings.DownloadDir, "not-created-yet")
	state.Peers = []domain.Peer{
		{ID: "peer-a", Name: "Alice"},
		{ID: "peer-b", Name: "Bob"},
	}
	state.Transfers = []domain.Transfer{
		{ID: "receive-offer", PeerID: "peer-a", Direction: "receive", Status: "offered", Name: "report.txt", Size: 100, UpdatedAt: now},
		{ID: "sending", PeerID: "peer-b", Direction: "send", Status: "transferring", Name: "photo.png", Size: 1000, Done: 250, Speed: 100, UpdatedAt: now.Add(-time.Minute)},
		{ID: "completed", PeerID: "peer-a", Direction: "receive", Status: "completed", Name: "received.txt", Size: 8, Done: 8, Path: completedPath, UpdatedAt: now.Add(-2 * time.Minute)},
		{ID: "failed", PeerID: "peer-b", Direction: "send", Status: "failed", Name: "broken.bin", Size: 50, Error: "源文件不可用", UpdatedAt: now.Add(-3 * time.Minute)},
	}
	state.Revision = 2
	h := panelTestNewHarnessBounds(t, panelModuleTransfers, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1120,
	})
	if len(h.panels.transferIncoming) != 1 || len(h.panels.transferPending) != 1 || len(h.panels.transferFinished) != 2 {
		t.Fatalf("transfer groups: incoming=%d active=%d finished=%d", len(h.panels.transferIncoming), len(h.panels.transferPending), len(h.panels.transferFinished))
	}
	incoming, sending := h.panels.transferIncoming[0], h.panels.transferPending[0]
	if incoming.peer != "Alice" || sending.peer != "Bob" {
		t.Fatal("per-recipient transfer labels are wrong")
	}
	h.click(h.panels.ids.transferDirectory)
	h.waitMedia()
	if path, ok := h.driver.LastRevealedPath(); !ok || path != state.Settings.DownloadDir {
		t.Fatalf("receive directory = %q, observed %v", path, ok)
	}

	savePath := filepath.Join(t.TempDir(), "chosen.txt")
	if err := h.driver.QueueSaveFile(savePath, nil); err != nil {
		t.Fatal(err)
	}
	var command domain.Command
	h.click(incoming.ids.accept)
	command = h.requireLastCommand()
	if command.Kind != domain.AcceptTransfer || command.TransferID != "receive-offer" || len(command.Paths) != 0 {
		t.Fatalf("accept command = %+v", command)
	}

	h.clearCommands()
	h.click(incoming.ids.more)
	h.click(incoming.ids.saveAs)
	command = h.requireLastCommand()
	if command.Kind != domain.AcceptTransfer || command.TransferID != "receive-offer" ||
		len(command.Paths) != 1 || command.Paths[0] != savePath {
		t.Fatalf("save-as command = %+v", command)
	}
	if request, ok := h.driver.LastSaveFileRequest(); !ok || request.SuggestedName != "report.txt" {
		t.Fatalf("save picker request = %+v, observed %v", request, ok)
	}

	h.clearCommands()
	h.click(incoming.ids.more)
	h.click(incoming.ids.reject)
	command = h.requireLastCommand()
	if command.Kind != domain.RejectTransfer || command.TransferID != "receive-offer" {
		t.Fatalf("reject command = %+v", command)
	}

	h.clearCommands()
	h.click(sending.ids.cancel)
	command = h.requireLastCommand()
	if command.Kind != domain.CancelTransfer || command.TransferID != "sending" {
		t.Fatalf("cancel command = %+v", command)
	}

	h.clickLabelRole(h.panels.transferLabels[panelTransferPending], gfx.RoleTab)
	if err := h.driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if h.panels.transferFilter != panelTransferFinished {
		t.Fatal("Right arrow did not select the completed transfer tab")
	}
	completedIndex := panelTestTransferIndex(h.panels.transferFinished, "completed")
	failedIndex := panelTestTransferIndex(h.panels.transferFinished, "failed")
	if completedIndex < 0 || failedIndex < 0 {
		t.Fatal("finished transfers are missing")
	}

	completed := h.panels.transferFinished[completedIndex]
	h.click(completed.ids.open)
	h.waitMedia()
	if path, ok := h.driver.LastOpenedPath(); !ok || path != completedPath {
		t.Fatalf("opened path = %q, observed %v", path, ok)
	}
	h.click(completed.ids.more)
	h.click(completed.ids.reveal)
	h.waitMedia()
	if path, ok := h.driver.LastRevealedPath(); !ok || path != completedPath {
		t.Fatalf("revealed path = %q, observed %v", path, ok)
	}

	h.clearCommands()
	h.click(h.panels.transferFinished[failedIndex].ids.retry)
	command = h.requireLastCommand()
	if command.Kind != domain.RetryTransfer || command.TransferID != "failed" {
		t.Fatalf("retry command = %+v", command)
	}
}

func TestPanelTransferAndShareTablesSearchFilterLongNamesAndThemes(t *testing.T) {
	now := time.Now()
	longName := "北岭计划 · 跨部门交付资料与最终验收清单第一版修改稿.xlsx"
	state := panelTestDefaultState(t)
	state.Peers = []domain.Peer{{ID: "peer-a", Name: "林晚"}}
	state.Transfers = []domain.Transfer{
		{ID: "long", PeerID: "peer-a", Direction: "receive", Status: "offered", Name: longName, Size: 100, UpdatedAt: now},
		{ID: "short", PeerID: "peer-a", Direction: "receive", Status: "completed", Name: "设计规范_v2.1.pdf", Size: 200, Done: 200, UpdatedAt: now.Add(-time.Minute)},
		{ID: "active", PeerID: "peer-a", Direction: "send", Status: "transferring", Name: "项目素材包.zip", Size: 1000, Done: 300, Speed: 100, UpdatedAt: now.Add(-2 * time.Minute)},
		{ID: "failed", PeerID: "peer-a", Direction: "receive", Status: "failed", Name: "failed.zip", Error: "源文件不可用", UpdatedAt: now.Add(-3 * time.Minute)},
	}
	for index := range 60 {
		state.Transfers = append(state.Transfers, domain.Transfer{
			ID: fmt.Sprintf("history-%d", index), PeerID: "peer-a", Direction: "receive",
			Status: "completed", Name: fmt.Sprintf("归档文件-%02d.zip", index), Size: 1000, Done: 1000,
			UpdatedAt: now.Add(time.Duration(index+3) * -time.Minute),
		})
	}
	state.Files = []domain.File{
		{ID: "share-long", Name: longName, Size: 100, SenderID: "self", Shared: true, CreatedAt: now},
		{ID: "share-other", Name: "品牌资产库.zip", Size: 200, SenderID: "peer-a", Shared: true, CreatedAt: now.Add(-time.Minute)},
	}
	state.Revision = 2

	h := panelTestNewHarnessBounds(t, panelModuleTransfers, state, ui.Rect{X: 68, Y: 0, Width: 1372, Height: 620})
	h.requireLayout()
	if len(h.panels.transferRows) != 64 || len(h.panels.transferIncoming) != 1 ||
		len(h.panels.transferPending) != 1 || len(h.panels.transferFinished) != 62 {
		t.Fatalf("transfer list groups: total=%d incoming=%d active=%d finished=%d",
			len(h.panels.transferRows), len(h.panels.transferIncoming), len(h.panels.transferPending), len(h.panels.transferFinished))
	}
	if !h.hasText(longName) || !h.hasText("30%") {
		t.Fatal("long transfer name or progress is not visible")
	}
	h.typeInto(h.panels.ids.transferSearch, "设计规范")
	if !h.hasText("设计规范_v2.1.pdf") || h.hasText("项目素材包.zip") {
		t.Fatal("transfer search did not filter by file name")
	}
	h.panels.transferSearch.SetText("")
	h.publish(state)
	h.clickLabelRole(h.panels.transferLabels[panelTransferIncoming], gfx.RoleTab)
	if !h.hasText(longName) || h.hasText("归档文件-59.zip") {
		t.Fatal("incoming filter is not exclusive")
	}
	h.panels.transferSearch.SetText("")
	h.clickLabelRole(h.panels.transferLabels[panelTransferFinished], gfx.RoleTab)
	h.theme = ui.DarkTheme()
	h.publish(state)
	h.requireLayout()
	if !h.hasText("文件名") || !h.hasText("状态") {
		t.Fatal("dark transfer table is incomplete")
	}

	h.showModule(panelModuleShares)
	h.requireLayout()
	if len(h.panels.sharesAll) != 2 || len(h.panels.sharesMine) != 1 {
		t.Fatalf("share rows: all=%d mine=%d", len(h.panels.sharesAll), len(h.panels.sharesMine))
	}
	if !h.hasText("品牌资产库.zip") || h.hasText(longName) {
		t.Fatal("member shares should be visible first")
	}
	h.clickLabelRole(h.panels.shareLabels[panelSharesMine], gfx.RoleTab)
	if !h.hasText(longName) {
		t.Fatal("share table is incomplete")
	}
	h.typeInto(h.panels.ids.shareSearch, "品牌")
	if !h.hasText("暂无共享文件") {
		t.Fatal("share search did not filter by file name")
	}
	h.panels.shareSearch.SetText("")
	h.publish(state)
	h.theme = ui.LightTheme()
	h.publish(state)
	h.requireLayout()
	if !h.hasText("名称") || !h.hasText("分享时间") {
		t.Fatal("light share table is incomplete")
	}
}

func TestPanelFileTablesLocalizeEnglishChrome(t *testing.T) {
	previous := i18n.Language()
	i18n.SetLanguage(i18n.English)
	t.Cleanup(func() { i18n.SetLanguage(previous) })

	now := time.Now()
	state := panelTestDefaultState(t)
	state.Transfers = []domain.Transfer{
		{ID: "offer", Direction: "receive", Status: "offered", Name: "release.zip", Size: 10, UpdatedAt: now},
		{ID: "failed", Direction: "receive", Status: "failed", Name: "missing.zip", Error: "源文件不可用", UpdatedAt: now.Add(-time.Minute)},
	}
	state.Files = []domain.File{{
		ID: "share", Name: "release.zip", Size: 10, SenderID: "self", Shared: true, CreatedAt: now,
	}}
	state.Revision = 2

	h := panelTestNewHarness(t, panelModuleTransfers, state)
	for _, label := range []string{"All 2", "Awaiting acceptance 1", "In progress 0", "Finished 1",
		"File name", "Peer", "Size", "Search files"} {
		if !h.hasText(label) {
			t.Fatalf("English transfer UI is missing %q", label)
		}
	}
	if !h.hasText("Failed · Source file unavailable") {
		t.Fatal("English transfer UI does not show the failed-transfer reason")
	}

	h.showModule(panelModuleShares)
	h.clickLabelRole(h.panels.shareLabels[panelSharesMine], gfx.RoleTab)
	for _, label := range []string{"Size · Items", "Access", "Date shared", "Search files"} {
		if !h.hasText(label) {
			t.Fatalf("English share UI is missing %q", label)
		}
	}
}

func panelTestShareIndex(entries []panelShareEntry, id string) int {
	for index, entry := range entries {
		if entry.file.ID == id {
			return index
		}
	}
	return -1
}

func TestPanelSharesAddFilterGetRemoveAndOpen(t *testing.T) {
	root := t.TempDir()
	ownPath := filepath.Join(root, "own.txt")
	if err := os.WriteFile(ownPath, []byte("own"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	state := panelTestDefaultState(t)
	state.Peers = []domain.Peer{{ID: "peer-a", Name: "Alice"}}
	state.Files = []domain.File{
		{ID: "own-share", Name: "own.txt", Size: 3, SenderID: "self", SourcePath: ownPath, Shared: true, CreatedAt: now},
		{ID: "remote-share", Name: "remote.txt", Size: 5, SenderID: "peer-a", Shared: true, CreatedAt: now.Add(-time.Minute)},
		{ID: "private", Name: "private.txt", Shared: false, CreatedAt: now.Add(-2 * time.Minute)},
	}
	state.Revision = 2
	h := panelTestNewHarness(t, panelModuleShares, state)
	if len(h.panels.sharesAll) != 2 || h.panels.shareLabels[0] != "成员共享 1" ||
		h.panels.shareLabels[1] != "我的分享 1" || h.panels.shareFilter != panelSharesRemote {
		t.Fatalf("share groups = %v, labels = %v", len(h.panels.sharesAll), h.panels.shareLabels)
	}
	ownIndex := panelTestShareIndex(h.panels.sharesAll, "own-share")
	remoteIndex := panelTestShareIndex(h.panels.sharesAll, "remote-share")
	if ownIndex < 0 || remoteIndex < 0 {
		t.Fatal("shared file rows are missing")
	}

	h.clickLabelRole(h.panels.shareLabels[panelSharesMine], gfx.RoleTab)
	if h.panels.shareFilter != panelSharesMine {
		t.Fatal("own-shares filter did not change")
	}
	if _, ok := h.findHit(h.panels.ids.shareMenuGet); ok {
		t.Fatal("own share was rendered with a remote-only Get action")
	}
	h.click(h.panels.sharesMine[0].moreID)
	h.click(h.panels.ids.shareMenuOpen)
	h.waitMedia()
	if path, ok := h.driver.LastOpenedPath(); !ok || path != ownPath {
		t.Fatalf("opened share path = %q, observed %v", path, ok)
	}
	h.click(h.panels.sharesMine[0].moreID)
	h.click(h.panels.ids.shareMenuFolder)
	h.waitMedia()
	if path, ok := h.driver.LastRevealedPath(); !ok || path != ownPath {
		t.Fatalf("revealed share path = %q, observed %v", path, ok)
	}
	h.clearCommands()
	h.click(h.panels.sharesMine[0].moreID)
	h.click(h.panels.ids.shareMenuUnshare)
	command := h.requireLastCommand()
	if command.Kind != domain.RemoveShare || command.FileID != "own-share" {
		t.Fatalf("remove-share command = %+v", command)
	}

	h.clickLabelRole(h.panels.shareLabels[panelSharesRemote], gfx.RoleTab)
	if _, ok := h.findHit(h.panels.ids.shareMenuUnshare); ok {
		t.Fatal("remote share was rendered with a Remove action")
	}
	h.clearCommands()
	h.click(h.panels.sharesRemote[0].copyID)
	command = h.requireLastCommand()
	if command.Kind != domain.GetShared || command.FileID != "remote-share" {
		t.Fatalf("get-shared command = %+v", command)
	}

	h.clearCommands()
	h.click(h.panels.ids.sharesRefresh)
	command = h.requireLastCommand()
	if command.Kind != domain.RefreshShares {
		t.Fatalf("refresh-shares command = %+v", command)
	}
}

func TestPanelSharesUseWakeCachedTransferPathsAndUnavailableOwnFiles(t *testing.T) {
	root := t.TempDir()
	ownPath := filepath.Join(root, "deleted-own.txt")
	oldPath := filepath.Join(root, "old-receive.txt")
	latestPath := filepath.Join(root, "latest-receive.txt")
	for _, path := range []string{ownPath, oldPath, latestPath} {
		if err := os.WriteFile(path, []byte("shared"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(ownPath); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	state := panelTestDefaultState(t)
	state.Peers = []domain.Peer{{ID: "peer-a", Name: "Alice"}}
	state.Files = []domain.File{
		{ID: "own-deleted", Name: "deleted-own.txt", SenderID: "self", SourcePath: ownPath, Shared: true, CreatedAt: now},
		{ID: "remote-received", Name: "latest-receive.txt", SenderID: "peer-a", Shared: true, CreatedAt: now.Add(-time.Minute)},
	}
	state.Transfers = []domain.Transfer{
		{
			ID: "old-receive", FileID: "remote-received", PeerID: "peer-a",
			Direction: "receive", Status: "completed", Path: oldPath, UpdatedAt: now.Add(-2 * time.Minute),
		},
		{
			ID: "latest-receive", FileID: "remote-received", PeerID: "peer-a",
			Direction: "receive", Status: "completed", Path: latestPath, UpdatedAt: now.Add(-time.Minute),
		},
	}
	state.Revision = 2
	h := panelTestNewHarness(t, panelModuleShares, state)
	h.requireLayout()

	remoteIndex := panelTestShareIndex(h.panels.sharesAll, "remote-received")
	if remoteIndex < 0 {
		t.Fatal("remote shared file is missing")
	}
	remote := h.panels.sharesAll[remoteIndex]
	if remote.path != latestPath || !remote.available || remote.state != "本地文件可用" {
		t.Fatalf("remote completed receive was not resolved to the latest path: %+v", remote)
	}
	ownIndex := panelTestShareIndex(h.panels.sharesAll, "own-deleted")
	if ownIndex < 0 {
		t.Fatal("own shared file is missing")
	}
	own := h.panels.sharesAll[ownIndex]
	if own.path != ownPath || own.available || own.state != "源文件当前不可用" {
		t.Fatalf("deleted own share availability = %+v", own)
	}

	h.clickLabelRole(h.panels.shareLabels[panelSharesRemote], gfx.RoleTab)
	h.click(h.panels.sharesRemote[0].moreID)
	h.click(h.panels.ids.shareMenuOpen)
	h.waitMedia()
	if path, ok := h.driver.LastOpenedPath(); !ok || path != latestPath {
		t.Fatalf("opened remote share = %q, observed %v", path, ok)
	}

	h.clickLabelRole(h.panels.shareLabels[panelSharesMine], gfx.RoleTab)
	h.click(h.panels.sharesMine[0].moreID)
	if _, ok := h.findHit(h.panels.ids.shareMenuOpen); ok {
		t.Fatal("unavailable source still offered a local action")
	}
	_ = h.driver.Key(gfx.KeyEscape, 0)

	h.clickLabelRole(h.panels.shareLabels[panelSharesRemote], gfx.RoleTab)
	if err := os.Remove(latestPath); err != nil {
		t.Fatal(err)
	}
	h.click(h.panels.sharesRemote[0].moreID)
	h.click(h.panels.ids.shareMenuFolder)
	h.waitMedia()
	if path, ok := h.driver.LastRevealedPath(); ok {
		t.Fatalf("missing file was revealed at stale cached path %q", path)
	}
	if !strings.Contains(h.panels.shareToast.message.Description, "本地文件不可用") {
		t.Fatalf("opening a stale cached path did not show a toast: %#v", h.panels.shareToast)
	}

	state.Revision++
	h.publish(state)
	h.click(h.panels.sharesRemote[0].moreID)
	if _, ok := h.findHit(h.panels.ids.shareMenuOpen); ok {
		t.Fatal("deleted received file was not marked unavailable on wake")
	}
	_ = h.driver.Key(gfx.KeyEscape, 0)
	if err := h.driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	h.requireLayout()
}
