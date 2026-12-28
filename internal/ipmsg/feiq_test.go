package ipmsg

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestFeiQHeaderFontStatusAndEmoticons(t *testing.T) {
	hdr := parseFeiQHeader("1_lbt6_0#128#35B6E7B15BEE#0#0#0#4001#9")
	if !hdr.IsFeiQ || hdr.MAC != "35B6E7B15BEE" || hdr.Version != "4001" {
		t.Fatalf("unexpected FeiQ header: %+v", hdr)
	}
	if got := stripFeiQFont("你好 /:) 测试{/font;-18 0 0 0 400 0 0 0 134 0 0 2 32 宋体 8404992;}"); got != "你好 /:) 测试" {
		t.Fatalf("stripFeiQFont = %q", got)
	}
	if got := FeiQEmoticonsToUnicode("你好 /:) /:strong /:bye"); got != "你好 😊 👍 👋" {
		t.Fatalf("FeiQEmoticonsToUnicode = %q", got)
	}
	if got := UnicodeToFeiQEmoticons("你好 😊 👍 👋"); got != "你好 /:) /:strong /:bye" {
		t.Fatalf("UnicodeToFeiQEmoticons = %q", got)
	}
	name, group, away, busy := parsePresenceExtra(encodeGBKBestEffort("张三[忙碌]")+"\x00"+encodeGBKBestEffort("研发部")+"\x00", false, true)
	if name != "张三" || group != "研发部" || away || !busy {
		t.Fatalf("busy parsePresenceExtra = %q %q away=%v busy=%v", name, group, away, busy)
	}
	name, group, away, busy = parsePresenceExtra(encodeGBKBestEffort("李四[暂离]")+"\x00"+encodeGBKBestEffort("测试组")+"\x00", false, true)
	if name != "李四" || group != "测试组" || !away || busy {
		t.Fatalf("away parsePresenceExtra = %q %q away=%v busy=%v", name, group, away, busy)
	}
}

