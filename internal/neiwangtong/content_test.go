package neiwangtong

import (
	"bytes"
	"strings"
	"testing"
)

func TestActiveSendFollowsDirectReceive(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		packet := formatProfileChange(localWireProfile(Peer{Name: "me", DirectReceive: enabled}, nil))
		want := "<ACTIVE_SEND>0</ACTIVE_SEND>"
		if enabled {
			want = "<ACTIVE_SEND>1</ACTIVE_SEND>"
		}
		if !bytes.Contains(packet, []byte(want)) {
			t.Fatalf("DirectReceive=%v did not advertise %s:\n%s", enabled, want, packet)
		}
	}
	taskID, op, err := ParseOperateSendFile(FormatOperateSendFile(42, fileSendDirect))
	if err != nil || taskID != 42 || op != 2 {
		t.Fatalf("direct send operation: %d %d %v", taskID, op, err)
	}
}

func TestChatPartsReadLinksBreaksAndUnknownContent(t *testing.T) {
	tests := []struct {
		name, dt, want string
	}{
		{"short link key", `{"txt":{"t":"normal","v":"看"}},{"lnk":{"v":"https://example.com/a?b=1"}},{"txt":{"t":"normal","v":"，好的"}}`,
			"看https://example.com/a?b=1，好的"},
		{"spaces around link stay verbatim", `{"txt":"see "},{"lnk":{"v":"https://x.example"}},{"txt":" next"}`, "see https://x.example next"},
		{"reserved test suffix split by stock client rejoins", `{"txt":{"t":"normal","v":"管控中心地址（上海）："}},{"lnk":{"v":"https://ft.alpha.invalid"}},{"txt":{"t":"normal","v":".example:9080/"}}`,
			"管控中心地址（上海）：https://ft.alpha.invalid.example:9080/"},
		{"reserved test suffix without port or uppercase rejoins", `{"txt":"上海："},{"lnk":{"v":"https://ft.alpha.invalid"}},{"txt":".example"},{"txt":" / "},{"lnk":{"v":"https://ft.beta.INVALID"}},{"txt":".EXAMPLE:9080/"},{"txt":" / "},{"lnk":{"v":"www.alpha.invalid"}},{"txt":".example"}`,
			"上海：https://ft.alpha.invalid.example / https://ft.beta.INVALID.EXAMPLE:9080/ / www.alpha.invalid.example"},
		{"punctuation and brackets around link stay verbatim", `{"txt":"地址:("},{"lnk":{"v":"https://x.example"}},{"txt":")请查收"}`,
			"地址:(https://x.example)请查收"},
		{"link before unknown part keeps separator", `{"lnk":{"v":"https://x.example"}},{"vote":{"v":"x"}}`,
			"https://x.example " + UnsupportedContent},
		{"unknown part before link keeps separator", `{"vote":{"v":"x"}},{"lnk":{"v":"https://x.example"}}`,
			UnsupportedContent + " https://x.example"},
		{"adjacent web and plainAddress links stay separated", `{"lnk":{"v":"https://a.example"}},{"lnk":{"v":"192.168.10.1:8080"}},{"lnk":{"v":"https://b.example"}},{"url":"example.com/docs"},{"lnk":{"v":"https://c.example"}}`,
			"https://a.example 192.168.10.1:8080 https://b.example example.com/docs https://c.example"},
		{"replaced hyperlink target separates from following word but keeps closing punct", `{"hyperlink":{"target":"https://d.example","v":"label"}},{"txt":"next"},{"txt":" ("},{"hyperlink":{"target":"https://e.example","v":"label"}},{"txt":")"}`,
			"https://d.example next (https://e.example)"},
		{"matching hyperlink target and label still rejoins split test suffix", `{"hyperlink":{"target":"https://ft.alpha.invalid","v":"https://ft.alpha.invalid"}},{"txt":".example:9080/"}`,
			"https://ft.alpha.invalid.example:9080/"},
		{"long link keys", `{"href":"http://a.example"},{"url":"https://b.example"},{"link":{"v":"https://c.example"}},{"hyperlink":{"target":"https://d.example","v":"label"}}`,
			"http://a.example https://b.example https://c.example https://d.example"},
		{"replaced href and url keep word boundaries", `{"hyperlink":{"href":"https://d.example","v":"docs"}},{"txt":"next "},{"txt":{"t":"lnk","url":"https://e.example","v":"page"}},{"txt":"word"}`, "https://d.example next https://e.example word"},
		{"matching href and label still rejoins test suffix", `{"hyperlink":{"href":"https://ft.alpha.invalid","v":"https://ft.alpha.invalid"}},{"txt":".example:9080/"}`, "https://ft.alpha.invalid.example:9080/"},
		{"text as string", `{"txt":"plain"},{"text":{"t":"sys","v":" system"}},{"txt":{"t":"md","v":" **md**"}}`, "plain system **md**"},
		{"breaks", `{"txt":{"t":"normal","v":"a"}},{"fmt":"nl"},{"txt":{"t":"normal","v":"b"}},{"nl":1},{"txt":"c"},{"br":{}},{"txt":"d"},{"fmt":"\r"},{"txt":"e"},{"fmt":{"t":"bold"}},{"txt":"f"}`,
			"a\nb\nc\nd\nef"},
		{"bare CR VT FF NEL LS PS normalized", `{"txt":{"t":"normal","v":"line1\r\nline2\rline3\u000bline4\fline5\u0085line6\u2028line7\u2029line8"}}`,
			"line1\nline2\nline3\nline4\nline5\nline6\nline7\nline8"},
		{"leading bare CR before hosts IP normalized", `{"txt":{"t":"normal","v":"\r192.0.2.44 ft.alpha.invalid.example"}}`,
			"\n192.0.2.44 ft.alpha.invalid.example"},
		{"CRLF split across adjacent txt items is one break", `{"txt":{"t":"normal","v":"line1\r"}},{"txt":{"t":"normal","v":"\nline2"}}`,
			"line1\nline2"},
		{"consecutive CR across adjacent txt items stays two breaks", `{"txt":{"t":"normal","v":"line1\r"}},{"txt":{"t":"normal","v":"\rline2"}}`,
			"line1\n\nline2"},
		{"explicit break elements after trailing CR are not swallowed", `{"txt":"a\r"},{"fmt":"nl"},{"txt":"b\r"},{"nl":1},{"txt":"c\r"},{"br":{}},{"txt":"d\r"},{"fmt":"\r"},{"txt":"e"}`,
			"a\n\nb\n\nc\n\nd\n\ne"},
		{"ignored entry between trailing CR and LF does not swallow LF", `{"txt":"a\r"},{"txt":""},{"txt":"\nb\r"},{"retrieve":{}},{"txt":"\nc"}`,
			"a\n\nb\n\nc"},
		{"unknown parts keep order", `{"txt":"before "},{"vote":{"v":"x"}},{"txt":" after"}`, "before " + UnsupportedContent + " after"},
		{"unsafe links stay out", `{"lnk":{"v":"javascript:alert(1)"}},{"txt":" "},{"url":"file:///etc/passwd"},{"txt":" "},{"href":"https://exa mple.com"},{"txt":" "},{"url":"data:text/html,hi"},{"txt":" "},{"lnk":{"v":"192.168.10.1:0"}},{"txt":" "},{"lnk":{"v":"192.168.10.1:99999"}},{"txt":" "},{"lnk":{"v":"192.168.10.1:080"}},{"txt":" "},{"lnk":{"v":"999.999.999.999"}},{"txt":" "},{"lnk":{"v":"javascript:1"}},{"txt":" "},{"lnk":{"v":"file:80/etc/passwd"}}`,
			UnsupportedContent + " " + UnsupportedContent + " " + UnsupportedContent + " " + UnsupportedContent + " " + UnsupportedContent + " " + UnsupportedContent + " " + UnsupportedContent + " " + UnsupportedContent + " " + UnsupportedContent + " " + UnsupportedContent},
		{"bare IP and port preserved", `{"txt":{"t":"normal","v":"访问"}},{"lnk":{"v":"192.168.10.1:8080"}},{"txt":{"t":"normal","v":"即可"}}`,
			"访问192.168.10.1:8080即可"},
		{"ip port variants across link keys", `{"url":"192.168.10.1:8080"},{"txt":" "},{"txt":{"t":"url","v":"192.168.10.1:8080/api?a=1"}},{"txt":" "},{"txt":{"t":"lnk","v":"[::1]:8080"}},{"txt":" "},{"lnk":{"v":"[::1]"}},{"txt":" "},{"hyperlink":{"target":"","v":"localhost:3000"}},{"txt":" "},{"url":"example.com/docs"},{"txt":" "},{"lnk":{"v":"www.example.com"}}`,
			"192.168.10.1:8080 192.168.10.1:8080/api?a=1 [::1]:8080 [::1] localhost:3000 example.com/docs www.example.com"},
		{"malicious or malformed target overrides benign label", `{"hyperlink":{"target":"javascript:alert(1)","v":"192.168.10.1:8080"}},{"txt":" "},{"hyperlink":{"target":{"bad":1},"v":"192.168.10.1:8080"}}`,
			UnsupportedContent + " " + UnsupportedContent},
		{"unknown txt subtypes stay unsupported", `{"txt":{"t":"file","v":"report.pdf"}},{"txt":" "},{"txt":{"t":"vote","v":"1.2"}},{"txt":" "},{"txt":{"t":"at","v":"zhang.san"}}`,
			UnsupportedContent + " " + UnsupportedContent + " " + UnsupportedContent},
		{"long link rejected", `{"url":"https://example.com/` + strings.Repeat("a", maxLinkLength) + `"}`, UnsupportedContent},
		{"text with target is a link", `{"txt":{"t":"lnk","v":"https://e.example/x"}}`, "https://e.example/x"},
		{"unknown image", `{"img":{"t":"other","v":"x"}}`, UnsupportedContent},
		{"empty trailing text", `{"txt":{"t":"normal","v":"hi"}},{"txt":{"t":"normal","v":""}}`, "hi"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m, err := parseChatPayload(1, `{"app":"shiyeline","dt":[`+test.dt+`],"type":"0"}`)
			if err != nil || m.Text() != test.want {
				t.Fatalf("got %q, %v; want %q", m.Text(), err, test.want)
			}
		})
	}
}

func TestChatPartsKeepImagesBetweenLinks(t *testing.T) {
	m, err := parseChatPayload(1, `{"dt":[{"lnk":{"v":"https://a.example"}},{"img":{"t":"feihu","v":"7|0123456789abcdef0123456789abcdef"}},{"txt":"next"}],"type":"0"}`)
	if err != nil || len(m.Parts) != 3 || m.Parts[0].Text != "https://a.example" || m.Parts[1].Image == nil || m.Parts[2].Text != "next" {
		t.Fatalf("image and link order changed: %+v, %v", m.Parts, err)
	}
}
