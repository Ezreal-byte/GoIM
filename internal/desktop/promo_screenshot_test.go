//go:build vivahead

package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vivaheadless "github.com/vivaui/viva/headless"

	"goim/internal/domain"
)

const promoRobotThumbURL = "https://docs.internal/assets/report-thumb.png"

// TestPromoScreenshots uses the real GoIM shell and only synthetic, temporary
// media (plus checked-in studio business avatars in testdata/promo). No GoIM
// database, network or native window is opened.
func TestPromoScreenshots(t *testing.T) {
	outputDir := os.Getenv("GOIM_PROMO_DIR")
	if outputDir == "" {
		t.Skip("run scripts/promo-headless.ps1 to render the promo screenshots")
	}
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		t.Fatal(err)
	}

	fixture := promoState(t)
	backend := newShellTestBackend(fixture)
	shell := New(backend)
	defer shell.Close()

	// Seed the robot link card thumbnail directly into the in-memory cache so
	// headless screenshots never touch the network.
	thumb := buildPromoLinkThumb(t)
	shell.robotImages.mu.Lock()
	shell.robotImages.entries[promoRobotThumbURL] = robotImageEntry{bitmap: thumb, bytes: len(thumb.Pix)}
	shell.robotImages.order = append(shell.robotImages.order, promoRobotThumbURL)
	shell.robotImages.totalBytes += len(thumb.Pix)
	shell.robotImages.mu.Unlock()

	config := shell.Config()
	config.Width, config.Height = 1560, 1040
	session, err := vivaheadless.Open(config, nil, vivaheadless.Options{Scale: 1.5})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	shell.invalidator.Invalidate()

	click := func(id gfx.ID) {
		t.Helper()
		hit, ok := findSessionHit(session.Snapshot().Hits, id)
		if !ok {
			t.Fatalf("control %v is missing from the promo", id)
		}
		if err := session.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
	}
	clickLabel := func(label string) {
		t.Helper()
		hit, ok := findSessionHitLabel(session.Snapshot().Hits, label)
		if !ok {
			t.Fatalf("control %q is missing from the promo", label)
		}
		if err := session.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
	}
	shot := func(name string, checkLayout bool) {
		t.Helper()
		if err := session.Driver().Leave(); err != nil {
			t.Fatal(err)
		}
		if err := session.Wait(450 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if checkLayout {
			if err := session.Expect("layout", "clean"); err != nil {
				t.Fatalf("%s layout: %v", name, err)
			}
		}
		output := filepath.Join(outputDir, name+".png")
		if err := session.Screenshot(output); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", output)
	}
	waitText := func(label string) {
		t.Helper()
		if err := session.WaitFor(func(snapshot app.Snapshot) bool {
			for _, text := range snapshot.Texts {
				if text.Value == label {
					return true
				}
			}
			return false
		}, 2*time.Second); err != nil {
			t.Fatalf("waiting for %q: %v", label, err)
		}
	}
	setSchemeAndLayout := func(scheme, layout string) {
		t.Helper()
		state := backend.Snapshot()
		state.Settings.ColorScheme = scheme
		if scheme == "dark" {
			state.Settings.Theme = "dark"
		} else {
			state.Settings.Theme = "light"
		}
		if layout != "" {
			state.Settings.ChatLayout = layout
		}
		state.Revision++
		backend.setState(state)
		shell.invalidator.Invalidate()
		wantDark := state.Settings.Theme == "dark"
		if err := session.WaitFor(func(_ app.Snapshot) bool {
			return shell.isDark() == wantDark && shell.state.Settings.ColorScheme == scheme &&
				(layout == "" || shell.state.Settings.ChatLayout == layout)
		}, 2*time.Second); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Light chat: showcases Feishu-style left-aligned layout + tinted own
	// bubbles + group announcement + pinned messages + emoji reactions +
	// 2x2 circular mosaic avatars + [有人@我] + typing indicator + chat files.
	setSchemeAndLayout("light", domain.ChatLayoutLeft)
	click(shell.ids.navMessages)
	click(shell.convRowIDs["core-group"])
	click(shell.ids.chatHeaderFile)
	splitter, ok := findSessionHitLabel(session.Snapshot().Hits, "调整聊天记录和输入框高度")
	if !ok {
		t.Fatal("missing history splitter")
	}
	x, y := splitter.Bounds.X+splitter.Bounds.Width/2, splitter.Bounds.Y+splitter.Bounds.Height/2
	if err := session.Press(x, y); err != nil {
		t.Fatal(err)
	}
	if err := session.Move(x, y+52); err != nil {
		t.Fatal(err)
	}
	if err := session.Release(x, y+52); err != nil {
		t.Fatal(err)
	}
	clickLabel("消息输入框")
	if err := session.Type("我再核对一遍局域网分享链接，确认后同步到发布群。"); err != nil {
		t.Fatal(err)
	}
	// Click neutral top header area to drop input focus without clicking the announcement bar.
	if err := session.Click(640, 62); err != nil {
		t.Fatal(err)
	}
	poster := fixture.File("poster")
	if err := session.WaitFor(func(_ app.Snapshot) bool {
		return bitmapReady(shell.fileBitmap(poster.SourcePath)) && bitmapReady(shell.avatarBitmap(fixture.Self.Avatar))
	}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"核心平台研发群", "聊天文件", "Q4_核心平台交付清单.pdf", "Q4_发布指标看板.png", "确认后同步到发布群"} {
		if err := session.Expect("text", label); err != nil {
			t.Fatal(err)
		}
	}
	shot("chat-light", true)

	// 2. Robot management modal (owner view, light theme, clean port 47843 & credentials).
	click(shell.ids.chatHeaderFile) // close files drawer so modal sits cleanly centered
	click(shell.convRowIDs["ops-group"])
	waitText("版本 v0.4.0 生产发布完成")
	shell.openGroupRobotModal("ops-team")
	shell.invalidator.Invalidate()
	waitText("群机器人管理")
	waitText("发布通知助手")
	shot("robot-modal", true)
	shell.closeGroupRobotModal()
	shell.invalidator.Invalidate()

	// 3. Contacts (light): business departments, studio portraits & rich profile details.
	click(shell.ids.navContacts)
	click(shell.peerRowIDs["lin"])
	for _, label := range []string{"联系人资料", "平台架构部", "基础研发部", "林晚", "许知远", "周予安"} {
		waitText(label)
		if err := session.Expect("text", label); err != nil {
			t.Fatal(err)
		}
	}
	shot("contacts-light", true)

	// 4. Transfers (light)
	click(shell.ids.navTransfers)
	for _, label := range []string{"文件传输", "待接收 2", "来源", "网页接收", "Q4_核心平台交付资料", "内网安全基线工具包.zip"} {
		waitText(label)
		if err := session.Expect("text", label); err != nil {
			t.Fatal(err)
		}
	}
	shot("transfers-light", true)

	// 5. Shares (light)
	click(shell.ids.navShares)
	for _, label := range []string{"文件共享", "设备分享主页", "Q4_核心平台交付资料", "技术评审会议纪要.pdf", "密码访问"} {
		waitText(label)
		if err := session.Expect("text", label); err != nil {
			t.Fatal(err)
		}
	}
	shot("shares-light", true)

	// 6. Print sharing
	click(shell.ids.navPrint)
	for _, label := range []string{"打印共享", "共享人", "打印能力", "最近打印", "Q4_发布评审议程.pdf"} {
		waitText(label)
	}
	shot("print-sharing", true)

	// 7. LocalSend
	click(shell.ids.navLocalSend)
	for _, label := range []string{"林晚的 iPhone 16 Pro", "会议室工作平板"} {
		waitText(label)
	}
	clickLabel("林晚的 iPhone 16 Pro")
	shot("localsend", true)

	// 8. Network & Interoperability settings with Cross-Subnet IP Scan expanded.
	click(shell.ids.navSettings)
	click(shell.panels.ids.settingsCategories.At(int(panelSettingsNetwork)))
	shell.panels.settingsExtra.subnetScan.open = true
	shell.panels.settingsScroll[panelSettingsNetwork] = 380
	shell.panels.scrollTabSet = false
	shell.invalidator.Invalidate()
	waitText("跨网段 IP 扫描")
	waitText("172.16.10.1 - 172.16.10.254")
	shot("settings-network", true)

	// 9. LAN Update Mirror admin console (updated to v0.3.8 / v0.3.7).
	{
		st := backend.Snapshot()
		st.Settings.UpdateMirror = domain.UpdateMirrorConfig{Enabled: true, MaxConcurrent: 6, Port: 18080}
		st.UpdateMirror = domain.UpdateMirrorState{
			Running:         true,
			Endpoint:        "http://192.168.50.18:18080/u",
			LatestVersion:   "0.3.8",
			ActiveDownloads: 2,
			MaxConcurrent:   6,
			TotalDownloads:  124,
			BytesServed:     5240 * 1024 * 1024,
			Versions: []domain.UpdateMirrorVersion{
				{
					Version:      "0.3.8",
					Date:         time.Date(2026, 12, 26, 15, 30, 0, 0, time.UTC),
					NotesSummary: "支持 GIF 动图头像、在线时长显示、文件接收目录策略、群备注及 Esc 最小化到托盘。",
					HasNotes:     true,
					CachedCount:  5,
					TotalCount:   6,
					CachedBytes:  218 * 1024 * 1024,
					Downloads:    124,
					Assets: []domain.UpdateMirrorAsset{
						{Name: "GoIM_0.3.8_windows_amd64-Setup.exe", OS: "windows", Arch: "amd64", Format: "nsis", Size: 42 * 1024 * 1024, Cached: true, Downloads: 68},
						{Name: "GoIM_0.3.8_windows_amd64.zip", OS: "windows", Arch: "amd64", Format: "zip", Size: 40 * 1024 * 1024, Cached: true, Downloads: 29},
						{Name: "GoIM_0.3.8_darwin_arm64.zip", OS: "darwin", Arch: "arm64", Format: "zip", Size: 44 * 1024 * 1024, Cached: true, Downloads: 11},
						{Name: "goim_0.3.8_amd64.deb", OS: "linux", Arch: "amd64", Format: "deb", Size: 43 * 1024 * 1024, Cached: true, Downloads: 10},
						{Name: "goim_0.3.8_arm64.deb", OS: "linux", Arch: "arm64", Format: "deb", Size: 45 * 1024 * 1024, Cached: true, Downloads: 6},
						{Name: "GoIM_0.3.8_windows_arm64-Setup.exe", OS: "windows", Arch: "arm64", Format: "nsis", Size: 41 * 1024 * 1024, Cached: false},
					},
				},
				{
					Version:      "0.3.7",
					Date:         time.Date(2026, 12, 25, 19, 20, 0, 0, time.UTC),
					NotesSummary: "新增自定义表情包与 GIF 收藏、GoIM 文件夹直传、快速定位未读与全选建群优化。",
					HasNotes:     true,
					CachedCount:  4,
					TotalCount:   6,
					CachedBytes:  172 * 1024 * 1024,
					Downloads:    98,
					Assets: []domain.UpdateMirrorAsset{
						{Name: "GoIM_0.3.7_windows_amd64-Setup.exe", OS: "windows", Arch: "amd64", Format: "nsis", Size: 42 * 1024 * 1024, Cached: true, Downloads: 61},
						{Name: "GoIM_0.3.7_windows_amd64.zip", OS: "windows", Arch: "amd64", Format: "zip", Size: 40 * 1024 * 1024, Cached: true, Downloads: 21},
						{Name: "goim_0.3.7_amd64.deb", OS: "linux", Arch: "amd64", Format: "deb", Size: 43 * 1024 * 1024, Cached: true, Downloads: 10},
						{Name: "GoIM_0.3.7_darwin_arm64.zip", OS: "darwin", Arch: "arm64", Format: "zip", Size: 44 * 1024 * 1024, Cached: true, Downloads: 6},
					},
				},
			},
		}
		st.Revision++
		backend.setState(st)
		shell.invalidator.Invalidate()
		waitText("更新源")
		click(shell.ids.navUpdateMirror)
		waitText("局域网更新源")
		shot("update-mirror", true)

		st = backend.Snapshot()
		st.Settings.UpdateMirror.Enabled = false
		st.UpdateMirror = domain.UpdateMirrorState{}
		st.Revision++
		backend.setState(st)
		shell.invalidator.Invalidate()
	}

	// 10. Dark theme showcase: shares, transfers, contacts, robot cards, and hero chat.
	click(shell.ids.navShares)
	setSchemeAndLayout("dark", domain.ChatLayoutSplit)
	shot("shares-dark", true)

	click(shell.ids.navTransfers)
	shot("transfers-dark", true)

	click(shell.ids.navContacts)
	shot("contacts-dark", true)

	// Robot rich notification cards (actionCard + link + markdown) in dark theme.
	click(shell.ids.navMessages)
	click(shell.convRowIDs["ops-group"])
	waitText("版本 v0.4.0 生产发布完成")
	waitText("2026 Q4 系统容量压测报告")
	shot("robot-cards", true)

	// Hero chat-dark screenshot (split layout, files drawer open, group collab + business dashboard).
	click(shell.convRowIDs["core-group"])
	click(shell.ids.chatHeaderFile)
	waitText("聊天文件")
	if err := session.WaitFor(func(_ app.Snapshot) bool {
		return bitmapReady(shell.fileBitmap(poster.SourcePath)) && bitmapReady(shell.avatarBitmap(fixture.Self.Avatar))
	}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	shot("chat-dark", true)
}

func promoState(t *testing.T) domain.State {
	t.Helper()
	dir := t.TempDir()
	date := time.Now()
	base := time.Date(date.Year(), date.Month(), date.Day(), 10, 42, 0, 0, date.Location())
	at := func(minutes int) time.Time { return base.Add(time.Duration(minutes) * time.Minute) }

	settings := domain.DefaultSettings(dir)
	settings.Nickname = "周予安"
	settings.ColorScheme = "light"
	settings.Theme = "light"
	settings.ChatLayout = domain.ChatLayoutSplit
	settings.DesktopNotifications = false
	settings.PrintSharingEnabled = true
	settings.LocalSend.Enabled = true
	settings.SubnetScan = domain.SubnetScanConfig{
		Enabled: true,
		Ranges: []domain.SubnetScanRange{
			{Start: "172.16.10.1", End: "172.16.10.254"},
			{Start: "172.16.11.1", End: "172.16.11.254"},
		},
		BatchSize:       64,
		IntervalSeconds: 2,
		PeriodicRefresh: true,
	}

	state := domain.State{
		Settings: settings, Revision: 1, ListenAddress: "192.168.50.18:47842",
		SubnetScanStatus: domain.SubnetScanStatus{
			TotalIPs:   508,
			ScannedIPs: 508,
			LastScanAt: at(-2),
		},
		ContactGroups: []string{"平台架构部", "基础研发部", "运维与安全"},
		Self: domain.Peer{
			ID: "self", Name: "周予安", Online: true, Presence: domain.PresenceOnline,
			Signature: "专注局域网直连架构与内网协同交付",
			Details: domain.ProfileDetails{
				Company: "星河数科 · 研发中心", Department: "平台架构部",
				Phone: "010-82601801", Mobile: "13800138001", Email: "zhou.yuan@corp.internal",
			},
		},
		DeviceShare: domain.DeviceShare{
			URL: "http://192.168.50.18:47842/", ReceiveDir: filepath.Join(dir, "网页接收"),
		},
		LocalSend: domain.LocalSendStatus{Active: true, Alias: "周予安的工作站", Devices: []domain.LocalSendDevice{
			{ID: "ios", Name: "林晚的 iPhone 16 Pro", Model: "iOS", Type: "mobile", Address: "192.168.50.42:53317"},
			{ID: "android", Name: "会议室工作平板", Model: "Android", Type: "tablet", Address: "192.168.50.63:53317"},
			{ID: "mac", Name: "许知远的 MacBook Pro", Model: "macOS", Type: "desktop", Address: "192.168.50.22:53317"},
		}},
		TypingPeers:            []string{"su"},
		RemoteDesktopAvailable: true,
		RobotServer: domain.RobotServerStatus{
			Running:      true,
			Port:         domain.DefaultRobotWebhookPort,
			ListenAddr:   "0.0.0.0:47843",
			LANBaseURL:   "http://192.168.50.18:47843",
			LocalBaseURL: "http://127.0.0.1:47843",
		},
	}
	state.Settings.Signature = state.Self.Signature
	state.Settings.Presence = domain.PresenceOnline

	peerSpecs := []struct {
		id, name, dept, sig, email, mobile string
		presence                           domain.Presence
		online                             bool
	}{
		{"self", "周予安", "平台架构部", "专注局域网直连架构与内网协同交付", "zhou.yuan@corp.internal", "13800138001", domain.PresenceOnline, true},
		{"lin", "林晚", "平台架构部", "正在核对 Q4 核心平台发布指标与交付清单", "lin.wan@corp.internal", "13800138002", domain.PresenceOnline, true},
		{"xu", "许知远", "基础研发部", "负责跨网段传输引擎与内网通协议互通", "xu.zhiyuan@corp.internal", "13800138003", domain.PresenceOnline, true},
		{"su", "苏禾", "平台架构部", "产品交付评审中，有急事请直接语音", "su.he@corp.internal", "13800138004", domain.PresenceBusy, true},
		{"chen", "陈墨", "运维与安全", "CI/CD 自动化发布与 Prometheus 告警值守", "chen.mo@corp.internal", "13800138005", domain.PresenceOnline, true},
		{"xia", "夏岚", "运维与安全", "机房巡检与信创终端兼容性验收", "xia.lan@corp.internal", "13800138006", domain.PresenceOffline, false},
		{"gu", "顾行之", "基础研发部", "客户端渲染性能优化与自动化测试", "gu.xingzhi@corp.internal", "13800138007", domain.PresenceOnline, true},
		{"cheng", "程小满", "平台架构部", "企业客户私有化部署与文档维护", "cheng.xm@corp.internal", "13800138008", domain.PresenceOnline, true},
		{"shen", "沈白", "运维与安全", "内网安全基线与 TLS 证书管理", "shen.bai@corp.internal", "13800138009", domain.PresenceOffline, false},
	}
	for i, spec := range peerSpecs {
		avatar := writePromoAvatar(t, filepath.Join(dir, fmt.Sprintf("avatar-%d.png", i)), i)
		if i == 0 {
			state.Self.Avatar = avatar
			state.Settings.Avatar = avatar
			continue
		}
		state.Peers = append(state.Peers, domain.Peer{
			ID: spec.id, Name: spec.name, Avatar: avatar, Online: spec.online,
			Address:      fmt.Sprintf("192.168.50.%d:47842", 20+i),
			ContactGroup: spec.dept, LastSeen: at(-30 - i),
			Presence: spec.presence, Signature: spec.sig,
			Details: domain.ProfileDetails{
				Company: "星河数科 · 研发中心", Department: spec.dept,
				Mobile: spec.mobile, Email: spec.email,
			},
			VoiceSupported:               true,
			VideoSupported:               true,
			RemoteDesktopSupported:       true,
			RemoteDesktopAssistSupported: true,
			ReactionSupported:            true,
			GroupCollabSupported:         true,
			TypingSupported:              true,
			RobotSupported:               true,
		})
	}

	posterPath := filepath.Join(dir, "q4-release-dashboard.png")
	opsAvatar := filepath.Join(dir, "ops-group-emblem.png")
	gridPath := filepath.Join(dir, "lan-topology.png")
	writePromoPoster(t, posterPath, opsAvatar)
	writePromoGrid(t, gridPath)

	// core-team, release-team, arch-team leave Avatar empty so GoIM showcases
	// its automatic 2x2 inscribed circular mosaic group avatars built from the
	// corporate studio portraits. ops-team uses a sleek geometric ops emblem.
	state.Groups = []domain.Group{
		{ID: "core-team", Name: "核心平台研发群", OwnerID: "self", Members: []string{"self", "lin", "xu", "su", "chen", "xia"}, Epoch: 1},
		{ID: "ops-team", Name: "监控告警与运维群", Avatar: opsAvatar, OwnerID: "self", Members: []string{"self", "lin", "chen", "xu", "gu"}, Epoch: 1},
		{ID: "release-team", Name: "版本发布协同群", OwnerID: "chen", Members: []string{"self", "chen", "lin", "cheng", "su"}, Epoch: 1},
		{ID: "arch-team", Name: "基础架构评审组", OwnerID: "xu", Members: []string{"self", "xu", "gu", "shen"}, Epoch: 1},
	}

	state.GroupCollab = []domain.GroupCollab{
		{
			GroupID:  "core-team",
			Revision: 3,
			Announcement: &domain.GroupAnnouncement{
				Content:   "本周五 16:00 冻结主干代码，请提前完成灰度回归、安全基线复检与交付清单确认。",
				UpdatedBy: "self",
				UpdatedAt: at(-45),
			},
			Pins: []domain.GroupPinnedMessage{
				{
					MessageID: "core-0", SenderID: "lin", SenderName: "林晚", Kind: "image",
					Preview:  "[图片] Q4_发布指标看板.png（核心平台发布总览与灰度检查项）",
					PinnedBy: "self", PinnedAt: at(-20),
				},
				{
					MessageID: "core-2", SenderID: "self", SenderName: "周予安", Kind: "file",
					Preview:  "[文件] Q4_核心平台交付清单.pdf",
					PinnedBy: "self", PinnedAt: at(-4),
				},
			},
		},
	}

	state.GroupRobots = []domain.GroupRobot{
		{
			ID:              "rob_2bac7b98d9f5",
			GroupID:         "ops-team",
			Name:            "发布通知助手",
			Description:     "CI/CD 发布播报与生产监控告警",
			AvatarIcon:      "rocket",
			AvatarColor:     "#2563eb",
			Enabled:         true,
			CanManage:       true,
			EnableSign:      true,
			Keywords:        []string{"发布", "告警", "报告"},
			IPWhitelist:     []string{"127.0.0.1", "192.168.50.0/24"},
			RateLimitPerMin: 20,
			TotalSentCount:  18,
			LastSentAt:      at(-2),
			CreatedAt:       at(-1440),
			WebhookToken:    "goimbot_2bac7b98d9f5baba8a31defc735514fe",
			WebhookURL:      "http://192.168.50.18:47843/api/v1/robot/send?access_token=goimbot_2bac7b98d9f5baba8a31defc735514fe",
			LocalWebhookURL: "http://127.0.0.1:47843/api/v1/robot/send?access_token=goimbot_2bac7b98d9f5baba8a31defc735514fe",
			SignSecret:      "SEC527425fc60ea4bd28a1b875e4e7a61010c063ca605691a8c",
		},
	}

	state.Conversations = []domain.Conversation{
		{ID: "core-group", Kind: "group", GroupID: "core-team", Title: "核心平台研发群", Pinned: true, Preview: "苏禾：清单已确认，下午按这版推进发布。", UpdatedAt: at(0)},
		{ID: "release-group", Kind: "group", GroupID: "release-team", Title: "版本发布协同群", Pinned: true, Unread: 3, Preview: "陈墨：@周予安 灰度发布排期已更新，请确认窗口", UpdatedAt: at(-3)},
		{ID: "ops-group", Kind: "group", GroupID: "ops-team", Title: "监控告警与运维群", Unread: 1, Preview: "[机器人] [链接] 2026 Q4 系统容量压测报告", UpdatedAt: at(-5)},
		{ID: "c-su", Kind: "direct", PeerID: "su", Unread: 2, Preview: "评审纪要发你了，你看下细节", UpdatedAt: at(-7)},
		{ID: "c-xu", Kind: "direct", PeerID: "xu", Preview: "[图片] 架构拓扑草案.png", UpdatedAt: at(-16)},
		{ID: "c-lin", Kind: "direct", PeerID: "lin", Preview: "我在工位，随时过来对齐", UpdatedAt: at(-25)},
		{ID: "arch-group", Kind: "group", GroupID: "arch-team", Title: "基础架构评审组", Muted: true, Preview: "许知远：[文件] 跨网段压测方案.pdf", UpdatedAt: at(-34)},
		{ID: "c-chen", Kind: "direct", PeerID: "chen", Draft: "压测脚本我下午再核一遍", Preview: "下午三点对齐一下监控指标", UpdatedAt: at(-56)},
		{ID: "c-cheng", Kind: "direct", PeerID: "cheng", Unread: 1, Preview: "信创交付手册我补了两节", UpdatedAt: at(-63)},
		{ID: "c-gu", Kind: "direct", PeerID: "gu", Preview: "已经收到离线安装包", UpdatedAt: at(-72)},
		{ID: "c-xia", Kind: "direct", PeerID: "xia", Preview: "机房巡检完毕，稍后传日志", UpdatedAt: at(-86)},
	}

	stat, err := os.Stat(posterPath)
	if err != nil {
		t.Fatal(err)
	}
	state.Files = append(state.Files, domain.File{
		ID: "poster", Name: "Q4_发布指标看板.png", MIME: "image/png", InlineImage: true, Size: stat.Size(),
		SenderID: "lin", ConversationID: "core-group", SourcePath: posterPath, CreatedAt: at(-23),
		Shared: true, ShareURL: "http://192.168.50.18:47842/s/poster",
	})
	for _, item := range []struct {
		id, name, mime, sender string
		size                   int64
		minutes                int
	}{
		{"brief", "系统需求规格说明.pdf", "application/pdf", "su", 482 * 1024, -76},
		{"references", "内网通互通验收报告.zip", "application/zip", "xia", 24 * 1024 * 1024, -64},
		{"metrics", "网关吞吐压测曲线.png", "image/png", "shen", 312 * 1024, -53},
		{"copy", "发布回滚预案.md", "text/markdown", "su", 9 * 1024, -38},
		{"grid", "架构拓扑草案.png", "image/png", "xu", 0, -32},
		{"checklist", "Q4_核心平台交付清单.pdf", "application/pdf", "self", 684 * 1024, -5},
	} {
		path := ""
		if item.id == "grid" {
			path = gridPath
			stGrid, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			item.size = stGrid.Size()
		} else if item.id == "checklist" || item.id == "copy" || item.id == "brief" {
			path = filepath.Join(dir, item.id)
			if err := os.WriteFile(path, []byte("GoIM synthetic showcase file"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(path, item.size); err != nil {
				t.Fatal(err)
			}
		}
		state.Files = append(state.Files, domain.File{
			ID: item.id, Name: item.name, MIME: item.mime, Size: item.size, SenderID: item.sender,
			ConversationID: "core-group", SourcePath: path, CreatedAt: at(item.minutes),
		})
	}

	state.Files = append(state.Files,
		domain.File{
			ID: "delivery", Name: "Q4_核心平台交付资料", Size: 1717986918, ShareFolder: true,
			ShareEntryCount: 32, SenderID: "lin", Shared: true, CreatedAt: at(2),
			MemberURL: "http://192.168.50.21:47842/s/delivery",
			ShareURL:  "http://192.168.50.18:47842/s/delivery",
		},
		domain.File{
			ID: "archive", Name: "研发规范归档", Size: 3650722201, ShareFolder: true,
			ShareEntryCount: 128, SenderID: "xu", Shared: true, ShareProtected: true,
			MemberURL: "http://192.168.50.22:47842/s/archive",
			CreatedAt: at(-1080), ShareURL: "http://192.168.50.18:47842/s/archive",
		},
		domain.File{
			ID: "peer-notes", Name: "技术评审会议纪要.pdf", MIME: "application/pdf",
			Size: 173001, SenderID: "lin", Shared: true, CreatedAt: at(-18),
		},
		domain.File{
			ID: "peer-assets", Name: "信创适配资料包.zip", MIME: "application/zip",
			Size: 1201234, SenderID: "xia", Shared: true, CreatedAt: at(-61),
		},
	)

	checklist := state.File("checklist")
	checklist.Shared = true
	checklist.ShareURL = "http://192.168.50.18:47842/s/checklist"
	for index := range state.Files {
		if state.Files[index].ID == checklist.ID {
			state.Files[index] = checklist
			break
		}
	}
	for _, peer := range []string{"lin", "xu", "su", "chen", "xia"} {
		status, done, speed := "completed", checklist.Size, float64(0)
		if peer == "chen" {
			status, done, speed = "transferring", checklist.Size*72/100, 836*1024
		}
		state.Transfers = append(state.Transfers, domain.Transfer{
			ID: "send-" + peer, FileID: checklist.ID, ConversationID: "core-group", PeerID: peer,
			Direction: "send", Status: status, Name: checklist.Name, Size: checklist.Size, Done: done, Speed: speed, UpdatedAt: at(-4),
		})
	}
	state.Transfers = append(state.Transfers,
		domain.Transfer{
			ID: "incoming-checklist", FileID: "peer-offer", ConversationID: "core-group", PeerID: "lin",
			Direction: "receive", Status: "offered", Name: "Q4_系统验收清单.xlsx",
			Size: 25395, UpdatedAt: at(-1),
		},
		domain.Transfer{
			ID: "incoming-archive", FileID: "delivery", FromShare: true, ShareProject: "delivery", ShareFolder: true, PeerID: "lin",
			Direction: "receive", Status: "transferring", Name: "Q4_核心平台交付资料",
			Size: 1717986918, Done: 1170000000, Speed: 25794970, UpdatedAt: at(0),
		},
		domain.Transfer{
			ID: "incoming-fonts", FileID: "baseline-offer", ConversationID: "core-group", PeerID: "su",
			Direction: "receive", Status: "offered", Name: "内网安全基线工具包.zip",
			Size: 586 * 1024 * 1024, UpdatedAt: at(-9),
		},
		domain.Transfer{
			ID: "web-receive", FileID: "web-file", WebSender: "192.168.50.28", Direction: "receive",
			Status: "completed", Name: "机房网络拓扑图.pdf", Size: 482734, Done: 482734, UpdatedAt: at(-2),
		},
		domain.Transfer{
			ID: "failed-render", FileID: "demo-video", ConversationID: "core-group", PeerID: "xu",
			Direction: "send", Status: "failed", Name: "系统演示录屏.mp4",
			Size: 248 * 1024 * 1024, Done: 96 * 1024 * 1024, Error: "连接中断，可重新发送",
			UpdatedAt: at(-33),
		},
	)

	// Main showcase group messages: business KPI image + reactions, @mention highlight + reactions, file, quote reply.
	for i, m := range []struct {
		sender, kind, text, file string
		minutes                  int
		quote                    *domain.MessageQuote
		reactions                []domain.MessageReaction
	}{
		{
			"lin", "image", "", "poster", -23, nil,
			[]domain.MessageReaction{
				{Emoji: "👍", PeerIDs: []string{"self", "xu", "su"}},
				{Emoji: "❤️", PeerIDs: []string{"chen", "gu"}},
				{Emoji: "🥳", PeerIDs: []string{"lin"}},
			},
		},
		{
			"xu", "text", "@周予安 时延和吞吐指标已达标，内网通与飞秋互通回归也全部绿灯。", "", -16, nil,
			[]domain.MessageReaction{
				{Emoji: "👍", PeerIDs: []string{"self", "lin"}},
				{Emoji: "👏", PeerIDs: []string{"su"}},
			},
		},
		{"self", "file", checklist.Name, "checklist", -5, nil, nil},
		{
			"su", "text", "清单已确认，下午按这版推进发布。", "", 0,
			&domain.MessageQuote{
				MessageID:  "core-2",
				SenderID:   "self",
				SenderName: "周予安",
				Kind:       "file",
				FileName:   checklist.Name,
			},
			[]domain.MessageReaction{
				{Emoji: "🫡", PeerIDs: []string{"self", "chen"}},
			},
		},
	} {
		state.Messages = append(state.Messages, domain.Message{
			ID: fmt.Sprintf("core-%d", i), ConversationID: "core-group", SenderID: m.sender, Kind: m.kind,
			Text: m.text, FileID: m.file, Quote: m.quote, Reactions: m.reactions, Status: "delivered", CreatedAt: at(m.minutes),
		})
	}

	// Unread @mention in release-group triggers the red [有人@我] sidebar badge.
	state.Messages = append(state.Messages, domain.Message{
		ID: "rel-unread-at", ConversationID: "release-group", SenderID: "chen", Kind: "text",
		Text: "@周予安 灰度发布排期已更新，请确认窗口。", Status: "delivered", CreatedAt: at(-3),
	})

	// Robot showcase messages in ops-group (text, markdown, actionCard, link).
	baseRobot := func(mentionAll bool, peerIDs, labels []string) domain.RobotMessage {
		return domain.RobotMessage{
			RobotID:        "rob_2bac7b98d9f5",
			RobotName:      "发布通知助手",
			AvatarIcon:     "rocket",
			AvatarColor:    "#2563eb",
			MentionAll:     mentionAll,
			MentionPeerIDs: peerIDs,
			MentionLabels:  labels,
		}
	}
	rText := baseRobot(false, []string{"lin"}, []string{"@林晚"})
	rMD := baseRobot(true, nil, []string{"@所有人"})
	rMD.Markdown = &domain.RobotMarkdownPayload{
		Title: "生产环境 CPU 告警汇总",
		Text:  "### 生产告警详情\n> 告警级别：**P1 严重** · 触发集群 `prod-cn-east`\n\n- 服务：`goim-gateway`\n- 指标：CPU 持续 5 分钟 **93.4%** ~~原阈值 80%~~\n- 处理人：请核查，[打开监控面板](https://grafana.internal/d/prod)",
	}
	rCard := baseRobot(false, []string{"lin"}, []string{"@林晚"})
	rCard.Card = &domain.RobotCardPayload{
		Title:          "版本 v0.4.0 生产发布完成",
		Text:           "自动化冒烟测试全部通过，核心接口 P99 耗时 **21ms**。",
		HeaderTheme:    "success",
		BtnOrientation: "1",
		Fields: []domain.RobotCardField{
			{Label: "发布环境", Value: "生产集群 (cn-east)"},
			{Label: "触发人", Value: "陈墨 (chen.mo)"},
			{Label: "代码分支", Value: "main @ 9f2a1c0"},
			{Label: "总耗时", Value: "38 秒"},
		},
		Buttons: []domain.RobotCardButton{
			{Title: "查看构建日志", ActionURL: "https://ci.internal/pipelines/1024", Style: "primary"},
			{Title: "一键回滚", ActionURL: "https://ci.internal/rollback/1024", Style: "danger"},
		},
	}
	rLink := baseRobot(true, nil, []string{"@所有人"})
	rLink.Link = &domain.RobotLinkPayload{
		Title:      "2026 Q4 系统容量压测报告",
		Text:       "点击查看局域网多节点群聊吞吐与文件直传压测完整指标与优化建议。",
		MessageURL: "https://docs.internal/reports/q4-capacity",
		PicURL:     promoRobotThumbURL,
	}

	state.Messages = append(state.Messages,
		domain.Message{
			ID: "ops-r1", ConversationID: "ops-group", SenderID: "chen", Kind: "text",
			Text: "【告警】支付网关连接池使用率达到 92%，请值班同学尽快排查数据库连接状态。", Robot: &rText,
			Status: "delivered", CreatedAt: at(-18),
		},
		domain.Message{
			ID: "ops-r2", ConversationID: "ops-group", SenderID: "chen", Kind: domain.MessageKindRobotMarkdown,
			Text: rMD.Markdown.Title, Robot: &rMD,
			Status: "delivered", CreatedAt: at(-12),
		},
		domain.Message{
			ID: "ops-r3", ConversationID: "ops-group", SenderID: "chen", Kind: domain.MessageKindRobotCard,
			Text: rCard.Card.Title, Robot: &rCard,
			Reactions: []domain.MessageReaction{{Emoji: "👍", PeerIDs: []string{"self", "lin", "xu"}}},
			Status:    "delivered", CreatedAt: at(-7),
		},
		domain.Message{
			ID: "ops-r4", ConversationID: "ops-group", SenderID: "chen", Kind: domain.MessageKindRobotLink,
			Text: rLink.Link.Title, Robot: &rLink,
			Status: "delivered", CreatedAt: at(-5),
		},
	)

	capabilities := domain.PrintCapabilities{
		Papers: []string{"A4", "A3"}, ColorModes: []string{domain.PrintColorMonochrome, domain.PrintColorColor},
		DuplexModes: []string{domain.PrintDuplexSimplex, domain.PrintDuplexLongEdge},
	}
	state.Printers = []domain.PrinterShare{
		{ID: "studio", OwnerID: "lin", OwnerName: "林晚", Name: "行政楼 3F · 彩色复合机", Capabilities: capabilities, Available: true},
		{ID: "meeting", OwnerID: "xu", OwnerName: "许知远", Name: "研发东区 · 双面激光打印机", Available: true,
			Capabilities: domain.PrintCapabilities{Papers: []string{"A4"}, DuplexModes: []string{domain.PrintDuplexLongEdge}}},
		{ID: "front", OwnerID: "xia", OwnerName: "夏岚", Name: "大会议室 · 文档打印机", Capabilities: domain.PrintCapabilities{Papers: []string{"A4"}}},
	}
	for i, name := range []string{"Q4_发布评审议程.pdf", "系统架构校样.pdf", "机房巡检清单.pdf"} {
		printer := state.Printers[i%2]
		status := domain.PrintStatusCompleted
		if i == 0 {
			status = domain.PrintStatusQueued
		}
		state.PrintJobs = append(state.PrintJobs, domain.PrintJob{ID: fmt.Sprintf("print-%d", i),
			PrinterID: printer.ID, PrinterName: printer.Name, PrinterOwnerID: printer.OwnerID, PrinterOwnerName: printer.OwnerName,
			SenderID: state.Self.ID, SenderName: state.Self.Name, FileName: name, Status: status,
			Options: domain.PrintOptions{Paper: "A4", Copies: 1}, CreatedAt: at(-12 - i*15), UpdatedAt: at(-10 - i*15)})
	}
	return state
}
