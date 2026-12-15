package neiwangtong

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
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

func TestPickerAliasEmoticonsEncodeAsNativeTokensForStockPeers(t *testing.T) {
	packet, err := formatMessage(52, "", nativeTextPartsForPeer("😀😘😱🙏🤣", true), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1253", "2014.gif", "2006.gif", "2016.gif", "1267"} {
		if !bytes.Contains(packet, []byte("&quot;"+want+"&quot;")) {
			t.Fatalf("expected native token %q in stock packet: %s", want, string(packet))
		}
	}
	// Lossless path for GoIM peers keeps unmapped Unicode emoji intact.
	lossless, err := FormatSendMsg(53, "😀❤️🌹")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ParseDirectMessage(lossless)
	if err != nil || msg.Text() != "😀❤️🌹" {
		t.Fatalf("lossless round-trip = %q (err=%v), want 😀❤️🌹", msg.Text(), err)
	}
	// Stock fallback labels avoid tofu boxes for picker emojis without stock GIFs.
	fbPkt, err := formatMessage(54, "", nativeTextPartsForPeer("送你❤️和🌹💣", true), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	fbMsg, err := ParseDirectMessage(fbPkt)
	if err != nil || fbMsg.Text() != "送你[爱心]和[玫瑰][炸弹]" {
		t.Fatalf("stock fallback text = %q (err=%v), want 送你[爱心]和[玫瑰][炸弹]", fbMsg.Text(), err)
	}
}
