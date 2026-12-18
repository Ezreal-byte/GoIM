package i18n

import (
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// composedMessages lists error templates that the core assembles with
// fmt.Errorf. Message matches a whole error against them, keeps addresses and
// numbers verbatim and translates each wrapped cause on its own, so a chain such
// as "连接 … 失败: 未完成 GoIM TLS 握手（TLS 握手: EOF）" reads in one language.
var composedMessages = map[string]string{
	"连接 %s 失败: %w":             "Could not connect to %s: %w",
	"未完成 GoIM TLS 握手（%w）":      "The GoIM TLS handshake did not complete (%w)",
	"TLS 握手: %w":               "TLS handshake: %w",
	"发送身份信息: %w":               "Sending identity: %w",
	"读取对方身份信息: %w":             "Reading the peer's identity: %w",
	"对方头像无效: %w":               "The peer's avatar is invalid: %w",
	"不支持的消息类型: %s":             "Unsupported message type: %s",
	"无法连接 GoIM %s: %w":         "Could not connect to GoIM at %s: %w",
	"自动连接 %s 失败（GoIM: %v）: %w": "Automatic connection to %s failed (GoIM: %v): %w",
	"连接旧版设备 %s 失败: %w":         "Could not connect to the legacy device %s: %w",
	"旧版设备 %s 未回复 UDP 探测，请检查客户端互通设置和防火墙": "The legacy device %s did not answer the UDP probe. Check its interoperability settings and firewall.",
	"连接内网通设备 %s 失败: %w":                 "Could not connect to the Neiwangtong device %s: %w",
	"飞鸽／飞秋互通: %w":                       "IP Messenger / FeiQ interoperability: %w",
	"内网通互通: %w":                         "Neiwangtong interoperability: %w",
	"端口 %d 已用于 GoIM 通信":                 "Port %d is already used by GoIM",
	"界面字号须在 %d 到 %d 之间":                 "The interface font size must be between %d and %d",
	"聊天字号须在 %d 到 %d 之间":                 "The chat font size must be between %d and %d",
	"无效的内网通任务编号: %s":                    "Invalid Neiwangtong task number: %s",
	"接收目录空间不足：还需写入 %.2f GiB，当前可用 %.2f GiB。请另存到其他磁盘或释放空间后重试": "The download folder is full: %.2f GiB still needed, %.2f GiB free. Save to another disk or free some space, then retry.",
	"内网通 TCP 文件端口: %w":    "Neiwangtong TCP file port: %w",
	"内网通 TCP 文件夹端口: %w":   "Neiwangtong TCP folder port: %w",
	"内网通 UDP 控制端口: %w":    "Neiwangtong UDP control port: %w",
	"内网通 UDP 发现端口 %d: %w": "Neiwangtong UDP discovery port %d: %w",
	"内网通发现 %s: %w":        "Neiwangtong discovery of %s: %w",
	"内网通资料握手 %s: %w":      "Neiwangtong profile handshake with %s: %w",
	"内网通控制握手 %s: %w":      "Neiwangtong control handshake with %s: %w",
	"内网通文件发送中断: %w":       "Neiwangtong file transfer was interrupted: %w",
	"内网通发现 %s超时，请检查双方网络、防火墙和目标地址后重试。":   "Neiwangtong discovery of %s timed out. Check the network, firewalls and destination address, then retry.",
	"内网通资料握手 %s超时，请检查双方网络、防火墙和目标地址后重试。": "Neiwangtong profile handshake with %s timed out. Check the network, firewalls and destination address, then retry.",
	"内网通控制握手 %s超时，请检查双方网络、防火墙和目标地址后重试。": "Neiwangtong control handshake with %s timed out. Check the network, firewalls and destination address, then retry.",
}

func init() {
	for label, english := range map[string]string{
		"对方 GoIM 版本不兼容":   "The peer's GoIM version is incompatible",
		"对方 GoIM 身份与预期不符": "The peer's GoIM identity does not match the expected device",
		"对方资料格式无效":        "The peer's profile is malformed",
		"连接未经过所选网卡，请在「设置 → 网络 → 使用的网络」检查网卡，或改为「自动选择」": "The connection did not use the selected network adapter. Check Settings → Network → Network adapter, or choose Automatic.",
		"连接已关闭":                                 "The connection was closed",
		"群成员身份已失效":                              "The group membership is no longer valid",
		"无效聊天消息":                                "Invalid chat message",
		"无效消息长度":                                "Invalid message length",
		"消息超出大小限制":                              "The message exceeds the size limit",
		"应用协议版本不兼容":                             "The application protocol version is incompatible",
		"请输入 IP 或 IP:端口":                        "Enter an IP address or IP:port",
		"未知连接方式":                                "Unknown connection method",
		"端口须在 1 到 65535 之间":                     "The port must be between 1 and 65535",
		"未知互通协议":                                "Unknown interoperability protocol",
		"自动连接需要 IP 或 IP:GoIM 端口":                "Automatic connection needs an IP address or IP:GoIM port",
		"飞鸽／飞秋互通服务尚未就绪":                         "IP Messenger / FeiQ interoperability is not ready yet",
		"飞鸽／飞秋互通未运行，请检查网络设置":                    "IP Messenger / FeiQ interoperability is not running. Check the network settings.",
		"飞鸽／飞秋联系人尚未登记":                          "The IP Messenger / FeiQ contact has not signed in yet",
		"兼容文件标识无效":                              "Invalid compatible file ID",
		"兼容文件接收不完整，请重试":                         "The compatible file was not received completely. Retry.",
		"兼容文件邀请标识无效":                            "Invalid compatible file offer ID",
		"旧版兼容连接需要 IPv4 地址，例如 192.168.1.20:2425": "Legacy connections need an IPv4 address, for example 192.168.1.20:2425",
		"无效的飞鸽／飞秋附件":                            "Invalid IP Messenger / FeiQ attachment",
		"无效的飞鸽／飞秋消息":                            "Invalid IP Messenger / FeiQ message",
		"已发现内网通设备，但尚未建立内网通连接":                   "A Neiwangtong device was found, but no Neiwangtong connection is established yet",
		"已通过内网通原生协议连接，无需再建立飞鸽／飞秋连接":            "Already connected through native Neiwangtong. No IP Messenger / FeiQ connection is needed.",
		"已发现 GoIM 设备，但尚未建立 GoIM 连接":            "A GoIM device was found, but no GoIM connection is established yet",
		"内网通连接需要 IPv4 地址，例如 192.168.1.20:9011": "Neiwangtong connections need an IPv4 address, for example 192.168.1.20:9011",
		"内网通互通服务未开启":                           "Neiwangtong interoperability is off",
		"内网通互通服务未开启，请先在设置中启用":                  "Neiwangtong interoperability is off. Turn it on in Settings first.",
		"内网通群文件引用无效":                           "Invalid Neiwangtong group file reference",
		"内网通文件编号无效":                            "Invalid Neiwangtong file number",
		"刷新头像需要内网通原生连接":                        "Refreshing the avatar needs a native Neiwangtong connection",
		"操作队列已满，请稍后重试":                         "The action queue is full. Try again later.",
		"内网通目标不在当前网络接口":                        "The Neiwangtong destination is not on the current network adapter",
		"隐身状态下不可探测内网通":                         "Neiwangtong devices cannot be probed while you are invisible",
		"内网通控制地址和已知设备冲突":                       "The Neiwangtong control address conflicts with a known device",
		"内网通文件超出此版本的传输范围":                      "The Neiwangtong file exceeds what this version can transfer",
		"内网通任务编号已被占用":                          "The Neiwangtong task number is already in use",
		"内网通任务与联系人不匹配":                         "The Neiwangtong task does not match the contact",
		"无法读取本机打印机":                            "Could not read local printers",
		"无法更改保存位置":                             "Could not change the download folder",
		"无法选择保存位置":                             "Could not choose a save location",
		"无法保存跨网段发现":                            "Could not save cross-subnet discovery",
		"无法创建诊断报告":                             "Could not create the diagnostic report",
		"无法保存诊断报告":                             "Could not save the diagnostic report",
	} {
		if _, exists := en[label]; !exists {
			en[label] = english
		}
	}
}

type messagePattern struct {
	match   *regexp.Regexp
	verbs   []byte
	english []string
}

var (
	messagePatternsOnce sync.Once
	messagePatterns     []messagePattern

	messageCacheMu sync.Mutex
	messageCache   = map[string]string{}
)

const messageCacheLimit = 128

// Message translates a backend error or status text for display. Exact labels
// go through the same table as T; composed errors are matched against their
// templates. Text it cannot recognise is returned unchanged. Results are cached
// because some callers show the same status on every frame.
func Message(text string) string {
	if !english.Load() || text == "" {
		return text
	}
	if translated, ok := en[text]; ok {
		return translated
	}
	if !hasHan(text) {
		return text
	}
	messageCacheMu.Lock()
	translated, ok := messageCache[text]
	messageCacheMu.Unlock()
	if ok {
		return translated
	}
	translated = translateMessage(text, 0)
	messageCacheMu.Lock()
	if len(messageCache) >= messageCacheLimit {
		clear(messageCache)
	}
	messageCache[text] = translated
	messageCacheMu.Unlock()
	return translated
}

func translateMessage(text string, depth int) string {
	if translated, ok := en[text]; ok {
		return translated
	}
	if depth > 8 || !hasHan(text) {
		return text
	}
	if strings.Contains(text, "\n") {
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			lines[i] = translateMessage(line, depth+1)
		}
		return strings.Join(lines, "\n")
	}
	messagePatternsOnce.Do(compileMessagePatterns)
	for _, pattern := range messagePatterns {
		parts := pattern.match.FindStringSubmatch(text)
		if parts == nil {
			continue
		}
		var out strings.Builder
		for i, literal := range pattern.english {
			out.WriteString(literal)
			if i >= len(pattern.verbs) {
				break
			}
			value := parts[i+1]
			if pattern.verbs[i] == 'w' || pattern.verbs[i] == 'v' {
				value = translateMessage(value, depth+1)
			}
			out.WriteString(value)
		}
		return out.String()
	}
	return text
}