func TestFeiQNudgeReleaseFilesAndQunMessage(t *testing.T) {
	remote, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()

	nudges := make(chan string, 2)
	released := make(chan uint64, 2)
	qunCh := make(chan QunMessage, 2)
	msgCh := make(chan string, 4)
	peers := make(chan Peer, 16)

	port := freeIPMSGPort(t)
	svc, err := Start(Config{
		Host: "goim-host", User: "GoIM-test", Name: "小高", Group: "研发部",
		Port: port, BindIP: netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast: true, RequireFiles: true,
		Callbacks: Callbacks{
			Peer: func(p Peer) { peers <- p },
			Message: func(_ string, _ uint64, text string, _ []Attachment) error {
				msgCh <- text
				return nil
			},
			Nudge:        func(peerID string) { nudges <- peerID },
			FileReleased: func(_ string, pkt uint64) { released <- pkt },
			QunMessage:   func(m QunMessage) { qunCh <- m },
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	svcAddr := net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port)))
	feiqHdr := "1_lbt6_0#128#AABBCCDDEEFF#0#0#0#4001#9"
	sendRaw := func(pkt string) {
		t.Helper()
		if _, err := remote.WriteToUDP([]byte(pkt), svcAddr); err != nil {
			t.Fatal(err)
		}
	}
	readPkt := func() packet {
		t.Helper()
		_ = remote.SetReadDeadline(time.Now().Add(2 * time.Second))
		var buf [8192]byte
		n, _, err := remote.ReadFromUDP(buf[:])
		if err != nil {
			t.Fatal(err)
		}
		p, err := parsePacket(buf[:n])
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 1) FeiQ peer announces presence with group.
	sendRaw(feiqHdr + ":100:feiquser:feiqhost:6291457:" + encodeGBKBestEffort("飞秋同事") + "\x00" + encodeGBKBestEffort("产品部") + "\x00")
	p := <-peers
	if !p.FeiQ || p.Name != "飞秋同事" || p.Group != "产品部" || p.MAC != "AABBCCDDEEFF" || p.ClientVersion != "4001" {
		t.Fatalf("discovered FeiQ peer = %+v", p)
	}
	ans := readPkt()
	if !ans.isFeiQ() || ans.baseCommand() != commandAnswer || !ans.has(optionFile) {
		t.Fatalf("expected FeiQ ANSENTRY reply, got %+v", ans)
	}

	// 2) FeiQ sends styled text with emoticon.
	sendRaw(feiqHdr + ":101:feiquser:feiqhost:288:" + encodeGBKBestEffort("收到 /:) 测试{/font;-18 0 0 宋体 8404992;}") + "\x00\x00")
	if got := <-msgCh; got != "收到 😊 测试" {
		t.Fatalf("received text = %q", got)
	}
	receipt := readPkt()
	if receipt.baseCommand() != commandReceived || receipt.Extra != "101" {
		t.Fatalf("expected RECVMSG 101, got %+v", receipt)
	}

	// 3) Bidirectional window nudge (209 / 210).
	sendRaw(feiqHdr + ":102:feiquser:feiqhost:209:\x00")
	if gotPeer := <-nudges; gotPeer != p.ID {
		t.Fatalf("nudge peer = %q, want %q", gotPeer, p.ID)
	}
	if ack := readPkt(); ack.baseCommand() != commandFeiQAnsKnock {
		t.Fatalf("expected knock ack 210, got %+v", ack)
	}
	if err := svc.SendNudge(p.ID); err != nil {
		t.Fatal(err)
	}
	if knock := readPkt(); !knock.isFeiQ() || knock.baseCommand() != commandFeiQKnock {
		t.Fatalf("expected outgoing knock 209, got %+v", knock)
	}

	// 4) Bidirectional RELEASEFILES (97).
	tmp := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(tmp, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(tmp)
	if err := svc.RememberFile(p.ID, FileOffer{Packet: 777, ID: 0, TransferID: "tx-1", Path: tmp, Name: "sample.txt", Size: 5, Source: info}); err != nil {
		t.Fatal(err)
	}
	sendRaw(feiqHdr + ":103:feiquser:feiqhost:97:777\x00")
	if pktNum := <-released; pktNum != 777 {
		t.Fatalf("released packet = %d, want 777", pktNum)
	}
	if err := svc.ReleaseFiles(p.ID, 888); err != nil {
		t.Fatal(err)
	}
	if rel := readPkt(); rel.baseCommand() != commandReleaseFiles || rel.Extra != "888" {
		t.Fatalf("expected outgoing RELEASEFILES 888, got %+v", rel)
	}

	// 5) Basic QUNMSGMARK group message receive & send.
	sendRaw(feiqHdr + ":104:feiquser:feiqhost:616:" + encodeGBKBestEffort("QUNMSGMARK#1a2b3c4d#群聊测试 /:) {/font;-18 宋体;}") + "\x00")
	qm := <-qunCh
	if qm.QunID != "1a2b3c4d" || qm.SenderPeerID != p.ID || strings.TrimSpace(qm.Text) != "群聊测试 😊" {
		t.Fatalf("received qun msg = %+v", qm)
	}
	if err := svc.SendQunMessage([]string{p.ID}, "1a2b3c4d", "回复群消息 👍"); err != nil {
		t.Fatal(err)
	}
	outQun := readPkt()
	decodedQun, _ := decodeMessage(outQun.Extra, false)
	if outQun.Command != commandFeiQQunMsg || decodedQun != "QUNMSGMARK#1a2b3c4d#回复群消息 /:strong" {
		t.Fatalf("outgoing qun packet = %+v decoded=%q", outQun, decodedQun)
	}
	// Qun message carrying both low-word optionSendCheck (0x100) and high-word optionUTF8 (0x800000).
	cmdWithFlags := commandFeiQQunMsg | optionSendCheck | optionUTF8
	sendRaw(fmt.Sprintf("%s:105:feiquser:feiqhost:%d:QUNMSGMARK#1a2b3c4d#带标志群消息\x00", feiqHdr, cmdWithFlags))
	qm2 := <-qunCh
	if qm2.QunID != "1a2b3c4d" || qm2.Text != "带标志群消息" {
		t.Fatalf("flagged qun msg = %+v", qm2)
	}
	if ack := readPkt(); ack.baseCommand() != commandReceived || ack.Extra != "105" {
		t.Fatalf("expected ANS_MSG receipt for flagged qun msg, got %+v", ack)
	}
	// Windows FeiQ CRLF / bare CR / RichEdit soft-break VT (\v) / FF (\f) / NEL must normalize to LF.
	sendRaw(feiqHdr + ":106:feiquser:feiqhost:288:" + encodeGBKBestEffort("123123\r\n第二行\r第三行\v\f\v{/font;-18 宋体;}") + "\x00")
	if got := <-msgCh; got != "123123\n第二行\n第三行\n\n\n" {
		t.Fatalf("normalized multiline msg = %q, want %q", got, "123123\n第二行\n第三行\n\n\n")
	}
	if got := normalizeLegacyLineEndings("a\fb\u0085c\u2028d\u2029e"); got != "a\nb\nc\nd\ne" {
		t.Fatalf("normalizeLegacyLineEndings = %q", got)
	}
}

func TestFeiQDirectoryTransferRoundTrip(t *testing.T) {
	srcRoot := filepath.Join(t.TempDir(), "项目交接目录")
	if err := os.MkdirAll(filepath.Join(srcRoot, "子目录", "空目录"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcRoot, "说明.txt"), []byte("顶层文件内容"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcRoot, "子目录", "数据.bin"), []byte("nested payload 12345"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcRoot, "子目录", "empty.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	snap, err := InspectDirectory(srcRoot)
	if err != nil {
		t.Fatal(err)
	}

	senderPort := freeIPMSGPort(t)
	receiverPort := freeIPMSGPort(t)

	offers := make(chan struct {
		peer   string
		packet uint64
		files  []Attachment
	}, 1)

	sender, err := Start(Config{
		Host: "sender-host", User: "sender", Name: "发送方",
		Port: senderPort, BindIP: netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast: true, RequireFiles: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()

	receiver, err := Start(Config{
		Host: "receiver-host", User: "receiver", Name: "接收方",
		Port: receiverPort, BindIP: netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast: true, RequireFiles: true,
		Callbacks: Callbacks{
			Message: func(peerID string, packetNumber uint64, _ string, files []Attachment) error {
				if len(files) > 0 {
					offers <- struct {
						peer   string
						packet uint64
						files  []Attachment
					}{peerID, packetNumber, files}
				}
				return nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// Register each side as a FeiQ peer (two GoIM services intentionally ignore each other's GOIM:1 marker).
	senderAddr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: senderPort}
	receiverAddr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: receiverPort}
	sender.handleDatagram([]byte("1_lbt6_0#128#223344556677#0#0#0#4001#9:1:receiver:receiver-host:6291457:Receiver\x00\x00"), receiverAddr)
	receiver.handleDatagram([]byte("1_lbt6_0#128#112233445566#0#0#0#4001#9:2:sender:sender-host:6291457:Sender\x00\x00"), senderAddr)
	peerOnSenderID := peerID("receiver-host", "receiver")
	srcInfo, _ := os.Stat(srcRoot)
	if err := sender.SendDirOffer(ctx, peerOnSenderID, FileOffer{
		Packet: 5001, ID: 0, TransferID: "dir-tx-1",
		Name: snap.Name, Path: snap.Path, Size: snap.Size, Source: srcInfo, Digest: snap.Stamp,
	}, ""); err != nil {
		t.Fatal(err)
	}

	offer := <-offers
	if len(offer.files) != 1 || !offer.files[0].IsDir() || offer.files[0].Name != "项目交接目录" {
		t.Fatalf("unexpected folder offer: %+v", offer.files)
	}

	destRoot := filepath.Join(t.TempDir(), "received-folder")
	gotBytes, gotFiles, err := receiver.DownloadDirectory(ctx, offer.peer, offer.packet, offer.files[0].ID, destRoot, nil)
	if err != nil {
		t.Fatalf("DownloadDirectory failed: %v", err)
	}
	if gotBytes != snap.Size || gotFiles != 3 {
		t.Fatalf("downloaded %d bytes / %d files, want %d / 3", gotBytes, gotFiles, snap.Size)
	}
	if b, err := os.ReadFile(filepath.Join(destRoot, "说明.txt")); err != nil || string(b) != "顶层文件内容" {
		t.Fatalf("top file = %q, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(destRoot, "子目录", "数据.bin")); err != nil || string(b) != "nested payload 12345" {
		t.Fatalf("nested file = %q, %v", b, err)
	}
	if st, err := os.Stat(filepath.Join(destRoot, "子目录", "空目录")); err != nil || !st.IsDir() {
		t.Fatalf("empty subdir missing: %v", err)
	}
	if st, err := os.Stat(filepath.Join(destRoot, "子目录", "empty.txt")); err != nil || st.Size() != 0 {
		t.Fatalf("empty file = %v", err)
	}
}

func TestFeiQInlineImageRoundTripAndLZW(t *testing.T) {
	// Create a 16x12 PNG and round-trip through DIB encoding & 0x2000C0 chunk reassembly.
	srcImg := image.NewNRGBA(image.Rect(0, 0, 16, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 16; x++ {
			srcImg.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 15), G: uint8(y * 20), B: 180, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, srcImg); err != nil {
		t.Fatal(err)
	}

	remote, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()

	receivedImg := make(chan InlineImage, 1)
	peers := make(chan Peer, 2)
	port := freeIPMSGPort(t)
	svc, err := Start(Config{
		Host: "goim-host", User: "GoIM-img", Name: "图图",
		Port: port, BindIP: netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast: true, RequireFiles: true,
		Callbacks: Callbacks{
			Peer:        func(p Peer) { peers <- p },
			InlineImage: func(img InlineImage) { receivedImg <- img },
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	svcAddr := net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port)))
	feiqHdr := "1_lbt6_0#128#112233445566#0#0#0#4001#9"
	_, _ = remote.WriteToUDP([]byte(feiqHdr+":10:fuser:fhost:6291457:FeiQ\x00\x00"), svcAddr)
	p := <-peers
	// Drain ANSENTRY
	var drain [2048]byte
	_ = remote.SetReadDeadline(time.Now().Add(time.Second))
	_, _, _ = remote.ReadFromUDP(drain[:])

	// 1) FeiQ -> GoIM multi-chunk DIB
	dib, err := encodeImageToFeiQDIB(pngBuf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	totalChunks := (len(dib) + 255) / 256
	for i := 0; i < totalChunks; i++ {
		off := i * 256
		end := min(off+256, len(dib))
		chunk := dib[off:end]
		meta := fmt.Sprintf("abcd1234|%d|%d|%d|%d|%d|1|0|0|00000000#\x00", len(dib), off, totalChunks, i+1, len(chunk))
		pkt := packetBytesWithVersion(feiqHdr, uint64(20+i), "fuser", "fhost", commandFeiQImage|optionFile, append([]byte(meta), chunk...))
		if _, err := remote.WriteToUDP(pkt, svcAddr); err != nil {
			t.Fatal(err)
		}
	}
	gotImg := <-receivedImg
	if gotImg.PeerID != p.ID || gotImg.ImageID != "abcd1234" || gotImg.MIME != "image/png" {
		t.Fatalf("unexpected inline image: peer=%q id=%q mime=%q", gotImg.PeerID, gotImg.ImageID, gotImg.MIME)
	}
	decoded, err := png.Decode(bytes.NewReader(gotImg.Data))
	if err != nil || decoded.Bounds().Dx() != 16 || decoded.Bounds().Dy() != 12 {
		t.Fatalf("decoded image bounds=%v err=%v", decoded.Bounds(), err)
	}

	// 2) Verify LZW! header validation & CRC check.
	badLZW := make([]byte, 20)
	copy(badLZW[:4], "LZW!")
	binary.LittleEndian.PutUint32(badLZW[4:8], 4)
	binary.LittleEndian.PutUint32(badLZW[8:12], crc32.ChecksumIEEE([]byte("xxxx")))
	if _, err := decompressFeiQLZW(badLZW); err == nil {
		t.Fatal("accepted corrupt LZW payload")
	}
}

func TestCrossSubnetKeepaliveSendsUnicastToProbedPeer(t *testing.T) {
	remote, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	port := freeIPMSGPort(t)
	svc, err := Start(Config{
		Host: "goim-host", User: "goim", Name: "跨网段",
		Port: port, BindIP: netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast: true, RequireFiles: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := svc.Probe(ctx, remote.LocalAddr().(*net.UDPAddr).AddrPort())
		done <- err
	}()
	var buf [4096]byte
	_ = remote.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, from, err := remote.ReadFromUDP(buf[:])
	if err != nil {
		t.Fatal(err)
	}
	gbkName, _ := simplifiedchinese.GBK.NewEncoder().String("远端飞秋")
	_, _ = remote.WriteToUDP([]byte("1_lbt6_0#128#001122334455#0#0#0#4001#9:1:u:h:3:"+gbkName+"\x00\x00"), from)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// Drain ANSENTRY
	_, _, _ = remote.ReadFromUDP(buf[:])
	// Trigger cross-subnet keepalive directly.
	svc.keepaliveCrossSubnetPeers()
	_ = remote.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err := remote.ReadFromUDP(buf[:])
	if err != nil {
		t.Fatalf("expected unicast keepalive to probed cross-subnet peer: %v", err)
	}
	pkt, err := parsePacket(buf[:n])
	if err != nil || !pkt.isFeiQ() || pkt.baseCommand() != commandEntry {
		t.Fatalf("unexpected keepalive packet: %+v, %v", pkt, err)
	}
}

func TestProbeUnicastMarksRemoteForCrossSubnetKeepalive(t *testing.T) {
	remote, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	port := freeIPMSGPort(t)
	online := make(chan Peer, 4)
	svc, err := Start(Config{
		Host: "goim-host", User: "goim", Name: "网段扫描保活",
		Port: port, BindIP: netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast: true, RequireFiles: true,
		Callbacks: Callbacks{Peer: func(p Peer) {
			if p.Online {
				select {
				case online <- p:
				default:
				}
			}
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Subnet scanner calls fire-and-forget ProbeUnicast (not blocking Probe).
	svc.ProbeUnicast(remote.LocalAddr().(*net.UDPAddr).AddrPort(), true)
	var buf [4096]byte
	_ = remote.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, from, err := remote.ReadFromUDP(buf[:])
	if err != nil {
		t.Fatalf("remote never received ProbeUnicast: %v", err)
	}
	gbkName, _ := simplifiedchinese.GBK.NewEncoder().String("远端扫描飞秋")
	_, _ = remote.WriteToUDP([]byte("1_lbt6_0#128#AABBCCDDEEFF#0#0#0#4001#9:2:u2:h2:3:"+gbkName+"\x00\x00"), from)
	select {
	case p := <-online:
		if !p.FeiQ || p.Name != "远端扫描飞秋" {
			t.Fatalf("unexpected peer: %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for peer online callback")
	}
	// Drain optional follow-up packet before checking keepalive.
	_ = remote.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	for {
		if _, _, err := remote.ReadFromUDP(buf[:]); err != nil {
			break
		}
	}
	svc.keepaliveCrossSubnetPeers()
	_ = remote.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err := remote.ReadFromUDP(buf[:])
	if err != nil {
		t.Fatalf("expected unicast keepalive after ProbeUnicast discovery: %v", err)
	}
	pkt, err := parsePacket(buf[:n])
	if err != nil || !pkt.isFeiQ() || pkt.baseCommand() != commandEntry {
		t.Fatalf("unexpected keepalive packet: %+v, %v", pkt, err)
	}
}

func TestProbeUnicastLocalSubnetDoesNotLatchCrossSubnetKeepalive(t *testing.T) {
	port := freeIPMSGPort(t)
	svc, err := Start(Config{
		Host: "goim-host", User: "goim", Name: "同网段不误标",
		Port: port, BindIP: netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast: false, RequireFiles: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Seed localSubnets with 10.10.0.0/24 so we can deterministically verify
	// local-LAN vs cross-subnet classification without touching host NICs.
	svc.mu.Lock()
	svc.localSubnets = []netip.Prefix{netip.MustParsePrefix("10.10.0.0/24")}
	svc.localSubnetsAt = time.Now()
	svc.recentUnicastProbes = map[netip.Addr]time.Time{
		netip.MustParseAddr("10.10.0.55"): time.Now(),
		netip.MustParseAddr("10.20.0.55"): time.Now(),
	}
	svc.mu.Unlock()

	gbkName, _ := simplifiedchinese.GBK.NewEncoder().String("同事")
	localPkt := []byte("1_lbt6_0#128#AABBCCDDEEFF#0#0#0#4001#9:10:u_local:h_local:3:" + gbkName + "\x00\x00")
	remotePkt := []byte("1_lbt6_0#128#AABBCCDDEEFF#0#0#0#4001#9:11:u_remote:h_remote:3:" + gbkName + "\x00\x00")

	svc.handleDatagram(localPkt, &net.UDPAddr{IP: net.IPv4(10, 10, 0, 55), Port: port})
	svc.handleDatagram(remotePkt, &net.UDPAddr{IP: net.IPv4(10, 20, 0, 55), Port: port})

	svc.mu.Lock()
	localState := svc.peers[peerID("h_local", "u_local")]
	remoteState := svc.peers[peerID("h_remote", "u_remote")]
	svc.mu.Unlock()

	if localState == nil || remoteState == nil {
		t.Fatalf("expected both peers recorded: local=%v remote=%v", localState, remoteState)
	}
	if localState.probed {
		t.Fatal("local-subnet peer was wrongly latched as probed for cross-subnet keepalive")
	}
	if !remoteState.probed {
		t.Fatal("cross-subnet peer should be marked probed for unicast keepalive")
	}
}

func TestManualProbeOnLocalSubnetRetainsUnicastKeepaliveAndReplacesAddressOwner(t *testing.T) {
	remote, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	remoteAddr := remote.LocalAddr().(*net.UDPAddr).AddrPort()

	port := freeIPMSGPort(t)
	offlineCh := make(chan Peer, 4)
	svc, err := Start(Config{
		Host: "goim-host", User: "goim", Name: "手动连接保活",
		Port: port, BindIP: netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast: false, RequireFiles: true,
		Callbacks: Callbacks{Peer: func(p Peer) {
			if !p.Online {
				offlineCh <- p
			}
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Pretend 127.0.0.0/8 is a local broadcast CIDR to verify manualProbed still
	// keeps unicast keepalive even when the peer falls inside a local subnet.
	svc.mu.Lock()
	svc.localSubnets = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	svc.localSubnetsAt = time.Now()
	svc.probes[remoteAddr] = []chan Peer{make(chan Peer, 1)}
	svc.mu.Unlock()

	gbkName, _ := simplifiedchinese.GBK.NewEncoder().String("同网段手动飞秋")
	pkt1 := []byte("1_lbt6_0#128#AABBCCDDEEFF#0#0#0#4001#9:20:u_manual:h_manual:3:" + gbkName + "\x00\x00")
	svc.handleDatagram(pkt1, net.UDPAddrFromAddrPort(remoteAddr))

	// Drain initial answer packet if any.
	var buf [4096]byte
	_ = remote.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	for {
		if _, _, err := remote.ReadFromUDP(buf[:]); err != nil {
			break
		}
	}

	svc.keepaliveCrossSubnetPeers()
	_ = remote.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err := remote.ReadFromUDP(buf[:])
	if err != nil {
		t.Fatalf("manual-probed peer on local subnet did not receive unicast keepalive: %v", err)
	}
	parsed, err := parsePacket(buf[:n])
	if err != nil || !parsed.isFeiQ() || parsed.baseCommand() != commandEntry {
		t.Fatalf("unexpected keepalive packet: %+v, %v", parsed, err)
	}

	// Verify O(1) byAddr index takes the previous peer at the same address offline
	// when a different login identity announces from the same IP:port.
	pkt2 := []byte("1_lbt6_0#128#AABBCCDDEEFF#0#0#0#4001#9:21:u_replacement:h_manual:3:" + gbkName + "\x00\x00")
	svc.handleDatagram(pkt2, net.UDPAddrFromAddrPort(remoteAddr))
	select {
	case old := <-offlineCh:
		if old.ID != peerID("h_manual", "u_manual") {
			t.Fatalf("unexpected offline peer ID = %q", old.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("expected previous peer sharing the same address to be marked offline via byAddr")
	}
}

func TestSelectiveAnnounceAndKeepaliveSkipRecentAndDeduplicate(t *testing.T) {
	staleRemote, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer staleRemote.Close()
	freshRemote, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer freshRemote.Close()

	port := freeIPMSGPort(t)
	svc, err := Start(Config{
		Host: "goim-host", User: "goim", Name: "混合限速去重",
		Port: port, BindIP: netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast: true, RequireFiles: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Seed 35 online peers (>32) plus 1 native peer so selective=true triggers.
	now := time.Now()
	svc.mu.Lock()
	svc.nativePeers = map[netip.Addr]bool{netip.MustParseAddr("10.99.0.1"): true}
	for i := range 33 {
		id := fmt.Sprintf("bg-%d", i)
		svc.peers[id] = &peerState{
			peer: Peer{ID: id, Name: id, Online: true, FeiQ: true},
			addr: &net.UDPAddr{IP: net.IPv4(10, 99, 1, byte(i+1)), Port: port},
			seen: now,
			feiq: true,
		}
	}
	svc.peers["stale-peer"] = &peerState{
		peer:         Peer{ID: "stale-peer", Name: "stale", Online: true, FeiQ: true},
		addr:         staleRemote.LocalAddr().(*net.UDPAddr),
		seen:         now.Add(-60 * time.Second),
		feiq:         true,
		manualProbed: true,
	}
	svc.peers["fresh-peer"] = &peerState{
		peer:         Peer{ID: "fresh-peer", Name: "fresh", Online: true, FeiQ: true},
		addr:         freshRemote.LocalAddr().(*net.UDPAddr),
		seen:         now.Add(-5 * time.Second),
		feiq:         true,
		manualProbed: true,
	}
	svc.mu.Unlock()

	// Heartbeat runs announce(commandEntry) followed immediately by keepaliveCrossSubnetPeers().
	svc.announce(commandEntry)
	svc.keepaliveCrossSubnetPeers()

	var buf [4096]byte
	// Stale peer must receive exactly 1 packet (not 2 back-to-back).
	_ = staleRemote.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	if _, _, err := staleRemote.ReadFromUDP(buf[:]); err != nil {
		t.Fatalf("stale peer expected 1 keepalive packet, got err: %v", err)
	}
	_ = staleRemote.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	if _, _, err := staleRemote.ReadFromUDP(buf[:]); err == nil {
		t.Fatal("stale peer received duplicate keepalive packet from announce + keepalive")
	}

	// Fresh peer (<45s seen with >32 online peers) must be skipped by both.
	_ = freshRemote.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	if _, _, err := freshRemote.ReadFromUDP(buf[:]); err == nil {
		t.Fatal("recently active peer should have been skipped during selective heartbeat")
	}
}
