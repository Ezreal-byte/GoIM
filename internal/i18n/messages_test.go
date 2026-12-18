package i18n

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMessageTranslatesComposedConnectionErrors(t *testing.T) {
	SetLanguage(English)
	t.Cleanup(func() { SetLanguage(Chinese) })
	for input, want := range map[string]string{
		"连接 10.0.0.5:47842 失败: 未完成 GoIM TLS 握手（TLS 握手: EOF）":           "Could not connect to 10.0.0.5:47842: The GoIM TLS handshake did not complete (TLS handshake: EOF)",
		"未完成 GoIM TLS 握手（连接未经过所选网卡，请在「设置 → 网络 → 使用的网络」检查网卡，或改为「自动选择」）": "The GoIM TLS handshake did not complete (The connection did not use the selected network adapter. Check Settings → Network → Network adapter, or choose Automatic.)",
		"自动连接 18.49.1.2 失败（GoIM: 未完成 GoIM TLS 握手（读取对方身份信息: EOF））: 连接内网通设备 18.49.1.2:9011 失败: 内网通目标不在当前网络接口\n旧版设备 18.49.1.2:2425 未回复 UDP 探测，请检查客户端互通设置和防火墙": "Automatic connection to 18.49.1.2 failed (GoIM: The GoIM TLS handshake did not complete (Reading the peer's identity: EOF)): Could not connect to the Neiwangtong device 18.49.1.2:9011: The Neiwangtong destination is not on the current network adapter\nThe legacy device 18.49.1.2:2425 did not answer the UDP probe. Check its interoperability settings and firewall.",
		"内网通控制握手 10.0.0.9:9011超时，请检查双方网络、防火墙和目标地址后重试。": "Neiwangtong control handshake with 10.0.0.9:9011 timed out. Check the network, firewalls and destination address, then retry.",
		"端口 2425 已用于 GoIM 通信":          "Port 2425 is already used by GoIM",
		"聊天字号须在 12 到 24 之间":            "The chat font size must be between 12 and 24",
		"飞鸽／飞秋互通: 端口 2425 已用于 GoIM 通信": "IP Messenger / FeiQ interoperability: Port 2425 is already used by GoIM",
		"dial tcp: i/o timeout":        "dial tcp: i/o timeout",
		"某个未知的错误":                      "某个未知的错误",
	} {
		if got := Message(input); got != want {
			t.Errorf("Message(%q)\n got %q\nwant %q", input, got, want)
		}
	}
	SetLanguage(Chinese)
	if got := Message("连接 a 失败: b"); got != "连接 a 失败: b" {
		t.Fatalf("Chinese text changed: %q", got)
	}
}

func TestComposedMessagesKeepTheirPlaceholders(t *testing.T) {
	for chinese, english := range composedMessages {
		_, verbs := splitTemplate(chinese)
		_, englishVerbs := splitTemplate(english)
		if len(verbs) == 0 || string(verbs) != string(englishVerbs) {
			t.Errorf("%q has placeholders %q, English %q has %q", chinese, verbs, english, englishVerbs)
		}
	}
}

// TestConnectionErrorsHaveEnglishText keeps the errors a user sees while
// connecting to a peer translated: every Chinese error literal in these files
// needs an exact label or a composed template.
func TestConnectionErrorsHaveEnglishText(t *testing.T) {
	files := []string{
		"../core/protocol.go", "../core/node.go", "../core/compatibility.go", "../core/connect_manual.go",
		"../core/connect_manual_windows.go", "../core/ipmsg.go", "../core/neiwangtong.go",
		"../neiwangtong/service.go",
	}
	literal := regexp.MustCompile(`(?:errors\.New|fmt\.Errorf)\("((?:[^"\\]|\\.)*)"`)
	for _, file := range files {
		source, err := os.ReadFile(filepath.FromSlash(file))
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range literal.FindAllStringSubmatch(string(source), -1) {
			text := match[1]
			if !hasHan(text) {
				continue
			}
			if _, ok := en[text]; ok {
				continue
			}
			if _, ok := composedMessages[text]; ok {
				continue
			}
			if strings.Contains(text, "%") {
				t.Errorf("%s: composed error %q has no English template", file, text)
			} else {
				t.Errorf("%s: error %q has no English text", file, text)
			}
		}
	}
}
