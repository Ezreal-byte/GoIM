package desktop

import (
	"testing"
	"time"

	"goim/internal/domain"
	"goim/internal/selfupdate"
)

func TestUpdateMirrorRailEntryTogglesWithSettingAndRendersPage(t *testing.T) {
	state := shellMinimalState(t)
	state.Settings.UpdateMirror.Enabled = false
	state.Settings.LastSection = sectionUpdateMirror
	h := newShellTestHarness(t, state)
	if h.hasHit(h.ui.ids.navUpdateMirror) || h.ui.section == sectionUpdateMirror {
		t.Fatalf("disabled update mirror should hide rail entry and leave section, section=%q", h.ui.section)
	}

	// Enable mirror and populate cached versions.
	state.Settings.UpdateMirror.Enabled = true
	state.UpdateMirror = domain.UpdateMirrorState{
		Running:         true,
		Endpoint:        "http://192.168.10.12:54321",
		StorageDir:      `C:\GoIM\update-mirror`,
		LatestVersion:   "0.3.5",
		ActiveDownloads: 2,
		MaxConcurrent:   6,
		TotalDownloads:  48,
		BytesServed:     256 << 20,
		Versions: []domain.UpdateMirrorVersion{
			{
				Version:      "0.3.5",
				Date:         time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),
				NotesSummary: "新增局域网内网更新源功能",
				CachedCount:  2,
				TotalCount:   3,
				CachedBytes:  96 << 20,
				Downloads:    48,
				Assets: []domain.UpdateMirrorAsset{
					{Name: "GoIM_0.3.5_windows_amd64-Setup.exe", OS: "windows", Arch: "amd64", Format: "nsis", Cached: true},
					{Name: "GoIM_0.3.5_windows_amd64.zip", OS: "windows", Arch: "amd64", Format: "zip", Cached: true},
					{Name: "GoIM_0.3.5_darwin_arm64.zip", OS: "darwin", Arch: "arm64", Format: "zip", Cached: false},
				},
			},
		},
	}
	state.Revision++
	h.publish(state)
	if !h.hasHit(h.ui.ids.navUpdateMirror) {
		t.Fatal("enabled update mirror should display left-rail entry")
	}
	h.clickID(h.ui.ids.navUpdateMirror)
	h.settle()
	if h.ui.section != sectionUpdateMirror {
		t.Fatalf("section = %q, want %q", h.ui.section, sectionUpdateMirror)
	}
	for _, want := range []string{"局域网更新源", "服务运行中", "v0.3.5", "2 / 6", "✓ Win x64 安装版", "+ macOS Apple"} {
		if !h.hasText(want) {
			t.Fatalf("update mirror page missing %q", want)
		}
	}

	// Dark theme renders cleanly without layout errors.
	state.Revision++
	state.Settings.Theme = "dark"
	h.publish(state)
	requireShellLayout(t, h.snapshot())

	// Disabling hides rail entry and exits update mirror section.
	state.Revision++
	state.Settings.UpdateMirror.Enabled = false
	h.publish(state)
	if h.hasHit(h.ui.ids.navUpdateMirror) || h.ui.section == sectionUpdateMirror {
		t.Fatalf("disabling mirror did not hide entry/leave section: section=%q", h.ui.section)
	}
}

func TestUpdateDialogDisplaysLANSourceQueueAndUncachedStates(t *testing.T) {
	h := newShellTestHarness(t, shellMinimalState(t))
	h.ui.updater = &updateController{view: updateView{
		phase:            updateDownloading,
		queueWaitSeconds: 9,
		progress:         0.35,
		offer: selfupdate.Offer{
			Version:     "0.3.5",
			Automatic:   true,
			SourceLabel: "运维-张工",
		},
	}}
	h.ui.updateOpen = true
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !h.hasText("来源：局域网更新源 · 运维-张工（已通过官方签名验证）") {
		t.Fatal("update dialog missing LAN source attribution")
	}
	if !h.hasText("内网更新源并发已满，排队等待 9 秒后自动继续…") {
		t.Fatal("update dialog missing 503 queue wait status")
	}

	h.ui.updater = &updateController{view: updateView{
		phase: updateOffered,
		offer: selfupdate.Offer{
			Version:          "0.3.5",
			PlatformUncached: true,
			SourceLabel:      "运维-张工",
			ManualPageURL:    "http://192.168.10.12:55556/u/releases/v0.3.5/",
		},
	}}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !h.hasText("局域网更新源暂未缓存当前平台的安装包") || !h.hasText("重新检查") || !h.hasText("打开内网下载页") {
		t.Fatal("update dialog missing uncached platform message, retry action, or LAN download page link")
	}

	// Non-automatic LAN offer must fall back to LAN browser download (never external GitHub).
	h.ui.updater = &updateController{view: updateView{
		phase:       updateOffered,
		sourceLAN:   true,
		sourceLabel: "运维-张工",
		offer: selfupdate.Offer{
			Version:       "0.3.5",
			Automatic:     false,
			SourceLabel:   "运维-张工",
			DownloadURL:   "http://192.168.10.12:55556/u/releases/v0.3.5/assets/GoIM_0.3.5_windows_amd64.zip",
			ManualPageURL: "http://192.168.10.12:55556/u/releases/v0.3.5/",
		},
	}}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"软件更新", "局域网更新源 · 运维-张工", "从内网下载安装包", "打开内网下载页"} {
		if !h.hasText(want) {
			t.Fatalf("manual LAN update dialog missing %q", want)
		}
	}
	if h.hasText("官方下载") {
		t.Fatal("LAN update dialog must not display external GitHub download button")
	}
	requireShellLayout(t, h.snapshot())
}

