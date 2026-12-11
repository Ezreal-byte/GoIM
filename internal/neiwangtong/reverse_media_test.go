package neiwangtong

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

func makeTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 0x33, G: 0x77, B: 0xcc, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeReverseBindingFrame(w io.Writer, token uint64) error {
	frame := make([]byte, nativeReverseFileFrame)
	binary.BigEndian.PutUint32(frame[0:4], nativeReverseFileFrame)
	binary.BigEndian.PutUint32(frame[4:8], 1)
	binary.BigEndian.PutUint32(frame[8:12], nativeReverseFileCommand)
	binary.BigEndian.PutUint64(frame[52:60], token)
	_, err := w.Write(frame)
	return err
}

func serveStockReverseMedia(t *testing.T, target netip.AddrPort, token uint64, wantSelector uint32, payload []byte, pushAfterConfirm bool) error {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", target.String(), 3*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	// Stock 3.4.3055 waits for the receiver's 500-byte type=1 query before flushing type=100.
	openFrame, err := readNativeTCPFrame(conn, 1024)
	if err != nil {
		return err
	}
	if len(openFrame) != 500 || binary.BigEndian.Uint32(openFrame[8:12]) != 1 {
		return errors.New("expected 500-byte type=1 frame first")
	}
	if got := binary.BigEndian.Uint32(openFrame[56:60]); got != wantSelector {
		return errors.New("unexpected selector in type=1 frame")
	}
	if err := writeReverseBindingFrame(conn, token); err != nil {
		return err
	}
	if err := writeTransferConfirmation(conn, uint64(wantSelector), int64(len(payload)), time.Now()); err != nil {
		return err
	}
	if !pushAfterConfirm {
		req, err := readNativeTCPFrame(conn, 1024)
		if err != nil {
			return err
		}
		if len(req) != 108 || binary.BigEndian.Uint32(req[8:12]) != 3 || binary.BigEndian.Uint32(req[56:60]) != wantSelector {
			return errors.New("expected 108-byte type=3 frame")
		}
	}
	frame := make([]byte, nativeFileHeader+len(payload))
	encodeFileHeader(frame, wantSelector, int64(len(payload)), 0, uint32(len(payload)))
	copy(frame[nativeFileHeader:], payload)
	_, err = conn.Write(frame)
	return err
}

func closedTCPPort(t *testing.T) uint16 {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := uint16(l.Addr().(*net.TCPAddr).Port)
	_ = l.Close()
	return port
}

func startPeerPairWithBlockedSenderTCP(t *testing.T, callbacks Callbacks, onReverseReq func(remote, reverseTarget netip.AddrPort, token uint64)) (*Service, *ENetTransport, string) {
	t.Helper()
	receiver, err := Start(Config{
		ID:               [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 1},
		Name:             "Receiver",
		BindIP:           loopback,
		DiscoveryPort:    freePort(t, "udp"),
		ControlPort:      freePort(t, "udp"),
		TransferPort:     freePort(t, "tcp"),
		DisableBroadcast: true,
		Callbacks:        callbacks,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = receiver.Close() })

	reverseTarget := netip.AddrPortFrom(loopback, uint16(receiver.transfer.ReversePort()))
	senderPort := freePort(t, "udp")
	var senderENet *ENetTransport
	senderENet, err = newENetTransport(loopback, senderPort, func(remote netip.AddrPort, kind uint32, plain []byte) {
		if kind == CmdFileReverseReq {
			token, err := ParseReverseFileReq(plain)
			if err == nil && onReverseReq != nil {
				go onReverseReq(remote, reverseTarget, token)
			}
		}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	go senderENet.readLoop()
	t.Cleanup(func() { _ = senderENet.Close() })

	senderID := [16]byte{9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 2}
	peerID := keyForDiscovery(senderID)
	senderControl := netip.AddrPortFrom(loopback, uint16(senderPort))
	blockedTCP := netip.AddrPortFrom(loopback, uint16(freePort(t, "tcp")))

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := senderENet.Connect(ctx, netip.AddrPortFrom(loopback, uint16(receiver.cfg.ControlPort))); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !receiver.enet.connected(senderControl) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for receiver ENet session activation")
		}
		time.Sleep(5 * time.Millisecond)
	}
	receiver.mu.Lock()
	receiver.peers[peerID] = &nativePeer{
		peer:           Peer{ID: peerID, Name: "StockSender", Online: true},
		control:        senderControl,
		tcp:            blockedTCP,
		avatar:         wireAvatar{ID: avatarSelector, Hash: "abc"},
		avatarRevision: 1,
	}
	receiver.byControl[senderControl] = peerID
	receiver.mu.Unlock()

	return receiver, senderENet, peerID
}

