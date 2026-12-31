package desktop

import (
	"github.com/vivaui/viva/gfx"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/skip2/go-qrcode"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	vivaheadless "github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
	"goim/internal/shareclient"
)

func BenchmarkSharePagePaint(b *testing.B) {
	for _, mode := range []struct {
		name    string
		enabled bool
	}{{"without_statistics", false}, {"with_statistics", true}} {
		b.Run(mode.name, func(b *testing.B) {
			state := transferDesignState(b.TempDir())
			state.Settings.ShareDownloadStats = mode.enabled
			state.Files = append(state.Files, domain.File{ID: "missing-share", Name: "reports", SenderID: state.Self.ID, Shared: true, ShareFolder: true, ShareUnavailable: true})
			shell := New(newShellTestBackend(state))
			defer shell.Close()
			shell.section = sectionShares
			shell.panels.shareFilter = panelSharesMine
			cfg := shell.Config()
			cfg.Width, cfg.Height = 1536, 1024
			driver, err := app.NewDriver(cfg, nil)
			if err != nil {
				b.Fatal(err)
			}
			defer driver.Close()
			b.ReportAllocs()
			for b.Loop() {
				shell.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestShareDownloadStatsAreOptInAndShowFolderFiles(t *testing.T) {
	state := panelTestDefaultState(t)
	contents := []domain.ShareFolderEntry{
		{ID: 1, Path: "子目录", Folder: true},
		{ID: 2, Parent: 1, Path: "子目录/清单.txt", Size: 1024, Downloads: 12},
		{ID: 3, Path: "封面.png", Size: 200},
		{ID: 4, Parent: 1, Path: "子目录/空目录", Folder: true},
		{ID: 5, Parent: 1, Path: "子目录/日志.txt", Size: 4096, Downloads: 2},
	}
	state.Files = []domain.File{
		{ID: "folder", Name: "交付资料", SenderID: state.Self.ID, Shared: true, ShareFolder: true,
			ShareDownloadCount: 12, ShareContents: domain.NewShareFolderContents(contents)},
		{ID: "file", Name: "交付稿.pdf", SenderID: state.Self.ID, Shared: true, ShareDownloadCount: 7},
	}
	h := panelTestNewHarness(t, panelModuleSettings, state)
	p := h.panels
	h.click(p.ids.settingsCategories.At(int(panelSettingsTransfers)))
	const settingLabel = "统计共享文件下载次数"
	count := 0
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == settingLabel {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("statistics setting label drawn %d times, want 1", count)
	}
	h.clickLabelRole(settingLabel, gfx.RoleSwitch)
	if cmd := h.requireLastCommand(); cmd.Kind != domain.SetSetting || cmd.Setting != "share_download_stats" || !cmd.Bool {
		t.Fatalf("unexpected statistics setting command: %+v", cmd)
	}
	h.showModule(panelModuleShares)
	h.clickLabelRole(p.shareLabels[panelSharesMine], gfx.RoleTab)
	if h.hasText("下载次数") {
		t.Fatal("download column was shown without opt-in")
	}
	folderRow, ok := h.findHitLabelRole("交付资料", gfx.RoleButton)
	if !ok {
		t.Fatal("owned folder row is missing")
	}
	h.click(folderRow.ID)
	if p.ownedShare != nil {
		t.Fatal("a single click should select the share")
	}
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.DoubleClick(folderRow.Bounds.X+80, folderRow.Bounds.Y+folderRow.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if p.ownedShare == nil || !h.hasText("封面.png") || h.hasText("下载次数") {
		t.Fatal("double-click did not open the folder with statistics disabled")
	}
	h.clickLabelRole("刷新", gfx.RoleButton)
	if cmd := h.requireLastCommand(); cmd.Kind != domain.RefreshShares {
		t.Fatalf("unexpected refresh command: %+v", cmd)
	}
	h.clickLabelRole("返回", gfx.RoleButton)
	state.Settings.ShareDownloadStats = true
	state.Revision++
	h.publish(state)
	if !h.hasText("下载次数") || !h.hasText("12") || !h.hasText("7") {
		t.Fatal("My shares did not show download counts")
	}
	h.clickLabelRole("下载次数", gfx.RoleButton)
	if p.sharesMine[0].file.ID != "file" {
		t.Fatal("download column did not sort by its numeric value")
	}
	h.clickLabelRole("打开共享", gfx.RoleButton)
	if !h.hasText("子目录") || !h.hasText("封面.png") || !h.hasText("0") || h.hasText("清单.txt") {
		t.Fatal("the folder view should show only its direct children")
	}
	h.requireLayout()

	nested, ok := h.findHitLabelRole("子目录", gfx.RoleOption)
	if !ok {
		t.Fatal("nested folder row is missing")
	}
	if err := h.driver.DoubleClick(nested.Bounds.X+80, nested.Bounds.Y+nested.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if !h.hasText("交付资料 / 子目录") || !h.hasText("清单.txt") || !h.hasText("12") || !h.hasText("1.00 KB") {
		t.Fatal("the nested directory did not show file names, sizes and counts")
	}
	h.clickLabelRole("下载次数", gfx.RoleButton)
	if rows := p.ownedShare.rows; len(rows) != 3 || rows[1].name != "日志.txt" || rows[2].name != "清单.txt" {
		t.Fatal("download counts did not sort by number")
	}
	contents[1].Downloads = 13
	state.Files[0].ShareContents = domain.NewShareFolderContents(contents)
	state.Revision++
	h.publish(state)
	if !h.hasText("13") {
		t.Fatal("folder statistics did not update")
	}
	state.Settings.ShareDownloadStats = false
	state.Revision++
	h.publish(state)
	if h.hasText("下载次数") || h.hasText("13") || !h.hasText("清单.txt") {
		t.Fatal("disabling statistics must hide counts while keeping the directory open")
	}

	empty, ok := h.findHitLabelRole("空目录", gfx.RoleOption)
	if !ok {
		t.Fatal("empty folder row is missing")
	}
	if err := h.driver.DoubleClick(empty.Bounds.X+80, empty.Bounds.Y+empty.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if !h.hasText("这个文件夹是空的") {
		t.Fatal("empty folder did not open")
	}
	h.clickLabelRole("返回", gfx.RoleButton)
	h.clickLabelRole("返回", gfx.RoleButton)
	h.clickLabelRole("返回", gfx.RoleButton)
	h.clickLabelRole(p.shareLabels[panelSharesRemote], gfx.RoleTab)
	if h.hasText("下载次数") {
		t.Fatal("another member's totals were shown")
	}
}

func TestOwnedShareAccessIconOpensBrowser(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		link                   string
		protected, unavailable bool
		wantOpen               bool
	}{
		{name: "public folder", link: "http://192.0.2.1/s/public", wantOpen: true},
		{name: "password protected", link: "http://192.0.2.1/s/locked", protected: true, wantOpen: true},
		{name: "unavailable", link: "http://192.0.2.1/s/outdated", unavailable: true},
		{name: "members only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := panelTestDefaultState(t)
			state.Files = []domain.File{{
				ID: "own", Name: "交付资料", SenderID: state.Self.ID, Shared: true, ShareFolder: true,
				ShareURL: tc.link, ShareProtected: tc.protected, ShareUnavailable: tc.unavailable,
			}}
			h := panelTestNewHarness(t, panelModuleShares, state)
			h.clickLabelRole(h.panels.shareLabels[panelSharesMine], gfx.RoleTab)
			if _, got := h.findHitLabelRole("在浏览器中打开", gfx.RoleLink); got != tc.wantOpen {
				t.Fatalf("browser shortcut available = %v, want %v", got, tc.wantOpen)
			}
			if !tc.wantOpen {
				return
			}
			h.clickLabelRole("在浏览器中打开", gfx.RoleLink)
			if opened, ok := h.driver.LastOpenedURL(); !ok || opened != tc.link {
				t.Fatalf("opened URL = %q, want %q", opened, tc.link)
			}
			if h.panels.memberProject != nil || len(h.commands) != 0 {
				t.Fatal("opening the browser performed a member share action")
			}
			h.requireLayout()
			h.click(h.panels.sharesMine[0].copyID)
			if copied := h.driver.Clipboard(); copied != tc.link {
				t.Fatalf("copied URL = %q, want %q", copied, tc.link)
			}
		})
	}
}

func TestShareListUsesNativePickersAndKeepsPasswordOptional(t *testing.T) {
	state := panelTestDefaultState(t)
	h := panelTestNewHarness(t, panelModuleShares, state)
	p := h.panels
	if h.hasText("本机文件") || h.hasText("输入文件夹路径") {
		t.Fatal("the old local browser is still in the files page")
	}
	a, b := filepath.Join(t.TempDir(), "资料.pdf"), filepath.Join(t.TempDir(), "清单.xlsx")
	if err := h.driver.QueueOpenFiles([]string{a, b}, nil); err != nil {
		t.Fatal(err)
	}
	h.click(p.ids.sharesAdd)
	h.click(p.ids.sharePickFiles)
	if options, ok := h.driver.LastOpenFilesRequest(); !ok || !options.AllowMultiple {
		t.Fatalf("files picker did not allow selection of more than one file: %+v", options)
	}
	if !p.shareDialog.open || p.shareDialog.folder || len(p.shareDialog.paths) != 2 || len(h.commands) != 0 {
		t.Fatalf("unexpected staged files: %+v", p.shareDialog)
	}
	h.click(p.ids.shareDialogPassword)
	if err := h.driver.Type("sample-password"); err != nil {
		t.Fatal(err)
	}
	h.click(p.ids.shareDialogSubmit)
	if p.shareFilter != panelSharesMine {
		t.Fatal("created projects should open My shares")
	}
	if command := h.requireLastCommand(); command.Kind != domain.ShareFiles || len(command.Paths) != 2 ||
		command.Paths[0] != a || command.Paths[1] != b || command.Text != "sample-password" {
		t.Fatalf("share command = %#v", command)
	}
	if err := h.driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}

	folder := t.TempDir()
	if err := h.driver.QueueOpenDirectory(folder, nil); err != nil {
		t.Fatal(err)
	}
	h.click(p.ids.sharesAdd)
	h.click(p.ids.sharePickFolder)
	if _, ok := h.driver.LastOpenDirectoryRequest(); !ok || !p.shareDialog.open || !p.shareDialog.folder {
		t.Fatal("directory picker did not stage a folder")
	}
	h.click(p.ids.shareDialogSubmit)
	if command := h.requireLastCommand(); command.Kind != domain.ShareFiles || len(command.Paths) != 1 ||
		command.Paths[0] != folder || command.Text != "" {
		t.Fatalf("folder share command = %#v", command)
	}
	if err := h.driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	h.clearCommands()
	if err := h.driver.QueueOpenDirectory("", app.ErrCanceled); err != nil {
		t.Fatal(err)
	}
	h.click(p.ids.sharesAdd)
	h.click(p.ids.sharePickFolder)
	if p.shareDialog.open || p.sharePickerOpen || len(h.commands) != 0 || p.shareToast.message.Title != "" {
		t.Fatal("canceling the picker had side effects")
	}
	h.requireLayout()
}

func TestShareProjectMenuAndTransientFeedback(t *testing.T) {
	state := panelTestDefaultState(t)
	state.Files = []domain.File{{
		ID: "own", Name: "交付资料", ShareFolder: true, ShareEntryCount: 2, Size: 3200, SenderID: "self",
		Shared: true, ShareURL: "http://192.0.2.1/s/demo", CreatedAt: time.Now(),
	}}
	qr, err := qrcode.Encode(state.Files[0].ShareURL, qrcode.Medium, 224)
	if err != nil {
		t.Fatal(err)
	}
	state.Files[0].ShareQR = qr
	h := panelTestNewHarness(t, panelModuleShares, state)
	p := h.panels
	h.clickLabelRole(p.shareLabels[panelSharesMine], gfx.RoleTab)
	entry := p.sharesMine[0]
	first, _ := h.findHit(entry.rowID)
	h.click(entry.copyID)
	if h.driver.Clipboard() != entry.file.ShareURL || !h.hasText("分享链接已复制") {
		t.Fatal("copy did not use the clipboard and a toast")
	}
	h.click(p.ids.shareToastDismiss)
	if h.hasText("分享链接已复制") {
		t.Fatal("closing the toast left it visible")
	}
	state.ShareFeedback = domain.ShareFeedback{Sequence: 1, Title: "网页已接收文件", Detail: "交付稿.pdf"}
	h.publish(state)
	if !h.hasText("网页已接收文件") || !h.hasText("交付稿.pdf") {
		t.Fatal("the received file feedback is missing")
	}
	if now, _ := h.findHit(entry.rowID); first.Bounds != now.Bounds {
		t.Fatal("a toast shifted the share list")
	}
	if err := h.driver.Advance(components.ToastQueueTimeout + time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if h.hasText("网页已接收文件") {
		t.Fatalf("the toast did not expire at %v: %+v", h.driver.Now(), p.shareToast)
	}
	state.Revision++
	h.publish(state)
	if h.hasText("网页已接收文件") {
		t.Fatal("an unrelated wake replayed the same toast")
	}
	h.click(entry.moreID)
	if p.shareMenu.project != "own" || !h.hasText("取消分享") || !h.hasText("复制项目链接") {
		t.Fatal("project management menu is missing actions")
	}
	h.click(p.ids.shareMenuQR)
	deadline := time.Now().Add(2 * time.Second)
	for p.shareQR.loading && time.Now().Before(deadline) {
		select {
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Millisecond):
		}
	}
	if !p.shareQR.open || p.shareQR.loading || len(p.shareQR.bitmap.Pix) == 0 {
		t.Fatal("project QR did not decode")
	}
	h.click(p.ids.shareQRDismissButton)
	if err := h.driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	h.click(entry.moreID)
	h.click(p.ids.shareMenuPassword)
	h.click(p.ids.sharePasswordField)
	if err := h.driver.Type("new-password"); err != nil {
		t.Fatal(err)
	}
	h.click(p.ids.sharePasswordSubmit)
	if c := h.requireLastCommand(); c.Kind != domain.SetSharePassword || c.FileID != "own" || c.Text != "new-password" {
		t.Fatalf("password command = %#v", c)
	}
}

func TestMemberShareVisitRequiresOnlinePeerAndExplicitClick(t *testing.T) {
	for _, protected := range []bool{false, true} {
		state := panelTestDefaultState(t)
		const address = "http://127.0.0.1:1/m/11111111111111111111111111111111"
		state.Peers = []domain.Peer{{ID: "sender", Name: "Alice", Online: true}}
		state.Files = []domain.File{{ID: "project", SenderID: "sender", Name: "Folder", Shared: true, ShareFolder: !protected, ShareProtected: protected, MemberURL: address}}
		h := panelTestNewHarness(t, panelModuleShares, state)
		entry := h.panels.sharesRemote[0]
		if _, ok := h.driver.LastOpenedURL(); ok {
			t.Fatal("opening member tab launched a browser")
		}
		if protected && (entry.title != state.Files[0].Name || entry.meta != "Alice") {
			t.Fatalf("unexpected protected share listing: %q / %q", entry.title, entry.meta)
		}
		if hit, ok := h.findHit(entry.copyID); !ok || hit.Label != "打开共享" || hit.Disabled {
			t.Fatalf("online member action: %+v", hit)
		}
		h.click(entry.moreID)
		if hit, ok := h.findHit(h.panels.ids.shareMenuGet); !ok || hit.Disabled {
			t.Fatal("missing project download action")
		}
		if _, ok := h.findHit(h.panels.ids.shareMenuCopy); ok {
			t.Fatal("web project offers copying another member's URL")
		}
		h.click(h.panels.ids.shareMenuVisit)
		if _, opened := h.driver.LastOpenedURL(); opened || h.panels.memberProject == nil || h.panels.memberProject.address != address {
			t.Fatal("member project did not open in the client")
		}
		state.Revision++
		state.Peers[0].Online = false
		state.Files[0].MemberURL = ""
		h.publish(state)
		if hit, ok := h.findHit(entry.copyID); !ok || hit.Label != "打开共享" || !hit.Disabled {
			t.Fatalf("offline member action: %+v", hit)
		}
		h.click(entry.moreID)
		if hit, ok := h.findHit(h.panels.ids.shareMenuVisit); !ok || !hit.Disabled {
			t.Fatalf("offline menu: %+v", hit)
		}
	}
}

func TestMemberSharePasswordFocusAndLayout(t *testing.T) {
	s := panelTestDefaultState(t)
	file := domain.File{ID: "project", SenderID: "owner", Name: "迅雷下载", Shared: true, ShareFolder: true, ShareProtected: true, MemberURL: "http://127.0.0.1:1234/m/project"}
	s.Peers = []domain.Peer{{ID: file.SenderID, Online: true}}
	s.Files = []domain.File{file}
	h := panelTestNewHarness(t, panelModuleShares, s)
	p := h.panels
	v := &memberProjectView{id: file.ID, address: file.MemberURL, results: make(chan memberProjectResult, 1)}
	v.password.Secure = true
	p.memberProject = v
	v.results <- memberProjectResult{page: shareclient.Page{Path: "/s/project", Locked: true}}
	h.publish(s)
	field, ok := h.findHit(p.ids.sharePasswordField)
	if !ok || !field.Secure || h.driver.Snapshot().Focused != field.ID || !h.hasText(file.Name) {
		t.Fatal("protected project should show its name and focus the secure password field")
	}
	center := field.Bounds.X + field.Bounds.Width/2
	if delta := center - (h.bounds.X + h.bounds.Width/2); delta < -2 || delta > 2 || field.Bounds.Width <= 320 || field.Bounds.Height < 44 {
		t.Fatalf("unexpected password input bounds: %+v in %+v", field.Bounds, h.bounds)
	}
	var heading gfx.Text
	for _, text := range h.driver.Snapshot().Texts {
		if text.Value == "请输入分享密码" {
			heading = text
			break
		}
	}
	if delta := heading.Bounds.X + heading.Bounds.Width/2 - center; delta < -2 || delta > 2 || heading.Style.Size <= 18 {
		t.Fatalf("expected a prominent heading centered over the password field, got %+v", heading)
	}
	if err := h.driver.Type("sample"); err != nil || v.password.Text() != "sample" {
		t.Fatal("typing without clicking did not reach the password field", err)
	}
	if _, visible := h.findHitLabelRole("全选", gfx.RoleButton); visible {
		t.Fatal("download controls appeared before unlocking")
	}
}

func TestShareDeviceMenuCopiesDistinctLinkAndOpensNativeInbox(t *testing.T) {
	state := panelTestDefaultState(t)
	state.DeviceShare = domain.DeviceShare{URL: "http://192.0.2.1/d/device", ReceiveDir: t.TempDir()}
	h := panelTestNewHarness(t, panelModuleShares, state)
	p := h.panels
	h.click(p.ids.deviceShareMenu)
	h.click(p.ids.deviceShareCopy)
	if h.driver.Clipboard() != state.DeviceShare.URL {
		t.Fatal("device menu copied the wrong URL")
	}
	h.click(p.ids.deviceShareMenu)
	h.click(p.ids.deviceShareInbox)
	h.waitMedia()
	if path, ok := h.driver.LastRevealedPath(); !ok || path != state.DeviceShare.ReceiveDir {
		t.Fatalf("inbox was not shown in the system file manager: %q", path)
	}
	h.click(p.ids.deviceShareMenu)
	h.click(p.ids.deviceShareStop)
	if command := h.requireLastCommand(); command.Kind != domain.SetDeviceShare || command.Bool {
		t.Fatalf("unexpected disable command: %#v", command)
	}
}

func TestDeviceShareMenuCopyInBothLanguages(t *testing.T) {
	previous := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(previous) })

	wide := ui.Rect{X: 68, Y: 0, Width: 1372, Height: 960}
	compact := ui.Rect{X: 68, Y: 0, Width: 652, Height: 520}
	cases := []struct {
		name, language, mainLabel, startLabel string
		bounds                                ui.Rect
		enabled, automatic                    []string
	}{
		{
			name: "wide-chinese", language: i18n.Chinese, bounds: wide,
			mainLabel: "局域网 Web 共享", startLabel: "开启共享",
			enabled:   []string{"复制分享链接", "分享二维码", "接收文件夹", "免确认接收（10 分钟）", "关闭共享"},
			automatic: []string{"复制分享链接", "分享二维码", "接收文件夹", "恢复接收确认", "关闭共享"},
		},
		{
			name: "compact-chinese", language: i18n.Chinese, bounds: compact,
			mainLabel: "局域网Web共享", startLabel: "开启共享",
			enabled:   []string{"复制分享链接", "分享二维码", "接收文件夹", "免确认接收（10 分钟）", "关闭共享"},
			automatic: []string{"复制分享链接", "分享二维码", "接收文件夹", "恢复接收确认", "关闭共享"},
		},
		{
			name: "wide-english", language: i18n.English, bounds: wide,
			mainLabel: "LAN Web sharing", startLabel: "Start sharing",
			enabled:   []string{"Copy share link", "Share QR code", "Receive folder", "Skip approval (10 min)", "Stop sharing"},
			automatic: []string{"Copy share link", "Share QR code", "Receive folder", "Require approval again", "Stop sharing"},
		},
		{
			name: "compact-english", language: i18n.English, bounds: compact,
			mainLabel: "LAN sharing", startLabel: "Start sharing",
			enabled:   []string{"Copy share link", "Share QR code", "Receive folder", "Skip approval (10 min)", "Stop sharing"},
			automatic: []string{"Copy share link", "Share QR code", "Receive folder", "Require approval again", "Stop sharing"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			i18n.SetLanguage(tc.language)
			state := panelTestDefaultState(t)
			state.DeviceShare = domain.DeviceShare{URL: "http://192.0.2.1/d/device", ReceiveDir: t.TempDir()}
			h := panelTestNewHarnessBounds(t, panelModuleShares, state, tc.bounds)
			p := h.panels
			requireLabel := func(id gfx.ID, want string) {
				t.Helper()
				hit, ok := h.findHit(id)
				if !ok || hit.Label != want {
					t.Fatalf("control %v label = %q (found=%v), want %q", id, hit.Label, ok, want)
				}
			}
			requireMenu := func(labels []string) {
				t.Helper()
				for _, label := range labels {
					if !h.hasText(label) {
						t.Fatalf("device share menu is missing %q", label)
					}
				}
			}

			requireLabel(p.ids.deviceShareMenu, tc.mainLabel)
			h.click(p.ids.deviceShareMenu)
			requireMenu(tc.enabled)
			h.click(p.ids.deviceShareMenu)

			state.DeviceShare.AutoAcceptUntil = time.Now().Add(time.Minute)
			state.Revision++
			h.publish(state)
			requireLabel(p.ids.deviceShareMenu, tc.mainLabel)
			h.click(p.ids.deviceShareMenu)
			requireMenu(tc.automatic)
			h.click(p.ids.deviceShareMenu)

			state.DeviceShare = domain.DeviceShare{}
			state.Revision++
			h.publish(state)
			requireLabel(p.ids.deviceShareMenu, tc.mainLabel)
			h.click(p.ids.deviceShareMenu)
			requireMenu([]string{tc.startLabel})
		})
	}
}

func filePageSampleState(t *testing.T) domain.State {
	state := panelTestDefaultState(t)
	state.DeviceShare = domain.DeviceShare{URL: "http://192.0.2.1/d/device"}
	state.Peers = []domain.Peer{{ID: "peer", Name: "林晓"}}
	now := time.Date(2026, 11, 10, 10, 24, 0, 0, time.Local)
	state.Files = []domain.File{
		{ID: "delivery", Name: "北岭计划 · 交付资料", Size: 1717986918, ShareEntryCount: 32, ShareFolder: true, SenderID: "self", Shared: true, ShareURL: "http://192.0.2.1/s/delivery", CreatedAt: now},
		{ID: "checklist", Name: "验收清单.xlsx", Size: 25395, SenderID: "self", Shared: true, ShareURL: "http://192.0.2.1/s/checklist", CreatedAt: now.Add(-47 * time.Minute)},
		{ID: "archive", Name: "设计归档", Size: 3650722201, ShareEntryCount: 128, ShareFolder: true, SenderID: "self", Shared: true, ShareProtected: true, ShareURL: "http://192.0.2.1/s/archive", CreatedAt: now.Add(-18 * time.Hour)},
		{ID: "preview", Name: "界面预览.png", Size: 2202009, SenderID: "self", Shared: true, ShareURL: "http://192.0.2.1/s/preview", CreatedAt: now.Add(-23 * time.Hour)},
		{ID: "peer1", Name: "会议记录.pdf", Size: 173001, SenderID: "peer", Shared: true, CreatedAt: now},
		{ID: "peer2", Name: "品牌素材.zip", Size: 1201234, SenderID: "peer", Shared: true, CreatedAt: now.Add(-time.Hour)},
	}
	state.Files[0].ShareQR, _ = qrcode.Encode(state.Files[0].ShareURL, qrcode.Medium, 224)
	return state
}

func TestShareListFitsMinimumWindowInBothThemes(t *testing.T) {
	state := filePageSampleState(t)
	h := panelTestNewHarnessBounds(t, panelModuleShares, state, ui.Rect{X: 68, Width: 652, Height: 520})
	for _, theme := range []ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		h.theme = theme
		h.wake.Invalidate()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		h.requireLayout()
	}
}

func TestMemberShareToolbar(t *testing.T) {
	h := panelTestNewHarnessBounds(t, panelModuleShares, filePageSampleState(t), ui.Rect{X: 68, Width: 652, Height: 520})
	download, ok := h.findHitLabelRole(downloadSelectedLabel(0), gfx.RoleButton)
	if !ok || !download.Disabled {
		t.Fatal("batch download should be disabled until a file is selected")
	}
	h.clickLabelRole(shareSelectAllLabel(false), gfx.RoleButton)
	tab, ok := h.findHitLabelRole(h.panels.shareLabels[panelSharesMine], gfx.RoleTab)
	if !ok {
		t.Fatal("share tabs are missing")
	}
	rowY := tab.Bounds.Y + tab.Bounds.Height/2
	right := tab.Bounds.X + tab.Bounds.Width
	for _, label := range []string{shareSelectAllLabel(true), downloadSelectedLabel(2), "刷新"} {
		button, ok := h.findHitLabelRole(label, gfx.RoleButton)
		if !ok || button.Disabled || button.Bounds.X < right || rowY < button.Bounds.Y || rowY > button.Bounds.Y+button.Bounds.Height {
			t.Fatalf("expected enabled %q after x=%v on the tab row at y=%v, got %+v", label, right, rowY, button)
		}
		right = button.Bounds.X + button.Bounds.Width
	}
	if _, ok := h.findText("刷新"); !ok {
		t.Fatal("refresh button is missing visible text")
	}
	h.click(h.panels.ids.sharesRefresh)
	if cmd := h.requireLastCommand(); cmd.Kind != domain.RefreshShares {
		t.Fatalf("refresh command = %+v", cmd)
	}
	h.clickLabelRole(downloadSelectedLabel(2), gfx.RoleButton)
	if cmd := h.requireLastCommand(); cmd.Kind != domain.GetShared || len(cmd.ShareDownloads) != 2 {
		t.Fatalf("batch download command = %+v", cmd)
	}
}

func TestShareListDesignScreenshots(t *testing.T) {
	previousLanguage := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(previousLanguage) })
	dir := os.Getenv("GOIM_SHARE_LIST_QA")
	if dir == "" {
		t.Skip("set GOIM_SHARE_LIST_QA to save screenshots")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	state := filePageSampleState(t)
	backend := newShellTestBackend(state)
	shell := New(backend)
	defer shell.Close()
	cfg := shell.Config()
	cfg.Width, cfg.Height = 1440, 960
	session, err := vivaheadless.Open(cfg, nil, vivaheadless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	click := func(id gfx.ID) {
		t.Helper()
		for _, hit := range session.Snapshot().Hits {
			if hit.ID == id {
				if err := session.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("missing control %v", id)
	}
	shot := func(name string) {
		t.Helper()
		if err := session.Move(380, 42); err != nil {
			t.Fatal(err)
		}
		if err := session.Wait(300 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatal(err)
		}
		if err := session.Screenshot(filepath.Join(dir, name+".png")); err != nil {
			t.Fatal(err)
		}
	}
	click(shell.ids.navShares)
	shot("shares-members")
	if err := session.ClickLabel(shareSelectAllLabel(false)); err != nil {
		t.Fatal(err)
	}
	shot("shares-members-selected")
	if err := session.ClickLabel(shell.panels.shareLabels[panelSharesMine]); err != nil {
		t.Fatal(err)
	}
	shot("shares-light")
	click(shell.panels.ids.deviceShareMenu)
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatal(err)
	}
	if err := session.Screenshot(filepath.Join(dir, "shares-device-menu.png")); err != nil {
		t.Fatal(err)
	}
	if err := session.Keys("esc"); err != nil {
		t.Fatal(err)
	}
	entry := shell.panels.sharesMine[0]
	click(entry.copyID)
	click(entry.moreID)
	shot("shares-project-menu")
	if err := session.Keys("esc"); err != nil {
		t.Fatal(err)
	}
	click(shell.panels.ids.sharesAdd)
	shot("shares-add-menu")
	if err := session.Keys("esc"); err != nil {
		t.Fatal(err)
	}
	if err := session.Resize(800, 560); err != nil {
		t.Fatal(err)
	}
	shot("shares-compact")
	if err := session.Resize(1440, 960); err != nil {
		t.Fatal(err)
	}
	state.Settings.Theme = "dark"
	state.Revision++
	backend.setState(state)
	shell.invalidator.Invalidate()
	if err := session.WaitFor(func(_ app.Snapshot) bool { return shell.isDark() }, time.Second); err != nil {
		t.Fatal(err)
	}
	shot("shares-dark")
	if session.HasText("输入文件夹路径") {
		t.Fatal("obsolete local directory field appeared in the full shell")
	}
	state.Settings.Language = i18n.English
	state.Revision++
	backend.setState(state)
	shell.invalidator.Invalidate()
	if err := session.WaitFor(func(snapshot app.Snapshot) bool {
		for _, text := range snapshot.Texts {
			if text.Value == "LAN Web sharing" {
				return true
			}
		}
		return false
	}, time.Second); err != nil {
		t.Fatal(err)
	}
	click(shell.panels.ids.deviceShareMenu)
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatal(err)
	}
	if err := session.Screenshot(filepath.Join(dir, "shares-device-menu-en.png")); err != nil {
		t.Fatal(err)
	}
}
