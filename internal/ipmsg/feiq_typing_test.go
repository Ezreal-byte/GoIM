package ipmsg

import (
	"net"
	"testing"
	"time"
)

func TestFeiQTypingBidirectionalAndSpoofGuard(t *testing.T) {
	service, remote, _ := receiptFixture(t)
	from := remote.LocalAddr().(*net.UDPAddr)

	// Register remote as an online FeiQ peer via FeiQ version header.
	feiqVer := feiqVersionHeader("AABBCCDDEEFF")
	service.handleDatagram(packetStringWithVersion(feiqVer, 10, "feiq-alice", "alice-pc", commandEntry, "Alice\x00Dev\x00"), from)
	feiqID := peerID("alice-pc", "feiq-alice")
	if st := service.peer(feiqID); st == nil || !st.feiq {
		t.Fatalf("expected online FeiQ peer, got %+v", st)
	}

	events := make(chan bool, 4)
	service.cfg.Callbacks.Typing = func(id string, active bool) {
		if id == feiqID {
			events <- active
		}
	}

	// 1. Receiving 0x79 (TypingStart) and 0x7a (TypingStop) from matching FeiQ IP fires callback.
	service.handleDatagram(packetStringWithVersion(feiqVer, 11, "feiq-alice", "alice-pc", commandFeiQTypingStart, ""), from)
	service.handleDatagram(packetStringWithVersion(feiqVer, 12, "feiq-alice", "alice-pc", commandFeiQTypingStop, ""), from)
	select {
	case active := <-events:
		if !active {
			t.Fatal("first typing event = false, want true")
		}
	default:
		t.Fatal("missing TypingStart callback")
	}
	select {
	case active := <-events:
		if active {
			t.Fatal("second typing event = true, want false")
		}
	default:
		t.Fatal("missing TypingStop callback")
	}

	// 2. Spoofed source IP must be ignored.
	spoofAddr := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 99), Port: from.Port}
	service.handleDatagram(packetStringWithVersion(feiqVer, 13, "feiq-alice", "alice-pc", commandFeiQTypingStart, ""), spoofAddr)
	select {
	case got := <-events:
		t.Fatalf("spoofed IP triggered typing callback: %v", got)
	default:
	}

	// 3. SendTyping transmits 0x79 / 0x7a packets to online FeiQ peer.
	_ = remote.SetReadDeadline(time.Now().Add(2 * time.Second))
	// Drain any earlier entry reply first.
	var buf [2048]byte
	drain := func() (packet, bool) {
		_ = remote.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		for {
			n, _, err := remote.ReadFromUDP(buf[:])
			if err != nil {
				return packet{}, false
			}
			p, err := parsePacket(buf[:n])
			if err != nil {
				continue
			}
			if p.baseCommand() == commandFeiQTypingStart || p.baseCommand() == commandFeiQTypingStop {
				return p, true
			}
		}
	}

	if err := service.SendTyping(feiqID, true); err != nil {
		t.Fatalf("SendTyping(true) failed: %v", err)
	}
	p, ok := drain()
	if !ok || p.baseCommand() != commandFeiQTypingStart || !p.isFeiQ() {
		t.Fatalf("expected FeiQ TypingStart packet, got ok=%v pkt=%+v", ok, p)
	}
	if err := service.SendTyping(feiqID, false); err != nil {
		t.Fatalf("SendTyping(false) failed: %v", err)
	}
	p, ok = drain()
	if !ok || p.baseCommand() != commandFeiQTypingStop || !p.isFeiQ() {
		t.Fatalf("expected FeiQ TypingStop packet, got ok=%v pkt=%+v", ok, p)
	}

	// 4. Classic non-FeiQ peer is silently skipped without error.
	service.handleDatagram(packetString(20, "classic-bob", "bob-pc", commandEntry, "Bob"), from)
	classicID := peerID("bob-pc", "classic-bob")
	if err := service.SendTyping(classicID, true); err != nil {
		t.Fatalf("SendTyping on classic peer should no-op, got %v", err)
	}
}
