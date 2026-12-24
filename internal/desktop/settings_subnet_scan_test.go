package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func TestNetworkSettingsSubnetScanAddRemoveSaveAndTrigger(t *testing.T) {
	h := panelTestNewHarnessBounds(t, panelModuleSettings, panelTestDefaultState(t), ui.Rect{X: 68, Width: 1372, Height: 2400})
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	e := &h.panels.settingsExtra.subnetScan
	if _, visible := h.findHit(e.enabledID); visible {
		t.Fatal("subnet scan controls visible before expanding card")
	}
	h.clearCommands()
	h.click(e.toggleID)
	if len(h.commands) != 0 {
		t.Fatal("expanding subnet scan card emitted unexpected command")
	}
	if _, visible := h.findHit(e.startID); !visible {
		t.Fatal("subnet scan start field not visible after expanding card")
	}

	h.click(e.enabledID)
	h.click(e.startID)
	if err := h.driver.Type("172.16.10.1"); err != nil {
		t.Fatal(err)
	}
	h.click(e.endID)
	if err := h.driver.Type("172.16.10.254"); err != nil {
		t.Fatal(err)
	}
	h.click(e.addID)

	h.click(e.startID)
	if err := h.driver.Type("192.168.5.0/24"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if len(e.ranges) != 2 {
		t.Fatalf("ranges = %+v, want 2", e.ranges)
	}

	removeSecond := e.removeScope.ID(h.panels.tree.Name("1:" + e.ranges[1].Label()))
	h.click(removeSecond)
	if len(e.ranges) != 1 || e.ranges[0].Label() != "172.16.10.1 - 172.16.10.254" {
		t.Fatalf("ranges after remove = %+v", e.ranges)
	}

	h.click(e.saveID)
	cmd := h.requireLastCommand()
	if cmd.Kind != domain.SetSetting || cmd.Setting != "subnet_scan" {
		t.Fatalf("save cmd = %+v", cmd)
	}
	if !cmd.SubnetScan.Enabled || len(cmd.SubnetScan.Ranges) != 1 || cmd.SubnetScan.Ranges[0].Label() != "172.16.10.1 - 172.16.10.254" {
		t.Fatalf("saved subnet scan = %+v", cmd.SubnetScan)
	}
	if cmd.SubnetScan.BatchSize != domain.DefaultSubnetScanBatchSize || cmd.SubnetScan.IntervalSeconds != domain.DefaultSubnetScanIntervalSeconds {
		t.Fatalf("saved rate limit = %d / %d", cmd.SubnetScan.BatchSize, cmd.SubnetScan.IntervalSeconds)
	}

	state := panelTestDefaultState(t)
	state.Settings.SubnetScan = cmd.SubnetScan
	h.publish(state)
	h.clearCommands()
	h.click(e.scanNowID)
	trigger := h.requireLastCommand()
	if trigger.Kind != domain.TriggerSubnetScan {
		t.Fatalf("scan now cmd = %+v, want TriggerSubnetScan", trigger)
	}
}

func TestNetworkSettingsSubnetScanImportAndExport(t *testing.T) {
	dir := t.TempDir()
	importPath := filepath.Join(dir, "in.txt")
	if err := os.WriteFile(importPath, []byte("# office\n10.20.1.1 - 10.20.1.20\n192.168.88.0/24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	exportPath := filepath.Join(dir, "out.txt")

	h := panelTestNewHarnessBounds(t, panelModuleSettings, panelTestDefaultState(t), ui.Rect{X: 68, Width: 1372, Height: 2400})
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	e := &h.panels.settingsExtra.subnetScan
	h.click(e.toggleID)

	if err := h.driver.QueueOpenFiles([]string{importPath}, nil); err != nil {
		t.Fatal(err)
	}
	h.click(e.importID)
	if len(e.ranges) != 2 {
		t.Fatalf("imported ranges = %+v, want 2", e.ranges)
	}

	if err := h.driver.QueueSaveFile(exportPath, nil); err != nil {
		t.Fatal(err)
	}
	h.click(e.exportID)
	data, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read exported file: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "10.20.1.1 - 10.20.1.20") || !strings.Contains(text, "192.168.88.1 - 192.168.88.254") {
		t.Fatalf("exported content = %q", text)
	}
}

func TestNetworkSettingsSubnetScanSearchAndLayout(t *testing.T) {
	prevLang := i18n.Language()
	defer i18n.SetLanguage(prevLang)

	state := panelTestDefaultState(t)
	state.Settings.SubnetScan = domain.SubnetScanConfig{
		Enabled: true,
		Ranges: []domain.SubnetScanRange{
			{Start: "172.16.10.1", End: "172.16.10.254"},
			{Start: "172.16.11.1", End: "172.16.11.254"},
		},
		BatchSize:       64,
		IntervalSeconds: 2,
		PeriodicRefresh: true,
	}

	// Search keyword should jump to Network tab and auto-expand the card.
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{X: 68, Width: 1372, Height: 2400})
	h.click(h.panels.ids.settingsSearch)
	if err := h.driver.Type("网段"); err != nil {
		t.Fatal(err)
	}
	h.clickLabelRole(i18n.T("跨网段 IP 扫描"), gfx.RoleButton)
	if h.panels.settingsTab != panelSettingsNetwork {
		t.Fatalf("settingsTab = %v, want network", h.panels.settingsTab)
	}
	if !h.panels.settingsExtra.subnetScan.open {
		t.Fatal("searching subnet scan did not auto-expand the card")
	}
	h.requireLayout()

	// Verify narrow layout and English locale layout with expanded card.
	for _, tc := range []struct {
		name  string
		lang  string
		width float32
	}{
		{name: "zh-narrow", lang: "zh-CN", width: 932},
		{name: "en-wide", lang: "en", width: 1372},
		{name: "en-narrow", lang: "en", width: 932},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i18n.SetLanguage(tc.lang)
			nh := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{X: 68, Width: tc.width, Height: 2400})
			nh.click(nh.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
			nh.click(nh.panels.settingsExtra.subnetScan.toggleID)
			nh.requireLayout()
		})
	}
}
