package core

import (
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

func TestCrossSubnetPersistedNeiwangtongPeerReprobedOnRestart(t *testing.T) {
	dataDir := t.TempDir()
	localPort := freeCompatibilityPort(t)

	// Start a spy UDP socket acting as the remote cross-subnet Neiwangtong
	// peer's discovery port (simulating 10.x.B.y:9011 unreachable by broadcast).
	spy, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer spy.Close()
	remoteDiscPort := uint16(spy.LocalAddr().(*net.UDPAddr).Port)

	// Session 1: persist a cross-subnet Neiwangtong peer (as if previously
	// added via manual connect) and then close GoIM (simulating reboot).
	n1, err := New(Options{
		DataDir: dataDir, Listen: "127.0.0.1:0",
		DisableDiscovery: true, DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	peerID := "0102030405060708090a0b0c0d0e0f10"
	if err := n1.durable(func(p *persisted) []pending {
		p.State.Settings.Neiwangtong = domain.CompatibilityConfig{Enabled: true, Port: localPort}
		p.State.Settings.IPMSG = domain.CompatibilityConfig{Enabled: false, Port: 2425}
		p.State.Peers = append(p.State.Peers, domain.Peer{
			ID:         peerID,
			Name:       "跨子网内网通",
			Address:    "127.0.0.1:9012",
			Online:     false,
			Transport:  domain.TransportNeiwangtong,
			ClientType: domain.ClientNeiwangtong,
		})
		p.CompatDiscoveryPorts = map[string]uint16{peerID: remoteDiscPort}
		return nil
	}); err != nil {
		n1.Close()
		t.Fatal(err)
	}
	if err := n1.Close(); err != nil {
		t.Fatal(err)
	}

	// Session 2: reopen GoIM with Neiwangtong enabled (broadcast disabled).
	// It must automatically send a unicast discovery Announce to the persisted
	// cross-subnet peer without manual intervention.
	n2, err := New(Options{
		DataDir: dataDir, Listen: "127.0.0.1:0",
		DisableDiscovery: true, DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer n2.Close()

	if err := n2.setCompatibility(domain.TransportNeiwangtong, domain.CompatibilityConfig{
		Enabled: true, Port: localPort,
	}); err != nil {
		t.Fatal(err)
	}

	_ = spy.SetReadDeadline(time.Now().Add(3 * time.Second))
	var buf [512]byte
	nBytes, from, err := spy.ReadFromUDPAddrPort(buf[:])
	if err != nil {
		t.Fatalf("restarted GoIM did not send unicast discovery probe to persisted cross-subnet peer: %v", err)
	}
	disc, err := neiwangtong.ParseDiscovery(buf[:nBytes])
	if err != nil {
		t.Fatalf("invalid discovery packet from %s: %v", from, err)
	}
	if disc.Kind != neiwangtong.Announce {
		t.Fatalf("expected Announce packet, got kind=%d", disc.Kind)
	}

	// Enabling the other protocol must not repeat the native sweep.
	if err := n2.setCompatibility(domain.TransportIPMSG, domain.CompatibilityConfig{Enabled: true, Port: freeCompatibilityPort(t)}); err != nil {
		t.Fatal(err)
	}
	_ = spy.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	if _, _, err := spy.ReadFromUDPAddrPort(buf[:]); err == nil {
		t.Fatal("IPMSG duplicated native probe")
	}

	// Also verify RefreshContacts triggers another immediate unicast probe.
	n2.Submit(domain.Command{Kind: domain.RefreshContacts})
	_ = spy.SetReadDeadline(time.Now().Add(3 * time.Second))
	nBytes, _, err = spy.ReadFromUDPAddrPort(buf[:])
	if err != nil {
		t.Fatalf("RefreshContacts did not re-probe persisted cross-subnet peer: %v", err)
	}
	if disc2, err := neiwangtong.ParseDiscovery(buf[:nBytes]); err != nil || disc2.Kind != neiwangtong.Announce {
		t.Fatalf("unexpected discovery packet on RefreshContacts: %+v err=%v", disc2, err)
	}

	// Verify hidden/deleted persisted peers are NOT probed.
	_ = n2.durable(func(p *persisted) []pending {
		p.ContactVisibility = map[string]contactVisibility{peerID: contactDeleted}
		return nil
	})
	n2.probePersistedCompatibility(true)
	_ = spy.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	if _, _, err := spy.ReadFromUDPAddrPort(buf[:]); err == nil {
		t.Fatal("deleted cross-subnet peer should not be probed")
	}
}

func TestCrossSubnetPersistedIPMSGPeerReprobedOnRestart(t *testing.T) {
	dataDir := t.TempDir()
	localPort := freeCompatibilityPort(t)

	spy, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer spy.Close()
	remoteAddr := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(spy.LocalAddr().(*net.UDPAddr).Port))

	n, err := New(Options{
		DataDir: dataDir, Listen: "127.0.0.1:0",
		DisableDiscovery: true, DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()

	if err := n.durable(func(p *persisted) []pending {
		p.State.Peers = append(p.State.Peers, domain.Peer{
			ID:         "ipmsg-cross-subnet-feiq",
			Name:       "跨子网飞秋",
			Address:    remoteAddr.String(),
			Online:     false,
			Transport:  domain.TransportIPMSG,
			ClientType: domain.ClientFeiQ,
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := n.setCompatibility(domain.TransportIPMSG, domain.CompatibilityConfig{
		Enabled: true, Port: localPort,
	}); err != nil {
		t.Fatal(err)
	}

	_ = spy.SetReadDeadline(time.Now().Add(3 * time.Second))
	var buf [512]byte
	nBytes, _, err := spy.ReadFromUDPAddrPort(buf[:])
	if err != nil {
		t.Fatalf("restarted GoIM did not send unicast BR_ENTRY to persisted cross-subnet FeiQ peer: %v", err)
	}
	if !containsPrefix(buf[:nBytes], "1_lbt6_0#") {
		t.Fatalf("expected FeiQ extended header probe, got %q", string(buf[:nBytes]))
	}
}

func containsPrefix(b []byte, prefix string) bool {
	return len(b) >= len(prefix) && string(b[:len(prefix)]) == prefix
}

func TestProbePersistedCompatibilityRotatesWithoutStarvation(t *testing.T) {
	n, err := New(Options{
		DataDir: t.TempDir(), Listen: "127.0.0.1:0",
		DisableDiscovery: true, DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()

	// Enable compatibility service on a local free port so probePersistedCompatibility runs.
	localPort := freeCompatibilityPort(t)
	if err := n.setCompatibility(domain.TransportIPMSG, domain.CompatibilityConfig{
		Enabled: true, Port: localPort,
	}); err != nil {
		t.Fatal(err)
	}

	const totalPeers = 100
	if err := n.durable(func(p *persisted) []pending {
		for i := 0; i < totalPeers; i++ {
			p.State.Peers = append(p.State.Peers, domain.Peer{
				ID:        fmt.Sprintf("ipmsg-peer-%03d", i),
				Name:      fmt.Sprintf("Peer %d", i),
				Address:   fmt.Sprintf("127.0.0.1:%d", 30000+i),
				Online:    false,
				Transport: domain.TransportIPMSG,
			})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Simulate 4 ticks where every peer's previous cooldown already expired (e.g. pending outbox 5s window).
	for tick := 0; tick < 4; tick++ {
		n.mu.Lock()
		for k := range n.compatProbeAt {
			n.compatProbeAt[k] = time.Now().Add(-time.Minute)
		}
		n.mu.Unlock()
		n.probePersistedCompatibility(false)
	}

	n.mu.Lock()
	probed := len(n.compatProbeAt)
	n.mu.Unlock()
	if probed != totalPeers {
		t.Fatalf("expected round-robin cursor to cover all %d peers across 4 ticks, only probed %d", totalPeers, probed)
	}
}

func TestDisableAutoDiscoverySuppressesStartupCompatProbe(t *testing.T) {
	localPort := freeCompatibilityPort(t)
	spy, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer spy.Close()
	remoteDiscPort := uint16(spy.LocalAddr().(*net.UDPAddr).Port)

	n, err := New(Options{
		DataDir: t.TempDir(), Listen: "127.0.0.1:0",
		DisableDiscovery: true, DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()

	peerID := "aabbccddeeff00112233445566778899"
	if err := n.durable(func(p *persisted) []pending {
		p.State.Settings.DisableAutoDiscovery = true
		p.State.Peers = append(p.State.Peers, domain.Peer{
			ID:         peerID,
			Name:       "跨子网内网通",
			Address:    "127.0.0.1:9012",
			Online:     false,
			Transport:  domain.TransportNeiwangtong,
			ClientType: domain.ClientNeiwangtong,
		})
		p.CompatDiscoveryPorts = map[string]uint16{peerID: remoteDiscPort}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := n.setCompatibility(domain.TransportNeiwangtong, domain.CompatibilityConfig{
		Enabled: true, Port: localPort,
	}); err != nil {
		t.Fatal(err)
	}
	var buf [512]byte
	_ = spy.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, _, err := spy.ReadFromUDPAddrPort(buf[:]); err == nil {
		t.Fatal("startup compatibility init should not send unicast probe when DisableAutoDiscovery is true")
	}

	// Manual RefreshContacts must still probe explicitly.
	n.Submit(domain.Command{Kind: domain.RefreshContacts})
	_ = spy.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := spy.ReadFromUDPAddrPort(buf[:]); err != nil {
		t.Fatalf("manual RefreshContacts did not probe persisted peer when DisableAutoDiscovery is true: %v", err)
	}
}
