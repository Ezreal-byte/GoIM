package desktop

import (
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type settingSearchItem struct {
	tab             panelSettingsTab
	title, keywords string
}

// Keys are also the labels used by the destination controls. Add aliases for
// terms users type that differ from the displayed setting name.
var searchableSettings = []settingSearchItem{
	{panelSettingsGeneral, "编辑资料", "昵称 头像 签名 部门 nickname avatar profile"},
	{panelSettingsGeneral, "界面语言", "language English 简体中文"},
	{panelSettingsGeneral, "开机自启", "启动 autostart launch"},
	{panelSettingsGeneral, "关闭主窗口", "托盘 tray"},
	{panelSettingsGeneral, "硬件加速", "软件渲染 兼容模式 显卡 卡死 花屏 Vulkan GPU hardware acceleration software rendering"},
	{panelSettingsAppearance, "主题风格", "主题 配色 外观 浅色 深色 明亮 暗黑 企业蓝 青松绿 中国红 暖玉纸 palette theme light dark cobalt slate pine crimson warm"},
	{panelSettingsAppearance, "显示 GitHub 图标", "顶栏 GoIM 项目 主页 仓库 title bar project repository"},
	{panelSettingsAppearance, "界面字号", "字体 大小 font size"},
	{panelSettingsAppearance, "聊天字号", "消息 输入框 字体 大小 chat font size"},
	{panelSettingsAppearance, "界面字体", "font family"},
	{panelSettingsAppearance, "自定义背景", "聊天 壁纸 wallpaper"},
	{panelSettingsAppearance, "背景透明度", "背景深浅 opacity transparency"},
	{panelSettingsChat, "会话显示模式", "消息气泡 左对齐 左右分布 飞书 聊天布局 chat layout bubble left split feishu"},
	{panelSettingsChat, "发送消息", "Enter Ctrl+Enter Shift+Enter 换行"},
	{panelSettingsChat, "点击截图按钮时保留当前窗口", "截图 隐藏 窗口 screenshot hide capture"},
	{panelSettingsChat, "自动同意群聊邀请", "群聊 邀请 自动入群 免确认 group invite auto accept join"},
	{panelSettingsChat, "隐藏离线联系人", "offline"},
	{panelSettingsChat, "按部门自动分组", "部门 组织架构 联系人 分组 department group auto"},
	{panelSettingsNotifications, "桌面通知", "消息提醒 notification"},
	{panelSettingsNotifications, "提示音", "铃声 声音 静音 mute sound"},
	{panelSettingsNotifications, "打开消息预览", "隐藏 隐私 通知 托盘 preview privacy"},
	{panelSettingsVoice, "麦克风", "输入设备 microphone input"},
	{panelSettingsVoice, "麦克风音量", "输入音量 input volume"},
	{panelSettingsVoice, "扬声器", "输出设备 speaker output"},
	{panelSettingsVoice, "扬声器音量", "输出音量 output volume"},
	{panelSettingsVoice, "设备列表", "刷新设备 refresh devices"},
	{panelSettingsVoice, "回声消除", "通话 音频处理 回音 啸叫 AEC echo cancellation"},
	{panelSettingsVoice, "智能降噪", "通话 音频处理 噪音 杂音 环境音 降噪 NS noise suppression"},
	{panelSettingsNetwork, "使用的网络", "网卡 适配器 接口 adapter interface"},
	{panelSettingsNetwork, "自动发现联系人", "局域网 LAN discovery"},
	{panelSettingsNetwork, "手动连接", "地址 IP address"},
	{panelSettingsNetwork, "LocalSend 互通", "启用 LocalSend 手机 Android iOS 协议 端口 pin 局域网 compat"},
	{panelSettingsNetwork, "内网通互通", "协议 端口 UDP TCP neiwangtong port"},
	{panelSettingsNetwork, "飞鸽／飞秋互通", "协议 端口 UDP TCP IPMSG FeiQ port"},
	{panelSettingsNetwork, "DNS 服务器", "高级网络设置 跨网段发现 discovery server"},
	{panelSettingsNetwork, "发现域名", "高级网络设置 跨网段发现 DNS SRV domain"},
	{panelSettingsNetwork, "发现状态", "高级网络设置 跨网段发现 DNS status"},
	{panelSettingsNetwork, "跨网段 IP 扫描", "网段 扫描 跨网段 飞秋 IP 段 CIDR subnet scan range"},
	{panelSettingsTransfers, "默认保存位置", "文件接收 下载目录 download folder"},
	{panelSettingsTransfers, "文件归类方式", "子文件夹 按用户 按时间 按天 发送者 备注 日期 organize folder sender date"},
	{panelSettingsTransfers, "同名文件", "重命名 duplicate rename"},
	{panelSettingsTransfers, "允许接收方重复下载", "聊天文件 再次下载 download again repeat"},
	{panelSettingsTransfers, "网页上传需要确认", "网页接收 临时免确认 web upload approval"},
	{panelSettingsTransfers, "自动接收聊天视频", "视频下载 video"},
	{panelSettingsTransfers, "允许内网通同事直接发送文件", "主动发送 自动接收 neiwangtong direct send"},
	{panelSettingsTransfers, "统计共享文件下载次数", "被下载 计数 下载量 下载统计 download count statistics"},
	{panelSettingsTransfers, "启用打印共享", "打印 打印机 共享 beta 入口 隐藏 print printer share"},
	{panelSettingsSecurity, "启动时锁定", "启动保护 lock"},
	{panelSettingsSecurity, "使用系统验证解锁", "指纹 Windows Hello Touch ID biometrics"},
	{panelSettingsSecurity, "锁定密码", "修改密码 password"},
	{panelSettingsSecurity, "诊断与反馈", "日志 导出报告 一键保存 CPU 在线人数 diagnostics logs"},
	{panelSettingsSecurity, "清除所有用户数据", "清除数据 清空 重置 reset data"},
	{panelSettingsShortcuts, "恢复默认", "快捷键 重置 reset shortcuts"},
	{panelSettingsAbout, "开源许可", "license"},
	{panelSettingsAbout, "检查更新", "软件更新 升级 update"},
	{panelSettingsAbout, "自动检查更新", "软件更新 升级 update"},
	{panelSettingsAbout, "更新源", "局域网更新源 内网升级 管理员 代理 mirror update source"},
	{panelSettingsAbout, "将本机作为局域网更新源", "内网更新源 管理员 分发 mirror server"},
	{panelSettingsAbout, "应用版本", "构建信息 版本号 version build"},
	{panelSettingsAbout, "平台与架构", "构建信息 architecture platform"},
	{panelSettingsAbout, "源码提交", "构建信息 commit"},
	{panelSettingsAbout, "Go", "构建信息 Go version"},
	{panelSettingsAbout, "Viva", "构建信息 Viva version"},
	{panelSettingsAbout, "构建来源", "build source"},
	{panelSettingsAbout, "构建时间", "build time"},
	{panelSettingsAbout, "QQ 群", "交流 community"},
	{panelSettingsAbout, "微信群", "交流 wechat"},
	{panelSettingsAbout, "项目官网", "下载 website"},
	{panelSettingsAbout, "GitHub 仓库", "源码 repository"},
	{panelSettingsAbout, "问题反馈", "报告问题 issues"},
}

type settingsSearch struct {
	field           ui.Field
	query, language string
	resetScroll     bool
	shortcuts       []domain.Shortcut
	results         []settingSearchItem
	target          string
	anchor          ui.Box
}

func (s *settingsSearch) update(state domain.State) {
	query := strings.TrimSpace(s.field.Text())
	lang := i18n.Language()
	if query == s.query && (query == "" || s.language == lang && slices.Equal(s.shortcuts, state.Settings.Shortcuts)) {
		return
	}
	s.resetScroll = s.query != query
	s.query, s.language = query, lang
	s.results = s.results[:0]
	if query == "" {
		return
	}
	s.shortcuts = append(s.shortcuts[:0], state.Settings.Shortcuts...)
	terms := strings.Fields(strings.ToLower(query))
	add := func(item settingSearchItem) {
		category := panelSettingsLabels[item.tab]
		text := strings.ToLower(category + " " + i18n.T(category) + " " + item.title + " " + i18n.T(item.title) + " " + item.keywords)
		for _, word := range terms {
			if !strings.Contains(text, word) {
				return
			}
		}
		s.results = append(s.results, item)
	}
	for _, item := range searchableSettings {
		add(item)
	}
	for _, shortcut := range state.Settings.Shortcuts {
		add(settingSearchItem{panelSettingsShortcuts, shortcut.Action, shortcut.Keys + " " + i18n.T(shortcut.Scope)})
	}
}
func (p *Panels) selectSettingsTab(tab panelSettingsTab) {
	p.search.field.SetText("")
	p.search.query = ""
	p.search.target = ""
	if p.settingsTab != tab {
		p.cancelShortcutEdit()
		p.aboutLicense = false
		p.resetShortcuts = false
		p.settingsExtra.resetSecrets()
	}
	p.settingsTab = tab
	if tab == panelSettingsSecurity && p.refreshSystemUnlock != nil {
		ui.
			After(p.refreshSystemUnlock)
	}
	if tab == panelSettingsVoice && !p.settingsExtra.voiceDevices.known && !p.settingsExtra.voiceDevices.refreshing {
		p.settingsExtra.voiceDevices.refreshing = true
		ui.
			After(p.refreshVoiceDevices)
	}
}

func (p *Panels) openSettingResult(item settingSearchItem, state domain.State) {
	p.selectSettingsTab(item.tab)
	p.aboutLicense = item.title == "开源许可"
	p.scrollTabSet = false
	p.settingsScroll[item.tab] = 0
	p.search.target = i18n.T(item.title)
	switch item.title {
	case "DNS 服务器", "发现域名", "发现状态":
		p.settingsExtra.dns.advanced.Open = true
	case "跨网段 IP 扫描":
		p.settingsExtra.subnetScan.open = true
	case "编辑资料":
		p.search.target = state.Self.Name
	}
	ui.
		Canvas().RequestFrame()
}

func (p *Panels) drawSettingResults(state domain.State) {
	panelPageHeader(*ui.PageTheme(), i18n.T("搜索结果"), "", nil)
	ui.Part("setting-results")
	area := ui.Scroll().Grow(1).FillWidth().AlwaysScrollbars()
	if p.search.resetScroll {
		area.ScrollState().ScrollTo(0)
		p.search.resetScroll = false
	}
	area.Children(func() {
		if len(p.search.results) == 0 {
			ui.Text(i18n.T("没有匹配的设置")).Muted()
			return
		}
		for _, item := range p.search.results {
			label, category := i18n.T(item.title), i18n.T(panelSettingsLabels[item.tab])
			ui.KeyInt(int(item.tab))
			ui.Key(item.title)
			id := ui.ID()
			row := ui.Row().FillWidth().MinHeight(44).Items(ui.Center).PadX(8).Gap(12).Radius(radiusControl).
				Hover(ui.Look{}.Background(ui.PageTheme().Hover)).HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: category})
			if ui.Canvas().FocusVisible() == id {
				row.Stroke(1, ui.PageTheme().Ring)
			}
			row.Children(func() {
				ui.Text(label).Grow(1).Ellipsis()
				ui.Text(category).Muted().FontSize(textSize(12))
			})
			if row.Clicked() {
				p.openSettingResult(item, state)
			}
		}
	})
}

func (p *Panels) settingAnchor(label string, box ui.Box) {
	if p.search.target != "" && p.search.target == label {
		p.search.anchor = box
	}
}