func TestFetchChatImageFallsBackToReverse1019WithWrongTokenAndRetry(t *testing.T) {
	payload := makeTestPNG(t)
	digest := md5.Sum(payload)
	const selector uint32 = 24001

	var reqCount atomic.Int32
	receiver, _, peerID := startPeerPairWithBlockedSenderTCP(t, Callbacks{}, func(_, reverseTarget netip.AddrPort, token uint64) {
		attempt := reqCount.Add(1)
		if attempt == 1 {
			// First attempt: simulate premature disconnect before binding (stock still preparing image).
			if conn, err := net.DialTimeout("tcp4", reverseTarget.String(), 2*time.Second); err == nil {
				_, _ = readNativeTCPFrame(conn, 1024)
				_ = conn.Close()
			}
			return
		}
		// Second attempt: first send a stale connection with wrong token, then the real matching token.
		go func() {
			if conn, err := net.DialTimeout("tcp4", reverseTarget.String(), 2*time.Second); err == nil {
				_, _ = readNativeTCPFrame(conn, 1024)
				_ = writeReverseBindingFrame(conn, token^0xff)
				_ = conn.Close()
			}
			time.Sleep(40 * time.Millisecond)
			_ = serveStockReverseMedia(t, reverseTarget, token, selector, payload, false)
		}()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	got, err := receiver.FetchChatImage(ctx, peerID, ChatImageRef{Selector: selector, Digest: digest})
	if err != nil {
		t.Fatalf("FetchChatImage via 1019 reverse failed: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("received %d bytes, want %d", len(got), len(payload))
	}
	if reqCount.Load() != 2 {
		t.Fatalf("1019 reverse request count = %d, want 2 (1 premature-close retry)", reqCount.Load())
	}
}

func TestFetchChatImageReverseRejectsDigestMismatch(t *testing.T) {
	payload := makeTestPNG(t)
	badDigest := md5.Sum([]byte("different-bytes"))
	const selector uint32 = 24002

	receiver, _, peerID := startPeerPairWithBlockedSenderTCP(t, Callbacks{}, func(_, reverseTarget netip.AddrPort, token uint64) {
		_ = serveStockReverseMedia(t, reverseTarget, token, selector, payload, false)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := receiver.FetchChatImage(ctx, peerID, ChatImageRef{Selector: selector, Digest: badDigest}); err == nil {
		t.Fatal("expected MD5 digest mismatch error on reverse image fetch")
	}
}

func TestFetchAvatarFallsBackToReverse1019(t *testing.T) {
	avatarBytes := makeTestPNG(t)
	gotAvatar := make(chan []byte, 1)

	receiver, _, peerID := startPeerPairWithBlockedSenderTCP(t, Callbacks{
		AvatarUpdated: func(_ string, _ uint64, png []byte) {
			gotAvatar <- png
		},
	}, func(_, reverseTarget netip.AddrPort, token uint64) {
		_ = serveStockReverseMedia(t, reverseTarget, token, avatarSelector, avatarBytes, true)
	})

	if err := receiver.FetchAvatar(peerID); err != nil {
		t.Fatalf("FetchAvatar: %v", err)
	}
	select {
	case got := <-gotAvatar:
		if !bytes.Equal(got, avatarBytes) {
			t.Fatalf("reverse avatar bytes mismatch: got %d, want %d", len(got), len(avatarBytes))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for reverse avatar callback")
	}
}
