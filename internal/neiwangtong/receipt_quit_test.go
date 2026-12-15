package neiwangtong

import (
	"bytes"
	"net/netip"
	"testing"
)

func TestDirectMessageReceiptHideRecordAndFlashScreenCodecs(t *testing.T) {
	// Legacy RECEIPT=1 request.
	legacyPacket, err := FormatSendMsg(701, "请回复回执")
	if err != nil {
		t.Fatal(err)
	}
	legacyPacket = bytes.Replace(legacyPacket, []byte("<RECEIPT>0</RECEIPT>"), []byte("<RECEIPT>1</RECEIPT>"), 1)
	msg, err := ParseDirectMessage(legacyPacket)
	if err != nil || !msg.ReceiptRequested || msg.ReceiptModern || msg.IsReadReceipt || msg.HideRecord {
		t.Fatalf("unexpected legacy receipt parse: %+v, err=%v", msg, err)
	}

	// Modern JSON type="1" request.
	modernPacket, err := FormatSendMsg(702, "重要通知")
	if err != nil {
		t.Fatal(err)
	}
	modernPacket = bytes.Replace(modernPacket, []byte("&quot;type&quot;&nbsp;:&nbsp;&quot;0&quot;"), []byte("&quot;type&quot;&nbsp;:&nbsp;&quot;1&quot;"), 1)
	modernMsg, err := ParseDirectMessage(modernPacket)
	if err != nil || !modernMsg.ReceiptRequested || !modernMsg.ReceiptModern || modernMsg.IsReadReceipt {
		t.Fatalf("unexpected modern receipt parse: %+v, err=%v", modernMsg, err)
	}

	// Modern JSON type="8" read receipt response.
	replyPacket, err := FormatModernReadReceipt(703, "已阅读消息：重要通知")
	if err != nil {
		t.Fatal(err)
	}
	replyMsg, err := ParseDirectMessage(replyPacket)
	if err != nil || !replyMsg.IsReadReceipt || len(replyMsg.Parts) != 0 {
		t.Fatalf("expected type=8 to parse as read receipt without visible parts: %+v, err=%v", replyMsg, err)
	}

	// 1006 X_SEND_RECEIPT.
	receiptWire := FormatSendReceipt(701)
	gotID, err := ParseSendReceipt(receiptWire)
	if err != nil || gotID != 701 {
		t.Fatalf("ParseSendReceipt = (%d, %v), want 701", gotID, err)
	}

	// HIDE_RECORD=1 private chat flag.
	privatePacket, err := FormatSendMsg(704, "秘密")
	if err != nil {
		t.Fatal(err)
	}
	privatePacket = bytes.Replace(privatePacket, []byte("<HIDE_RECORD>0</HIDE_RECORD>"), []byte("<HIDE_RECORD>1</HIDE_RECORD>"), 1)
	privateMsg, err := ParseDirectMessage(privatePacket)
	if err != nil || !privateMsg.HideRecord {
		t.Fatalf("expected HideRecord=true: %+v, err=%v", privateMsg, err)
	}

	// 1007 X_SEND_FLASH_SCREEN.
	for _, ft := range []uint32{0, 1, 2} {
		parsed, err := ParseFlashScreen(FormatFlashScreen(ft))
		if err != nil || parsed != ft {
			t.Fatalf("ParseFlashScreen(%d) = (%d, %v)", ft, parsed, err)
		}
	}
	if _, err := ParseFlashScreen(FormatFlashScreen(9)); err == nil {
		t.Fatal("expected unsupported flash screen type to fail")
	}
}

func TestStaleQuitIsolatedByProfileTagAndControlEndpoint(t *testing.T) {
	s := &Service{
		peers:       make(map[string]*nativePeer),
		sessionTags: make(map[*enetSession][16]byte),
		enet:        &ENetTransport{sessions: make(map[netip.AddrPort]*enetSession)},
	}
	const peerID = "11111111111111111111111111111111"
	ep1 := netip.MustParseAddrPort("127.0.0.1:9012")
	ep2 := netip.MustParseAddrPort("127.0.0.1:9013")
	oldSess := &enetSession{active: true}
	tagOld := [16]byte{1, 1, 1, 1}
	tagNew := [16]byte{2, 2, 2, 2}

	s.enet.sessions[ep1] = oldSess
	s.peers[peerID] = &nativePeer{
		peer:        Peer{ID: peerID, Online: true},
		control:     ep1,
		instanceTag: tagNew,
	}
	s.sessionTags[oldSess] = tagOld

	// Old session tag != newer peer instanceTag -> stale X_QUIT must be ignored.
	if !s.isStaleQuit(peerID, ep1) {
		t.Fatal("stale X_QUIT from old instance tag was not ignored")
	}

	// Matching session tag on current endpoint -> valid X_QUIT must be accepted.
	s.sessionTags[oldSess] = tagNew
	if s.isStaleQuit(peerID, ep1) {
		t.Fatal("valid X_QUIT from current instance tag was falsely ignored")
	}

	// X_QUIT arriving from a stale control endpoint while peer already moved to ep2 -> ignored.
	s.peers[peerID].control = ep2
	if !s.isStaleQuit(peerID, ep1) {
		t.Fatal("X_QUIT from superseded control endpoint was not ignored")
	}

	// A second verified session on the same host may carry the X_QUIT.
	s.sessionTags = make(map[*enetSession][16]byte)
	s.verified = map[netip.AddrPort]string{ep1: peerID}
	if s.isStaleQuit(peerID, ep1) {
		t.Fatal("X_QUIT from a verified same-host session was ignored")
	}

	// A verified session on another IP must not take the contact offline.
	other := netip.MustParseAddrPort("127.0.0.2:9012")
	s.verified[other] = peerID
	if !s.isStaleQuit(peerID, other) {
		t.Fatal("X_QUIT from a verified session on another IP was not ignored")
	}
}
