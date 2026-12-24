package core

import (
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"goim/internal/domain"
	ipmsgproto "goim/internal/ipmsg"
	"goim/internal/neiwangtong"
)

func TestSubnetScanSettingPersistsAndValidates(t *testing.T) {
	dir := t.TempDir()
	n := testNodeAt(t, "扫描节点", dir)
	if n.Snapshot().Settings.SubnetScan.Enabled {
		t.Fatal("subnet scan should be disabled by default")
	}

	// Public range rejected.
	if err := n.execute(domain.Command{
		Kind:    domain.SetSetting,
		Setting: "subnet_scan",
		SubnetScan: domain.SubnetScanConfig{
			Enabled: true,
			Ranges:  []domain.SubnetScanRange{{Start: "8.8.8.1", End: "8.8.8.10"}},
		},
	}); err == nil {
		t.Fatal("expected public subnet scan range to be rejected")
	}

	// Valid private range persists across restart.
	want := domain.SubnetScanConfig{
		Enabled:         true,
		Ranges:          []domain.SubnetScanRange{{Start: "172.16.10.1", End: "172.16.10.20"}},
		BatchSize:       32,
		IntervalSeconds: 1,
		PeriodicRefresh: true,
	}
	if err := n.execute(domain.Command{
		Kind:       domain.SetSetting,
		Setting:    "subnet_scan",
		SubnetScan: want,
	}); err != nil {
		t.Fatal(err)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := testNodeAt(t, "扫描节点", dir)
	got := reopened.Snapshot().Settings.SubnetScan
	if !got.Equal(want) {
		t.Fatalf("restored SubnetScan = %+v, want %+v", got, want)
	}
}

func TestSubnetScanUnicastDiscoversGoIMPeerOverUDP(t *testing.T) {
	a, b := testNode(t, "扫描端"), testNode(t, "对端")

	// Simulate cross-subnet unicast UDP listener on B (ephemeral port to avoid conflicts).
	udpListener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer udpListener.Close()
	testPort := udpListener.LocalAddr().(*net.UDPAddr).Port
	go b.readDiscovery(udpListener)

	a.mu.Lock()
	a.subnetScanPort = testPort
	a.mu.Unlock()

	if err := a.execute(domain.Command{
		Kind:    domain.SetSetting,
		Setting: "subnet_scan",
		SubnetScan: domain.SubnetScanConfig{
			Enabled:         true,
			Ranges:          []domain.SubnetScanRange{{Start: "127.0.0.1", End: "127.0.0.1"}},
			BatchSize:       16,
			IntervalSeconds: 1,
		},
	}); err != nil {
		t.Fatal(err)
	}

	eventually(t, "unicast subnet scan discovers peer and connects mTLS", func() bool {
		p, ok := a.Snapshot().LookupPeer(b.Snapshot().Self.ID)
		return ok && p.Online
	})
	eventually(t, "scan completes and updates status", func() bool {
		st := a.Snapshot().SubnetScanStatus
		return !st.Scanning && !st.LastScanAt.IsZero() && st.ScannedIPs == 1
	})
}

func TestSubnetScanCancelsCleanlyWhenDisabled(t *testing.T) {
	n := testNode(t, "取消测试")
	if err := n.execute(domain.Command{
		Kind:    domain.SetSetting,
		Setting: "subnet_scan",
		SubnetScan: domain.SubnetScanConfig{
			Enabled:         true,
			Ranges:          []domain.SubnetScanRange{{Start: "192.168.250.1", End: "192.168.250.40"}},
			BatchSize:       8,
			IntervalSeconds: 5,
		},
	}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "subnet scan enters scanning state", func() bool {
		return n.Snapshot().SubnetScanStatus.Scanning
	})
	if err := n.execute(domain.Command{
		Kind:    domain.SetSetting,
		Setting: "subnet_scan",
		SubnetScan: domain.SubnetScanConfig{
			Enabled:         false,
			Ranges:          []domain.SubnetScanRange{{Start: "192.168.250.1", End: "192.168.250.40"}},
			BatchSize:       8,
			IntervalSeconds: 5,
		},
	}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "disabling stops active scan immediately", func() bool {
		return !n.Snapshot().SubnetScanStatus.Scanning
	})
	time.Sleep(50 * time.Millisecond)
}

func TestSubnetScanMultiProtocolCrossSubnetSimulation(t *testing.T) {
	// Verify secondary loopback addresses work on this host (Windows/Linux).
	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 20), Port: 0})
	if err != nil {
		t.Skipf("secondary loopback addresses unavailable: %v", err)
	}
	probe.Close()

	// 1. Scanner Node A (no multicast discovery, real GoIM + NWT + IPMSG adapters).
	a := testNode(t, "跨网段扫描器")
	ipmsgPort := freeCompatibilityPort(t)
	nwtDiscPort := freeCompatibilityPort(t)
	if err := a.setCompatibility(legacyIPMSG, domain.CompatibilityConfig{Enabled: true, Port: ipmsgPort}); err != nil {
		t.Fatalf("enable ipmsg on scanner: %v", err)
	}
	if err := a.setCompatibility(transportNWT, domain.CompatibilityConfig{Enabled: true, Port: nwtDiscPort}); err != nil {
		t.Fatalf("enable nwt on scanner: %v", err)
	}

	// 2. Remote GoIM Node B on distinct IP 127.0.0.20 (no multicast, unicast UDP only).
	b, err := New(Options{
		DataDir:              t.TempDir(),
		Listen:               "127.0.0.20:0",
		Name:                 "跨网段GoIM节点",
		DisableDiscovery:     true,
		DisableCompatibility: true,
	})
	if err != nil {
		t.Fatalf("start remote GoIM node: %v", err)
	}
	t.Cleanup(func() { _ = b.Close() })
	goimUDP, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 20), Port: 0})
	if err != nil {
		t.Fatalf("listen remote GoIM unicast UDP: %v", err)
	}
	defer goimUDP.Close()
	goimScanPort := goimUDP.LocalAddr().(*net.UDPAddr).Port
	go b.readDiscovery(goimUDP)

	a.mu.Lock()
	a.subnetScanPort = goimScanPort
	a.mu.Unlock()

	// 3. Remote Neiwangtong peer on distinct IP 127.0.0.21 (DisableBroadcast: true).
	nwtRemoteIP := netip.MustParseAddr("127.0.0.21")
	nwtRemote, err := neiwangtong.Start(neiwangtong.Config{
		ID:               [16]byte{0x42, 0x21},
		Name:             "跨网段内网通",
		BindIP:           nwtRemoteIP,
		DisableBroadcast: true,
		DiscoveryPort:    nwtDiscPort,
		ControlPort:      int(neiwangtong.ControlPort),
		TransferPort:     freeCompatibilityPort(t),
	})
	if err != nil {
		t.Fatalf("start remote NWT peer: %v", err)
	}
	defer nwtRemote.Close()

	// 4. Remote FeiQ/IPMSG peer on distinct IP 127.0.0.22 (DisableBroadcast: true).
	feiqRemoteIP := netip.MustParseAddr("127.0.0.22")
	feiqRemote, err := ipmsgproto.Start(ipmsgproto.Config{
		User:             "feiq-cross",
		Host:             "SUBNET-B-PC",
		Name:             "跨网段飞秋",
		Port:             ipmsgPort,
		BindIP:           feiqRemoteIP,
		DisableBroadcast: true,
	})
	if err != nil {
		t.Fatalf("start remote FeiQ peer: %v", err)
	}
	defer feiqRemote.Close()

	// 5. Configure 12-IP range (127.0.0.16 - 127.0.0.27) with batch=8, interval=1s (2 batches).
	startedAt := time.Now()
	if err := a.execute(domain.Command{
		Kind:    domain.SetSetting,
		Setting: "subnet_scan",
		SubnetScan: domain.SubnetScanConfig{
			Enabled:         true,
			Ranges:          []domain.SubnetScanRange{{Start: "127.0.0.16", End: "127.0.0.27"}},
			BatchSize:       8,
			IntervalSeconds: 1,
		},
	}); err != nil {
		t.Fatalf("save subnet scan: %v", err)
	}

	// Verify all three protocols discovered across the simulated subnet!
	eventually(t, "GoIM peer at 127.0.0.20 discovered and connected via mTLS", func() bool {
		p, ok := a.Snapshot().LookupPeer(b.Snapshot().Self.ID)
		return ok && p.Online && p.Transport == domain.TransportGoIM
	})
	eventually(t, "Neiwangtong peer at 127.0.0.21 discovered via unicast UDP + ENet", func() bool {
		for _, p := range a.Snapshot().Peers {
			if p.Online && p.Transport == domain.TransportNeiwangtong && strings.Contains(p.Name, "跨网段内网通") {
				return true
			}
		}
		return false
	})
	eventually(t, "FeiQ/IPMSG peer at 127.0.0.22 discovered via unicast UDP", func() bool {
		for _, p := range a.Snapshot().Peers {
			if p.Online && p.Transport == domain.TransportIPMSG && strings.Contains(p.Name, "跨网段飞秋") {
				return true
			}
		}
		return false
	})

	// Verify 2-batch rate-limiting completed cleanly after >= 900ms.
	eventually(t, "2-batch subnet scan finishes all 12 IPs", func() bool {
		st := a.Snapshot().SubnetScanStatus
		return !st.Scanning && st.TotalIPs == 12 && st.ScannedIPs == 12 && !st.LastScanAt.IsZero()
	})
	if elapsed := time.Since(startedAt); elapsed < 900*time.Millisecond {
		t.Fatalf("2 batches finished too fast (%v), rate-limit interval was not respected", elapsed)
	}

	// Verify real cross-subnet GoIM message delivery after discovery.
	convID := direct(t, a, b)
	if err := a.sendText(convID, "跨网段扫描联通测试消息"); err != nil {
		t.Fatalf("send cross-subnet message: %v", err)
	}
	eventually(t, "remote GoIM node receives message", func() bool {
		for _, m := range b.Snapshot().Messages {
			if m.Text == "跨网段扫描联通测试消息" {
				return true
			}
		}
		return false
	})
}

