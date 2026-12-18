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
		{"ascii word before link", `{"txt":"see"},{"lnk":{"v":"https://x.example"}},{"txt":"next"}`, "see https://x.example next"},
		{"long link keys", `{"href":"http://a.example"},{"url":"https://b.example"},{"link":{"v":"https://c.example"}},{"hyperlink":{"target":"https://d.example","v":"label"}}`,
			"http://a.example https://b.example https://c.example https://d.example"},
		{"text as string", `{"txt":"plain"},{"text":{"t":"sys","v":" system"}},{"txt":{"t":"md","v":" **md**"}}`, "plain system **md**"},
		{"breaks", `{"txt":{"t":"normal","v":"a"}},{"fmt":"nl"},{"txt":{"t":"normal","v":"b"}},{"nl":1},{"txt":"c"},{"br":{}},{"fmt":{"t":"bold"}},{"txt":"d"}`,
			"a\nb\nc\nd"},
		{"unknown parts keep order", `{"txt":"before "},{"vote":{"v":"x"}},{"txt":" after"}`, "before " + UnsupportedContent + " after"},
		{"unsafe links stay out", `{"lnk":{"v":"javascript:alert(1)"}},{"txt":" "},{"url":"example.com"},{"txt":" "},{"href":"https://exa mple.com"}`,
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
