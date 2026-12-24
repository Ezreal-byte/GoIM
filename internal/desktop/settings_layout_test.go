package desktop

import (
	"encoding/json"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func (h *panelTestHarness) findLabel(value string) (app.Label, bool) {
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == value {
			return label, true
		}
	}
	return app.Label{}, false
}

func TestSettingsLayoutCapsWidthAndUses38DPControls(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 1600, Height: 1800,
	})
	if h.panels.settingsWidth != panelSettingsContentMax {
		t.Fatalf("settings content width = %.1f, want %.1f", h.panels.settingsWidth, panelSettingsContentMax)
	}
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsAppearance)))
	themeHit, ok := h.findHitLabelRole(i18n.T("明亮"), gfx.RoleRadio)
	if !ok {
		t.Fatal("theme choice is not visible")
	}
	if themeHit.Bounds.Height != panelSettingsControlH {
		t.Fatalf("theme choice height = %.1f, want %.1f", themeHit.Bounds.Height, panelSettingsControlH)
	}

	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsTransfers)))
	duplicate, ok := h.findHitLabelRole(i18n.T("同名文件"), gfx.RoleCombobox)
	if !ok {
		t.Fatal("duplicate-policy select is not visible")
	}
	if duplicate.Bounds.Height != panelSettingsControlH {
		t.Fatalf("select height = %.1f, want %.1f", duplicate.Bounds.Height, panelSettingsControlH)
	}

	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	if !h.hasText(i18n.T("自动")) {
		t.Fatal("manual connection does not default to Automatic")
	}
	protocol, ok := h.findHitLabelRole(i18n.T("连接方式"), gfx.RoleCombobox)
	if !ok {
		t.Fatal("connection select is not visible")
	}
	address, ok := h.findHit(h.panels.settingsExtra.connectAddress)
	if !ok {
		t.Fatal("connection address is not visible")
	}
	if protocol.Bounds.Height != panelSettingsControlH || address.Bounds.Height != panelSettingsControlH {
		t.Fatalf("connection controls are %.1f/%.1f high, want %.1f",
			protocol.Bounds.Height, address.Bounds.Height, panelSettingsControlH)
	}

	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsSecurity)))
	if _, visible := h.findHit(h.panels.settingsExtra.passwordNew); visible {
		t.Fatal("password fields appeared before the dialog opened")
	}
	h.click(h.panels.settingsExtra.passwordTrigger)
	password, ok := h.findHit(h.panels.settingsExtra.passwordNew)
	if !ok {
		t.Fatal("new-password field is not visible")
	}
	if password.Bounds.Height != panelSettingsControlH {
		t.Fatalf("password field height = %.1f, want %.1f", password.Bounds.Height, panelSettingsControlH)
	}
	h.click(h.panels.settingsExtra.passwordNew)
	if err := h.driver.Type("secret1"); err != nil {
		t.Fatal(err)
	}
	if got := h.panels.settingsExtra.password.Text(); got != "secret1" {
		t.Fatalf("password keyboard input = %q", got)
	}
}

func TestSettingsLayoutStacksRowsWhenNarrow(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 932, Height: 1800,
	})
	if !h.panels.settingsNarrow || h.panels.settingsWidth >= panelSettingsNarrowAt {
		t.Fatalf("narrow layout state = narrow:%v width:%.1f", h.panels.settingsNarrow, h.panels.settingsWidth)
	}
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsAppearance)))
	label, ok := h.findLabel("主题")
	if !ok {
		t.Fatal("theme label is not visible")
	}
	control, ok := h.findHitLabelRole(i18n.T("明亮"), gfx.RoleRadio)
	if !ok {
		t.Fatal("theme control is not visible")
	}
	if control.Bounds.Y <= label.Bounds.Y {
		t.Fatalf("narrow row did not stack: label %+v, control %+v", label.Bounds, control.Bounds)
	}
	h.requireLayout()
}

func TestSettingsConnectionFormSubmitsAutomaticTransport(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1800,
	})
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	h.click(h.panels.settingsExtra.connectAddress)
	if err := h.driver.Type("192.168.1.44"); err != nil {
		t.Fatal(err)
	}
	h.clearCommands()
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	command := h.requireLastCommand()
	if command.Kind != domain.Connect || command.Address != "192.168.1.44" || command.Transport != domain.TransportAuto {
		t.Fatalf("automatic connection command = %+v", command)
	}
}