func TestUpdateMirrorPullShowsSpeedAndZeroByteFallback(t *testing.T) {
	state := shellMinimalState(t)
	state.Settings.UpdateMirror.Enabled = true
	state.UpdateMirror = domain.UpdateMirrorState{
		Running:       true,
		Endpoint:      "http://192.168.10.12:54321",
		MaxConcurrent: 6,
		Pull: domain.UpdateMirrorPullTask{
			Active:      true,
			Version:     "0.3.4",
			CurrentFile: "GoIM_0.3.4_windows_amd64-Setup.exe",
			BytesDone:   12 << 20,
			BytesTotal:  24 << 20,
			Speed:       4 * 1024 * 1024,
			Progress:    0.5,
		},
		Versions: []domain.UpdateMirrorVersion{
			{
				Version:     "0.3.4",
				CachedCount: 0,
				TotalCount:  10,
				CachedBytes: 0,
			},
		},
	}
	h := newShellTestHarness(t, state)
	h.clickID(h.ui.ids.navUpdateMirror)
	h.settle()

	for _, want := range []string{"0 B", "12.0 MB / 24.0 MB · 4.0 MB/s · 50%", "已缓存 0/10 个平台 · 0 B · 分发 0 次"} {
		if !h.hasText(want) {
			t.Fatalf("update mirror page missing %q", want)
		}
	}
	requireShellLayout(t, h.snapshot())
}

func TestSettingsAboutUpdateSourceSecondRowLayout(t *testing.T) {
	state := shellMinimalState(t)
	state.Settings.UpdateSource = domain.UpdateSourceConfig{
		Mode:     domain.UpdateSourceLANPeer,
		PeerID:   "admin-1",
		PeerName: "管理员-更新源",
	}
	state.Peers = []domain.Peer{
		{
			ID:        "admin-1",
			Name:      "管理员-更新源",
			Transport: domain.TransportGoIM,
			Online:    true,
			UpdateMirror: &domain.PeerUpdateMirror{
				Enabled:       true,
				Endpoint:      "http://192.168.10.12:55556",
				LatestVersion: "0.3.4",
			},
		},
	}
	h := newShellTestHarness(t, state)
	h.ui.section = sectionSettings
	h.ui.panels.settingsTab = panelSettingsAbout
	h.settle()
	for _, want := range []string{"更新源", "局域网管理员", "指定管理员节点", "管理员-更新源 (v0.3.4)"} {
		if !h.hasText(want) {
			t.Fatalf("settings about LAN peer mode missing %q", want)
		}
	}
	requireShellLayout(t, h.snapshot())

	// Switch to manual LAN URL mode and verify second row layout in dark mode.
	state.Revision++
	state.Settings.Theme = "dark"
	state.Settings.UpdateSource = domain.UpdateSourceConfig{
		Mode:      domain.UpdateSourceLANManual,
		ManualURL: "http://192.168.10.12:55556",
	}
	h.publish(state)
	for _, want := range []string{"更新源", "手动内网地址", "内网更新源地址", "测试", "保存"} {
		if !h.hasText(want) {
			t.Fatalf("settings about manual LAN mode missing %q", want)
		}
	}
	requireShellLayout(t, h.snapshot())

	// Also verify minimum window size has zero clipping on the 3-way Choice control.
	if err := h.driver.Resize(1000, 700); err != nil {
		t.Fatal(err)
	}
	h.settle()
	requireShellLayout(t, h.snapshot())
}
