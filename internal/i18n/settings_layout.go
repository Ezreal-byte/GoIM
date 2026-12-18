package i18n

// settingsEnglish is kept separate from the main catalog so settings layout
// copy can grow without making the shared locale table harder to scan. init
// runs after package variables, so these entries are merged into en in a
// deterministic order regardless of file declaration order.
var settingsEnglish = [...]struct {
	source, translated string
}{
	{"允许接收方重复下载", "Allow recipients to download again"},
	{"仅限 GoIM 聊天文件。停止提供下载、撤回消息或源文件失效后不可再下载。", "For GoIM chat files only. Downloads stop when access is withdrawn, the message is recalled, or the source file becomes unavailable."},
	{"重新下载", "Download again"},
	{"正在请求重新下载", "Requesting another download"},
	{"停止提供下载", "Stop providing downloads"},
	{"发送方已关闭文件重复下载", "The sender has disabled repeat downloads."},
	{"发送方已停止提供文件下载", "The sender has stopped providing this file."},
	{"此文件无法重新下载，请让对方重新发送", "This file cannot be downloaded again. Ask the sender to resend it."},
	{"未启用", "Not configured"},
	{"所选网卡缺少与目标匹配的 IP 地址", "The selected interface has no IP address matching the destination."},
	{"自动", "Automatic"},
	{"跨网段发现", "Cross-subnet discovery"},
	{"高级网络设置", "Advanced network settings"},
	{"DNS 服务器", "DNS server"},
	{"发现域名", "Discovery domain"},
	{"发现状态", "Discovery status"},
	{"各网段需能互访。在入口和每台客户端开启「自动发现联系人」，填写内网 DNS 和相同的发现域名，再点击「保存」。", "On routed subnets, turn on “Discover contacts automatically” on the entry point and each client. Enter the internal DNS server and the same discovery domain, then save."},
	{"仅供 GoIM 使用，清空并保存可关闭。", "Used only by GoIM. Clear and save to disable."},
	{"请管理员将该域的 _goim._tcp SRV 记录指向一台常在线的 GoIM，作为发现入口。", "Ask your administrator to point the domain’s _goim._tcp SRV record to an always-on GoIM entry point."},
	{"请输入有效的 DNS 服务器 IP 或 IP:端口", "Enter a valid DNS server IP or IP:port."},
	{"发现域名无效", "Invalid discovery domain."},
	{"自动发现已关闭", "Automatic discovery is off"},
	{"隐身时暂停发现", "Discovery is paused while invisible"},
	{"正在查询 DNS 服务记录", "Looking up the DNS service record"},
	{"未找到 GoIM 服务记录", "No GoIM service record found"},
	{"查询 DNS 失败，请检查服务器地址和网络", "DNS lookup failed. Check the server address and network."},
	{"已找到 GoIM 入口，正在连接", "GoIM entry point found. Connecting…"},
	{"已连接发现入口", "Connected to the discovery entry point"},
	{"已连接，等待入口确认发现域", "Connected. Waiting for the entry point to confirm the domain."},
	{"入口版本未支持跨网段发现", "The entry point needs a version with cross-subnet discovery."},
	{"本机是发现入口", "This device is a discovery entry point"},
	{"例如 192.168.1.12 或 192.168.1.12:47842", "e.g. 192.168.1.12 or 192.168.1.12:47842"},
	{"先选择连接方式，再输入对方设备地址。", "Choose a connection method, then enter the peer's address."},
	{"应用内", "In GoIM"},
	{"全局", "Global"},
	{"其他", "Other"},
	{"仅在 GoIM 获得焦点时生效", "Active only while GoIM has focus"},
	{"在系统中全局注册，可显示或隐藏 GoIM", "Registered with the system to show or hide GoIM"},
	{"由现有用户设置保留", "Preserved from your existing settings"},
	{"点击键帽录制", "Click a keycap to record"},
	{"点击键帽录制组合键", "Click the keycap to record a shortcut"},
	{"录制快捷键", "Record shortcut"},
	{"为“%s”按下组合键。Tab 在弹窗内移动焦点，Esc 取消。", "Press a key combination for “%s”. Tab moves focus in this dialog; Esc cancels."},
	{"使用默认", "Use default"},
	{"界面字号", "Interface font size"},
	{"调整 GoIM 全窗口文字大小", "Change text size across GoIM windows"},
	{"聊天字号", "Chat font size"},
	{"调整聊天消息和输入框的文字大小，与界面字号叠加", "Change the text size of chat messages and the message box. Adds to the interface font size."},
	{"界面字体", "Interface font"},
	{"更改 GoIM 窗口、菜单和设置页使用的字体", "Choose the font used by GoIM windows, menus, and settings"},
	{"选择字体", "Choose font"},
	{"当前：%s", "Current: %s"},
	{"系统默认", "System default"},
	{"搜索已安装的字体", "Search installed fonts"},
	{"正在读取已安装的字体…", "Loading installed fonts…"},
	{"未找到匹配的字体。", "No matching fonts."},
	{"当前平台没有可枚举的系统字体。", "System fonts cannot be listed on this platform."},
	{"应用所选字体", "Apply selected font"},
	{"当前", "Current"},
	{"已保存的字体未安装，暂时使用系统字体", "The saved font is not installed; the system font is being used"},
	{"当前平台不支持更改界面字体", "This platform cannot change the interface font"},
	{"Aa Bb Cc 你好，世界！ 0123456789", "Aa Bb Cc Hello, world! 0123456789"},
}

func init() {
	for _, entry := range settingsEnglish {
		en[entry.source] = entry.translated
	}
}