func TestManualConnectionSelectorKeepsTheDialogOpenOnEscape(t *testing.T) {
	h := newShellTestHarness(t, shellMinimalState(t))
	h.clickID(h.ui.ids.titleConnect)
	h.clickLabel("连接方式")
	if _, ok := h.findHitLabel("飞鸽／飞秋兼容"); !ok {
		t.Fatal("the available transports did not open")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.findHitLabel("飞鸽／飞秋兼容"); ok || !h.hasHit(h.ui.ids.connectField) {
		t.Fatal("Escape should dismiss the list and leave the address field in the dialog")
	}
	h.clickLabel("连接方式")
	h.clickLabel("GoIM")
	h.clickLabel("连接方式")
	h.clickLabel("自动")
	h.typeInto(h.ui.ids.connectField, "192.168.1.44")
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if command := h.lastCommand(); command.Kind != domain.Connect ||
		command.Address != "192.168.1.44" || command.Transport != domain.TransportAuto {
		t.Fatalf("manual connection command = %+v", command)
	}
}

func TestCompatibilitySwitchSubmitsSavedPort(t *testing.T) {
	state := panelTestDefaultState(t)
	state.Settings.Neiwangtong = domain.CompatibilityConfig{Enabled: true, Port: 9011}
	state.NeiwangtongStatus.Active = true
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1800,
	})
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	editor := &h.panels.settingsExtra.compat[0]

	h.click(editor.portID)
	if err := h.driver.Type("0"); err != nil {
		t.Fatal(err)
	}
	h.clearCommands()
	h.click(editor.toggleID)
	command := h.requireLastCommand()
	if command.Kind != domain.SetCompatibility || command.Transport != domain.TransportNeiwangtong ||
		command.Compatibility.Enabled || command.Compatibility.Port != 9011 {
		t.Fatalf("compatibility toggle command = %+v", command)
	}
}

func TestCompatibilityPortSavesOnEnter(t *testing.T) {
	state := panelTestDefaultState(t)
	state.Settings.IPMSG = domain.CompatibilityConfig{Enabled: true, Port: domain.IPMSGPort}
	state.IPMSGStatus.Active = true
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1800,
	})
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	editor := &h.panels.settingsExtra.compat[1]
	editor.field.SetText("")
	h.click(editor.portID)
	if err := h.driver.Type("2426"); err != nil {
		t.Fatal(err)
	}
	h.clearCommands()
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	command := h.requireLastCommand()
	if command.Kind != domain.SetCompatibility || command.Transport != domain.TransportIPMSG ||
		!command.Compatibility.Enabled || command.Compatibility.Port != 2426 {
		t.Fatalf("compatibility port command = %+v", command)
	}
}

func TestCompatibilityFailureKeepsSavedStateAndAllowsRetry(t *testing.T) {
	state := panelTestDefaultState(t)
	state.Settings.Neiwangtong = domain.CompatibilityConfig{Enabled: true, Port: 9011}
	state.NeiwangtongStatus = domain.CompatibilityStatus{Problem: "启动失败"}
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1800,
	})
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	editor := &h.panels.settingsExtra.compat[0]

	before, ok := h.findHit(editor.toggleID)
	if !ok || !before.Checked {
		t.Fatalf("saved enabled state was not shown: %+v", before)
	}
	h.click(editor.toggleID)
	if command := h.requireLastCommand(); command.Kind != domain.SetCompatibility || command.Compatibility.Enabled {
		t.Fatalf("compatibility toggle command = %+v", command)
	}

	h.publish(state)
	after, ok := h.findHit(editor.toggleID)
	if !ok || !after.Checked {
		t.Fatalf("failed save left the switch unsaved: %+v", after)
	}
	save, ok := h.findHit(editor.saveID)
	if !ok || save.Disabled {
		t.Fatalf("failed compatibility service cannot be retried: %+v", save)
	}
}

