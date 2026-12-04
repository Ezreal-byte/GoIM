package ipmsg

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"
)

func presenceSocket(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func readPresencePacket(t *testing.T, c *net.UDPConn) packet {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	var data [4096]byte
	n, _, err := c.ReadFromUDP(data[:])
	if err != nil {
		t.Fatal(err)
	}
	p, err := parsePacket(data[:n])
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func nativePresenceService(t *testing.T) *Service {
	t.Helper()
	s, err := Start(Config{Host: "goim", User: "goim-login", Name: "GoIM", Port: freeIPMSGPort(t),
		BindIP: netip.MustParseAddr("127.0.0.1"), DisableBroadcast: true, RequireFiles: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestNativeHandshakeWithdrawsOnlyNeiwangtongPresence(t *testing.T) {
	s := nativePresenceService(t)
	native, classic := presenceSocket(t), presenceSocket(t)
	entry := func(c *net.UDPConn, version, user string) {
		t.Helper()
		s.handleDatagram(fmt.Appendf(nil, "%s:1:%s:host:1:Nickname", version, user), c.LocalAddr().(*net.UDPAddr))
	}
	for _, c := range []*net.UDPConn{native, classic} {
		version, user := "1@shiyeline", "native"
		if c == classic {
			version, user = "1_lbt6_0#fixture", "classic"
		}
		entry(c, version, user)
		if p := readPresencePacket(t, c); p.baseCommand() != commandAnswer {
			t.Fatalf("initial presence: %+v", p)
		}
	}
	s.SetNativePeers([]netip.Addr{netip.MustParseAddr("127.0.0.1")})
	if p := readPresencePacket(t, native); p.baseCommand() != commandExit {
		t.Fatalf("native alias was not withdrawn: %+v", p)
	}
	if _, err := s.Probe(t.Context(), native.LocalAddr().(*net.UDPAddr).AddrPort()); !errors.Is(err, ErrNativePreferred) {
		t.Fatalf("known native endpoint was probed again: %v", err)
	}
	for _, command := range []uint32{commandEntry, commandAbsence} {
		p, err := parsePacket(s.discoveryPacket(s.profile.Load(), command))
		if err != nil || p.Command != commandGetInfo || p.Extra != "" {
			t.Fatalf("broadcast would register a legacy login: %+v %v", p, err)
		}
	}
	s.announce(commandEntry)
	if p := readPresencePacket(t, classic); p.baseCommand() != commandEntry {
		t.Fatalf("cohosted FeiQ lost its heartbeat: %+v", p)
	}
	s.UpdateProfile("Renamed", false, true)
	if p := readPresencePacket(t, classic); p.baseCommand() != commandAbsence {
		t.Fatalf("cohosted FeiQ lost profile updates: %+v", p)
	}
	native.SetReadDeadline(time.Now().Add(60 * time.Millisecond))
	var data [4096]byte
	if _, _, err := native.ReadFromUDP(data[:]); err == nil {
		t.Fatal("native peer received a later legacy presence")
	}
	entry(native, "1@shiyeline", "native")
	if p := readPresencePacket(t, native); p.baseCommand() != commandExit {
		t.Fatalf("native peer reconnected over IPMSG: %+v", p)
	}
	// A reply to an older broadcast may arrive after the native handshake.
	s.handleDatagram([]byte("1@shiyeline:2:native:host:3:Nickname"), native.LocalAddr().(*net.UDPAddr))
	if p := readPresencePacket(t, native); p.baseCommand() != commandExit {
		t.Fatalf("late discovery reply recreated the native alias: %+v", p)
	}
	if err := s.SendText(peerID("host", "classic"), "coexist"); err != nil {
		t.Fatal(err)
	}
	if p := readPresencePacket(t, classic); p.baseCommand() != commandSend {
		t.Fatalf("classic messages stopped: %+v", p)
	}
	if s.peer(peerID("host", "native")) == nil {
		t.Fatal("native preference discarded the old wire route")
	}
	s.SetNativePeers(nil)
	entry(native, "1@shiyeline", "native")
	if p := readPresencePacket(t, native); p.baseCommand() != commandAnswer {
		t.Fatalf("native disconnect did not restore fallback: %+v", p)
	}
	if p, _ := parsePacket(s.discoveryPacket(s.profile.Load(), commandEntry)); p.baseCommand() != commandEntry {
		t.Fatal("broadcast discovery remained suppressed")
	}
}

func TestProbeSelectsNativeWithoutBlockingCohostedIPMSG(t *testing.T) {
	s := nativePresenceService(t)
	s.SetNativePeers([]netip.Addr{netip.MustParseAddr("127.0.0.1")})
	for _, native := range []bool{true, false} {
		c := presenceSocket(t)
		type result struct {
			peer Peer
			err  error
		}
		ch := make(chan result, 1)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		go func() { p, err := s.Probe(ctx, c.LocalAddr().(*net.UDPAddr).AddrPort()); ch <- result{p, err} }()
		if p := readPresencePacket(t, c); p.Command != commandGetInfo {
			t.Fatalf("probe advertised before identifying the client: %+v", p)
		}
		header, user := "1_lbt6_0#fixture", "classic"
		if native {
			header, user = "1@shiyeline", "native"
		}
		s.handleDatagram(fmt.Appendf(nil, "%s:2:%s:host:65:Version", header, user), c.LocalAddr().(*net.UDPAddr))
		p := readPresencePacket(t, c)
		if native {
			if p.baseCommand() != commandExit {
				t.Fatalf("probe recreated the native alias: %+v", p)
			}
		} else {
			if p.baseCommand() != commandEntry {
				t.Fatalf("ordinary IPMSG discovery stopped: %+v", p)
			}
			s.handleDatagram(fmt.Appendf(nil, "%s:3:%s:host:3:Classic", header, user), c.LocalAddr().(*net.UDPAddr))
			if p := readPresencePacket(t, c); p.baseCommand() != commandAnswer {
				t.Fatalf("file capabilities were not negotiated: %+v", p)
			}
		}
		r := <-ch
		cancel()
		if native && !errors.Is(r.err, ErrNativePreferred) || !native && (r.err != nil || r.peer.Neiwangtong) {
			t.Fatalf("probe selection: %+v", r)
		}
	}
}
