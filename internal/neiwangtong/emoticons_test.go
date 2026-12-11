package neiwangtong

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestStockEmoticonsPreserveMixedChatText(t *testing.T) {
	const body = "你好🙂 & <中文> 👍 正常正文"
	packet, err := FormatSendMsg(32, body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(packet, []byte("&quot;1251&quot;")) || !bytes.Contains(packet, []byte("&quot;1297&quot;")) {
		t.Fatal("known emoji were not encoded as the original's native IDs")
	}
	message, err := ParseDirectMessage(packet)
	if err != nil || message.Text() != body {
		t.Fatalf("mixed native text was changed: %q, %v", message.Text(), err)
	}
	for _, part := range message.Parts {
		if part.Image != nil {
			t.Fatal("a built-in emoticon attempted an arbitrary image download")
		}
	}
}

func TestStockEmoticonOriginalBareFilenames(t *testing.T) {
	for i, filename := range stockOriginalFiles {
		got, ok := parseStockEmoticon(filename)
		if !ok || got != stockEmoticons[i] {
			t.Fatalf("parseStockEmoticon(%q) = (%q, %v), want (%q, true)", filename, got, ok, stockEmoticons[i])
		}
		gotUpper, okUpper := parseStockEmoticon(strings.ToUpper(filename))
		if !okUpper || gotUpper != stockEmoticons[i] {
			t.Fatalf("parseStockEmoticon(%q) = (%q, %v), want (%q, true)", strings.ToUpper(filename), gotUpper, okUpper, stockEmoticons[i])
		}
	}
}

func TestStockEmoticonExtendedFilenamesRoundTrip(t *testing.T) {
	for _, ext := range stockExtendedEmoticons {
		body := fmt.Sprintf("hi %s bye", ext.text)
		packet, err := FormatSendMsg(50, body)
		if err != nil {
			t.Fatalf("%s: FormatSendMsg: %v", ext.file, err)
		}
		wantToken := []byte("&quot;" + ext.file + "&quot;")
		if !bytes.Contains(packet, wantToken) {
			t.Fatalf("%s: packet did not encode extended filename token %q", ext.file, ext.file)
		}
		msg, err := ParseDirectMessage(packet)
		if err != nil || msg.Text() != body {
			t.Fatalf("%s: round-trip text = %q (err=%v), want %q", ext.file, msg.Text(), err, body)
		}
		for _, part := range msg.Parts {
			if part.Image != nil {
				t.Fatalf("%s: treated extended built-in emoticon as downloadable image", ext.file)
			}
		}
	}
}

func TestExtendedEmoticonLongestPrefixBeatsBaseEmoji(t *testing.T) {
	// 👋[欢迎] must encode as 2012.gif while standalone 👋 encodes as 1266.
	const body = "👋[欢迎] 和 👋"
	packet, err := FormatSendMsg(51, body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(packet, []byte("&quot;2012.gif&quot;")) {
		t.Fatalf("extended emoticon was truncated by shorter base emoji: %s", string(packet))
	}
	if !bytes.Contains(packet, []byte("&quot;1266&quot;")) {
		t.Fatalf("standalone base emoji was not encoded as 1266: %s", string(packet))
	}
	msg, err := ParseDirectMessage(packet)
	if err != nil || msg.Text() != body {
		t.Fatalf("round-trip = %q (err=%v), want %q", msg.Text(), err, body)
	}
}

func TestManyEmoticonsKeepWholeMessageWithinPartLimit(t *testing.T) {
	text := strings.Repeat("hi🙂", 100)
	packet, err := FormatSendMsg(33, text)
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseDirectMessage(packet)
	if err != nil || m.Text() != text || len(m.Parts) > 64 {
		t.Fatalf("long mixed-emoji text was truncated: %d parts, %v", len(m.Parts), err)
	}
}