func TestShortcutKeycapDialogFocusCancelClearAndDefault(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1080,
	})
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsShortcuts)))
	if !h.hasText("应用内") || !h.hasText("全局") {
		t.Fatal("shortcut scopes are not grouped")
	}

	h.click(h.panels.ids.shortcutRecord.At(2))
	if h.panels.shortcutEdit != 2 {
		t.Fatalf("keycap did not open recording: index %d", h.panels.shortcutEdit)
	}
	if focused := h.driver.Snapshot().Focused; focused != h.panels.ids.shortcutSave.At(2) {
		t.Fatalf("dialog focus = %v, want save %v", focused, h.panels.ids.shortcutSave.At(2))
	}
	h.click(h.panels.ids.shortcutCancel.At(2))
	if h.panels.shortcutEdit != -1 || len(h.commands) != 0 {
		t.Fatalf("cancel left recording state or submitted: index=%d commands=%+v", h.panels.shortcutEdit, h.commands)
	}

	h.click(h.panels.ids.shortcutRecord.At(2))
	h.click(h.panels.ids.shortcutDialogClear.At(2))
	h.clearCommands()
	h.click(h.panels.ids.shortcutSave.At(2))
	command := h.requireLastCommand()
	var shortcuts []domain.Shortcut
	if err := json.Unmarshal([]byte(command.Value), &shortcuts); err != nil {
		t.Fatal(err)
	}
	if shortcuts[2].Keys != "" || shortcuts[1].Keys != state.Settings.Shortcuts[1].Keys {
		t.Fatalf("clear changed other shortcuts: %+v", shortcuts)
	}

	h.click(h.panels.ids.shortcutRecord.At(2))
	h.click(h.panels.ids.shortcutDialogReset.At(2))
	h.clearCommands()
	h.click(h.panels.ids.shortcutSave.At(2))
	command = h.requireLastCommand()
	if err := json.Unmarshal([]byte(command.Value), &shortcuts); err != nil {
		t.Fatal(err)
	}
	if shortcuts[2].Keys != "Ctrl+Shift+N" {
		t.Fatalf("default shortcut = %q", shortcuts[2].Keys)
	}
}

func TestShortcutRecordingEscapeRestoresKeycapFocus(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
		X: 68, Y: 0, Width: 1372, Height: 1080,
	})
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsShortcuts)))
	h.click(h.panels.ids.shortcutRecord.At(2))
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if h.panels.shortcutEdit != -1 || len(h.commands) != 0 {
		t.Fatalf("Escape left recording or submitted: index=%d commands=%+v", h.panels.shortcutEdit, h.commands)
	}
	if focused := h.driver.Snapshot().Focused; focused != h.panels.ids.shortcutRecord.At(2) {
		t.Fatalf("focus after Escape = %v, want keycap %v", focused, h.panels.ids.shortcutRecord.At(2))
	}
}

func TestSettingsLayoutLocaleEntriesLoadAfterMainCatalog(t *testing.T) {
	previous := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	i18n.SetLanguage(i18n.English)
	if got := i18n.T("自动"); got != "Automatic" {
		t.Fatalf("automatic = %q", got)
	}
	if got := i18n.T("录制快捷键"); got != "Record shortcut" {
		t.Fatalf("record shortcut = %q", got)
	}
}

func TestDesktopFeatureEnglishCopy(t *testing.T) {
	previous := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	i18n.SetLanguage(i18n.English)
	for source, want := range map[string]string{
		"开机自启":   "Launch at login",
		"诊断与反馈":  "Diagnostics and feedback",
		"导出脱敏报告": "Export redacted report",
	} {
		if got := i18n.T(source); got != want {
			t.Errorf("%q = %q, want %q", source, got, want)
		}
	}
}

func TestSettingsHeaderDoesNotShowTransientSavingStatus(t *testing.T) {
	h := panelTestNewHarness(t, panelModuleSettings, panelTestDefaultState(t))
	h.panels.pending = &panelPendingSetting{kind: panelPendingValue, setting: "theme", value: "dark"}
	h.publish(h.state)
	if h.hasText("保存中") {
		t.Fatal("automatic settings save exposed a transient saving status in the header")
	}
	if !h.hasText("修改后自动保存") {
		t.Fatal("automatic-save explanation is missing")
	}
	if h.hasText("设置自动保存在本机") {
		t.Fatal("sidebar duplicates the automatic-save explanation")
	}
}