func TestSubnetScanRetriggerDoesNotClobberActiveStatus(t *testing.T) {
	n := testNode(t, "重触发测试")
	cfg := domain.SubnetScanConfig{
		Enabled:         true,
		Ranges:          []domain.SubnetScanRange{{Start: "192.168.251.1", End: "192.168.251.20"}},
		BatchSize:       8,
		IntervalSeconds: 2,
	}
	if err := n.execute(domain.Command{Kind: domain.SetSetting, Setting: "subnet_scan", SubnetScan: cfg}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "first scan active", func() bool { return n.Snapshot().SubnetScanStatus.Scanning })

	// Immediately retrigger while scan 1 is sleeping between batches.
	if err := n.execute(domain.Command{Kind: domain.TriggerSubnetScan}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if !n.Snapshot().SubnetScanStatus.Scanning {
		t.Fatal("stale canceled scan goroutine clobbered active scan status")
	}

	cfg.Enabled = false
	if err := n.execute(domain.Command{Kind: domain.SetSetting, Setting: "subnet_scan", SubnetScan: cfg}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "scan stopped after disable", func() bool { return !n.Snapshot().SubnetScanStatus.Scanning })
}

func TestSubnetScanSkipsAlreadyOnlinePeerAndBlocksInvisible(t *testing.T) {
	n := testNode(t, "跳过与隐身测试")
	n.mu.Lock()
	n.data.State.Peers = append(n.data.State.Peers, domain.Peer{
		ID:      "peer-online",
		Name:    "已在线设备",
		Address: "172.16.50.10:47842",
		Online:  true,
	})
	n.mu.Unlock()

	targets := n.subnetScanTargets(domain.SubnetScanConfig{
		Ranges: []domain.SubnetScanRange{{Start: "172.16.50.9", End: "172.16.50.11"}},
	})
	if len(targets) != 2 || targets[0] != netip.MustParseAddr("172.16.50.9") || targets[1] != netip.MustParseAddr("172.16.50.11") {
		t.Fatalf("targets = %v, want [172.16.50.9 172.16.50.11]", targets)
	}

	n.mu.Lock()
	n.data.State.Self.Presence = domain.PresenceInvisible
	n.mu.Unlock()
	if err := n.execute(domain.Command{Kind: domain.TriggerSubnetScan}); err == nil || !strings.Contains(err.Error(), "隐身") {
		t.Fatalf("invisible trigger err = %v, want invisible guard error", err)
	}
}