func compileMessagePatterns() {
	for chinese, english := range composedMessages {
		literals, verbs := splitTemplate(chinese)
		englishLiterals, englishVerbs := splitTemplate(english)
		if string(verbs) != string(englishVerbs) {
			panic("i18n: composed message verbs differ for " + chinese)
		}
		var expr strings.Builder
		expr.WriteString(`^`)
		for i, literal := range literals {
			expr.WriteString(regexp.QuoteMeta(literal))
			if i >= len(verbs) {
				break
			}
			switch verbs[i] {
			case 'd':
				expr.WriteString(`(-?\d+)`)
			case 'f':
				expr.WriteString(`(-?[\d.]+)`)
			case 's':
				expr.WriteString(`(.+?)`)
			default:
				expr.WriteString(`(.+)`)
			}
		}
		expr.WriteString(`$`)
		messagePatterns = append(messagePatterns, messagePattern{
			match: regexp.MustCompile(expr.String()), verbs: verbs, english: englishLiterals,
		})
	}
	// A longer template is more specific, so it is tried before a shorter one
	// that could match the same text by swallowing it into a placeholder.
	sort.SliceStable(messagePatterns, func(i, j int) bool {
		left, right := messagePatterns[i].match.String(), messagePatterns[j].match.String()
		if len(left) != len(right) {
			return len(left) > len(right)
		}
		return left < right
	})
}

// splitTemplate splits a printf template into the literal text around each
// verb and the verb letters. A precision such as %.2f is accepted.
func splitTemplate(template string) (literals []string, verbs []byte) {
	var current strings.Builder
	for i := 0; i < len(template); i++ {
		if template[i] != '%' || i+1 >= len(template) {
			current.WriteByte(template[i])
			continue
		}
		j := i + 1
		for j < len(template) && (template[j] == '.' || template[j] >= '0' && template[j] <= '9') {
			j++
		}
		if j >= len(template) || !strings.ContainsRune("swvdf", rune(template[j])) {
			current.WriteByte(template[i])
			continue
		}
		literals = append(literals, current.String())
		current.Reset()
		verbs = append(verbs, template[j])
		i = j
	}
	return append(literals, current.String()), verbs
}

func hasHan(text string) bool {
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}