func TestGeneralSettingsToggleHardwareAcceleration(t *testing.T) {
	t.Setenv("VIVA_SOFTWARE_RENDERING", "1")
	state := panelTestDefaultState(t)
	h := panelTestNewHarness(t, panelModuleSettings, state)
	h.panels.settingsTab = panelSettingsGeneral
	h.wake.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Scroll(gfx.ScrollEvent{X: 700, Y: 500, DeltaY: 1400}); err != nil {
		t.Fatal(err)
	}
	if !h.hasText("当前本次以软件渲染运行；关闭后下次直接启动也将保持软件渲染") {
		t.Fatal("expected compatibility session hint while VIVA_SOFTWARE_RENDERING=1")
	}

	sw, ok := h.findHitLabelRole("硬件加速", gfx.RoleSwitch)
	if !ok {
		t.Fatal("hardware acceleration switch is not visible")
	}
	h.clickHit(sw)
	cmd := h.requireLastCommand()
	if cmd.Kind != domain.SetSetting || cmd.Setting != "hardware_acceleration" || cmd.Bool {
		t.Fatalf("hardware acceleration command = %+v", cmd)
	}

	state.Settings.DisableHardwareAcceleration = true
	h.publish(state)
	if !h.hasText("当前以软件渲染（兼容模式）运行；开启并重启后恢复硬件加速") {
		t.Fatal("expected active software rendering description after disabling hardware acceleration")
	}
	h.requireLayout()

	previous := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	i18n.SetLanguage(i18n.English)
	h.wake.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.findHitLabelRole("Hardware acceleration", gfx.RoleSwitch); !ok {
		t.Fatal("English hardware acceleration switch is not visible")
	}
	h.requireLayout()
}

func TestSettingsRedesignAllTenTabsLayoutAndSearch(t *testing.T) {
	state := panelTestDefaultState(t)
	state.Settings.UpdateMirror.Enabled = true
	state.UpdateMirror = domain.UpdateMirrorState{
		Running:       true,
		Endpoint:      "http://192.168.10.12:55556",
		LatestVersion: "0.3.4",
		MaxConcurrent: 6,
	}

	// Verify all 3 sidebar groups and all 10 tabs render cleanly without layout errors
	// across wide/narrow and light/dark combinations.
	combos := []struct {
		name  string
		w, h  float32
		theme ui.Theme
	}{
		{name: "wide-light", w: 1372, h: 960, theme: ui.LightTheme()},
		{name: "wide-dark", w: 1372, h: 960, theme: ui.DarkTheme()},
		{name: "minimum-light", w: 932, h: 700, theme: ui.LightTheme()},
		{name: "minimum-dark", w: 932, h: 700, theme: ui.DarkTheme()},
	}
	for _, combo := range combos {
		t.Run(combo.name, func(t *testing.T) {
			h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
				X: 68, Y: 0, Width: combo.w, Height: combo.h,
			})
			h.theme = combo.theme
			h.publish(state)
			for _, grp := range panelSettingsGroups {
				if !h.hasText(grp.title) {
					t.Fatalf("missing sidebar group heading %q at %.0fx%.0f", grp.title, combo.w, combo.h)
				}
			}
			for _, tab := range panelSettingsOrder {
				id := h.panels.ids.settingsCategories.At(int(tab))
				if _, ok := h.findHit(id); !ok {
					t.Fatalf("settings tab %q is not visible on screen at %.0fx%.0f", panelSettingsLabels[tab], combo.w, combo.h)
				}
				h.click(id)
				h.requireLayout()
			}
		})
	}

	// Verify representative keywords across every reorganized category jump to the right tab.
	queries := []struct {
		query string
		want  panelSettingsTab
		title string
	}{
		{query: "壁纸", want: panelSettingsAppearance, title: "自定义背景"},
		{query: "自动入群", want: panelSettingsChat, title: "自动同意群聊邀请"},
		{query: "打印", want: panelSettingsTransfers, title: "启用打印共享"},
		{query: "更新源", want: panelSettingsAbout, title: "更新源"},
		{query: "清除数据", want: panelSettingsSecurity, title: "清除所有用户数据"},
	}
	for _, tc := range queries {
		h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{
			X: 68, Y: 0, Width: 1372, Height: 900,
		})
		h.typeInto(h.panels.ids.settingsSearch, tc.query)
		h.clickLabelRole(tc.title, gfx.RoleButton)
		if h.panels.settingsTab != tc.want {
			t.Fatalf("search %q -> %q opened tab %v, want %v", tc.query, tc.title, h.panels.settingsTab, tc.want)
		}
	}
}
