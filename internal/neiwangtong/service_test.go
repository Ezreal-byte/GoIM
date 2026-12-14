package neiwangtong

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var loopback = netip.MustParseAddr("127.0.0.1")

func freePort(t *testing.T, network string) int {
	t.Helper()
	if network == "tcp" {
		conn, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		return conn.Addr().(*net.TCPAddr).Port
	}
	conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

func waitEvent[T any](t *testing.T, events <-chan T) T {
	t.Helper()
	select {
	case value := <-events:
		return value
	case <-time.After(6 * time.Second):
		t.Fatal("timed out waiting for a native protocol event")
		var zero T
		return zero
	}
}

func TestNativeDiscoveryIsNotACompletedHandshake(t *testing.T) {
	peer, err := Start(Config{
		Name: "Receiver", BindIP: loopback, DisableBroadcast: true,
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	stub, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
	if err != nil {
		t.Fatal(err)
	}
	defer stub.Close()
	target := stub.LocalAddr().(*net.UDPAddr).AddrPort()
	go func() {
		buf := make([]byte, 512)
		if _, addr, err := stub.ReadFromUDPAddrPort(buf); err == nil {
			reply := Discovery{Kind: Reply, ID: [16]byte{91}, Broadcast: loopback}
			packet, _ := reply.MarshalBinary()
			_, _ = stub.WriteToUDPAddrPort(packet, addr)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := peer.Probe(ctx, target, int(target.Port()), 0); err == nil {
		t.Fatal("a discovery reply was treated as a verified control connection")
	}
	peer.mu.Lock()
	defer peer.mu.Unlock()
	if p := peer.peers[keyForDiscovery([16]byte{91})]; p == nil || p.peer.Online {
		t.Fatalf("unexpected peer readiness: %+v", p)
	}
}

func TestNativeDiscoveryReplyUsesRequestInterface(t *testing.T) {
	peer, err := Start(Config{
		Name: "Receiver", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{11},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()

	requester, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
	if err != nil {
		t.Fatal(err)
	}
	defer requester.Close()
	_ = requester.SetDeadline(time.Now().Add(2 * time.Second))
	request := Discovery{
		Kind: Announce, ID: [16]byte{12},
		Broadcast: netip.AddrFrom4([4]byte{127, 0, 0, 255}),
	}
	peer.mu.Lock()
	wantBroadcast := peer.selfDisc.Broadcast
	peer.mu.Unlock()
	packet, err := request.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	target := netip.AddrPortFrom(loopback, uint16(peer.cfg.DiscoveryPort))
	if _, err := requester.WriteToUDPAddrPort(packet, target); err != nil {
		t.Fatal(err)
	}
	var buf [discoverySize + 1]byte
	n, _, err := requester.ReadFromUDPAddrPort(buf[:])
	if err != nil {
		t.Fatal(err)
	}
	reply, err := ParseDiscovery(buf[:n])
	if err != nil {
		t.Fatal(err)
	}
	if reply.Kind != Reply || reply.Broadcast != wantBroadcast {
		t.Fatalf("discovery reply = %+v, want Reply with sender broadcast %s", reply, wantBroadcast)
	}
}

func TestProfileBootstrapPromotesToMainControlConnection(t *testing.T) {
	peers := make(chan Peer, 16)
	trace := make(chan string, 256)
	profiles := make(chan struct{}, 4)
	callbacks := Callbacks{Peer: func(p Peer) { peers <- p }}
	traceLine := func(line string) {
		select {
		case trace <- line:
		default:
		}
	}
	first := Config{
		Name: "First", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{21},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
		Callbacks: callbacks, Trace: traceLine,
	}
	second := Config{
		Name: "Second", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{22},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
		Callbacks: callbacks, Trace: traceLine,
		TraceEvent: func(kind uint32, _ []byte) {
			if kind == CmdHandshark {
				select {
				case profiles <- struct{}{}:
				default:
				}
			}
		},
	}
	first.RemoteControlPort = second.ControlPort
	second.RemoteControlPort = first.ControlPort
	firstService, err := Start(first)
	if err != nil {
		t.Fatal(err)
	}
	defer firstService.Close()
	secondService, err := Start(second)
	if err != nil {
		t.Fatal(err)
	}
	defer secondService.Close()

	if firstService.selfDisc.Trailer != uint16(first.ControlPort) {
		t.Fatalf("advertised trailer port = %d, want fixed control port %d", firstService.selfDisc.Trailer, first.ControlPort)
	}
	profileTarget := netip.AddrPortFrom(loopback, uint16(firstService.selfDisc.Trailer))
	discovery := firstService.selfDisc
	discovery.Kind = Reply
	controlTarget := netip.AddrPortFrom(loopback, uint16(second.RemoteControlPort))
	if _, ok := secondService.recordDiscovery(discovery, netip.AddrPort{}, controlTarget, AvatarPort); !ok {
		t.Fatal("could not seed profile bootstrap identity")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	secondService.kickHandshake(firstService.selfID, profileTarget)

	seen := make(map[string]bool)
	var traceLines []string
	for !seen[firstService.selfID] || !seen[secondService.selfID] {
		select {
		case peer := <-peers:
			seen[peer.ID] = peer.Online
		case line := <-trace:
			traceLines = append(traceLines, line)
			if len(traceLines) > 80 {
				traceLines = traceLines[len(traceLines)-80:]
			}
		case <-ctx.Done():
			t.Fatalf("reverse profile bootstrap did not confirm both peers: first=%t second=%t\ntrace:\n%s",
				seen[firstService.selfID], seen[secondService.selfID], strings.Join(traceLines, "\n"))
		}
	}
	if !secondService.enet.connected(profileTarget) {
		t.Fatal("profile bootstrap did not use the advertised ENet control endpoint")
	}
	waitEvent(t, profiles)
	retry, err := secondService.profileControlPacket(netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	if err := secondService.enet.SendAppCommand(profileTarget, uint32(ControlProfile), retry); err != nil {
		t.Fatal(err)
	}
	select {
	case <-profiles:
		t.Fatal("profile retry replayed the initial profile on the established main connection")
	case <-time.After(300 * time.Millisecond):
	}
	otherBootstrap, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
	if err != nil {
		t.Fatal(err)
	}
	defer otherBootstrap.Close()
	secondService.kickHandshake(firstService.selfID, otherBootstrap.LocalAddr().(*net.UDPAddr).AddrPort())
	_ = otherBootstrap.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	var packet [512]byte
	if _, _, err := otherBootstrap.ReadFromUDPAddrPort(packet[:]); err == nil || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("an online contact should not be bootstrapped again on its temporary port: %v", err)
	}
}

func TestServiceUsesFixedDiscoveryAndControlPortsForManualProbe(t *testing.T) {
	loopback := netip.MustParseAddr("127.0.0.1")
	discSocket, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
	if err != nil {
		t.Fatal(err)
	}
	defer discSocket.Close()
	remoteControlSocket, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
	if err != nil {
		t.Fatal(err)
	}
	defer remoteControlSocket.Close()

	cfg := Config{
		Name: "Caller", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{31},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
	}
	svc, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	remoteDiscAddr := discSocket.LocalAddr().(*net.UDPAddr).AddrPort()
	remoteControlPort := uint16(remoteControlSocket.LocalAddr().(*net.UDPAddr).Port)
	discSourceCh := make(chan uint16, 1)
	controlSourceCh := make(chan uint16, 1)

	go func() {
		var buf [512]byte
		_ = discSocket.SetReadDeadline(time.Now().Add(3 * time.Second))
		n, from, err := discSocket.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			return
		}
		d, err := ParseDiscovery(buf[:n])
		if err != nil || d.Kind != Announce {
			return
		}
		discSourceCh <- from.Port()
		reply := Discovery{
			Kind: Reply, ID: [16]byte{32}, Broadcast: loopback,
			DiscoveryPort: remoteDiscAddr.Port(), ControlPort: remoteControlPort,
			Trailer: 59541, // ignored: direct control connect must target remoteControlPort
		}
		if payload, err := reply.MarshalBinary(); err == nil {
			_, _ = discSocket.WriteToUDPAddrPort(payload, from)
		}
	}()

	go func() {
		var buf [512]byte
		_ = remoteControlSocket.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, from, err := remoteControlSocket.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			return
		}
		controlSourceCh <- from.Port()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	_, _ = svc.ProbePeer(ctx, remoteDiscAddr, int(remoteControlPort), 0)

	select {
	case port := <-discSourceCh:
		if int(port) != cfg.DiscoveryPort {
			t.Fatalf("ProbePeer discovery source port = %d, want fixed DiscoveryPort %d", port, cfg.DiscoveryPort)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("did not observe ProbePeer discovery packet")
	}

	select {
	case port := <-controlSourceCh:
		if int(port) != cfg.ControlPort {
			t.Fatalf("kickHandshake ENet source port = %d, want fixed ControlPort %d", port, cfg.ControlPort)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("did not observe direct ENet CONNECT on remote control port")
	}
}

func TestServiceLocalLoopback(t *testing.T) {
	texts := make(chan string, 4)
	type receipt struct {
		peer   string
		packet uint64
	}
	receipts := make(chan receipt, 1)
	offers := make(chan XMLSendFile, 4)
	avatars := make(chan []byte, 8)
	peers := make(chan Peer, 16)
	aCfg := Config{
		Name: "Receiver", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{1},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
		Callbacks: Callbacks{
			Text:          func(_ string, _ uint64, text string) { texts <- text },
			Files:         func(_ string, offer XMLSendFile) { offers <- offer },
			Peer:          func(p Peer) { peers <- p },
			AvatarUpdated: func(_ string, _ uint64, png []byte) { avatars <- png },
		},
	}
	bCfg := Config{
		Name: "Sender", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{2},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
		AvatarPNG: createTestPNG(),
		Callbacks: Callbacks{
			TextAcknowledged: func(peerID string, packetID uint64) { receipts <- receipt{peerID, packetID} },
		},
	}
	aCfg.RemoteControlPort = bCfg.ControlPort
	bCfg.RemoteControlPort = aCfg.ControlPort
	a, err := Start(aCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Start(bCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := a.Probe(ctx, netip.AddrPortFrom(loopback, uint16(bCfg.DiscoveryPort)), bCfg.ControlPort, bCfg.TransferPort); err != nil {
		t.Fatal(err)
	}
	first := waitEvent(t, peers)
	if first.ID != b.selfID || first.Name != "Sender" || !first.Online {
		t.Fatalf("first profile = %+v", first)
	}
	if got := waitEvent(t, avatars); !bytes.Equal(got, bCfg.AvatarPNG) {
		t.Fatal("first avatar differs")
	}
	// Wait for the other side's profile on the same verified control session.
	if err := b.Probe(ctx, netip.AddrPortFrom(loopback, uint16(aCfg.DiscoveryPort)), aCfg.ControlPort, aCfg.TransferPort); err != nil {
		t.Fatal(err)
	}
	message := "本机消息 & <文本> 😀 " + string(bytes.Repeat([]byte("a"), 3000))
	const packetID = 751
	if err := b.SendTextWithID(a.selfID, packetID, message); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, texts); got != message {
		t.Fatal("reassembled message differs")
	}
	if got := waitEvent(t, receipts); got != (receipt{a.selfID, packetID}) {
		t.Fatalf("application receipt = %+v", got)
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.txt")
	payload := []byte("synthetic native file bytes")
	if err := os.WriteFile(source, payload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := b.SendFileOffer(a.selfID, 888, "项目 & 文件.txt", int64(len(payload)), time.Now().Unix(), source); err != nil {
		t.Fatal(err)
	}
	offer := waitEvent(t, offers)
	if offer.FileID != 888 || offer.TaskID != 888 || offer.Name != "项目 & 文件.txt" {
		t.Fatalf("offer: %+v", offer)
	}
	dest := filepath.Join(dir, "received.txt")
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("downloaded before acceptance: %v", err)
	}
	if err := a.AcceptFile(ctx, b.selfID, offer.TaskID, offer.FileID, offer.Size, dest, nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("file data mismatch: %v", err)
	}
	b.UpdateProfile(Peer{Name: "Changed & ready", Sign: "在线", Status: StatusAway}, nil)
	var next Peer
	updateDeadline := time.After(6 * time.Second)
	for next.Name != "Changed & ready" {
		select {
		case next = <-peers:
		case <-updateDeadline:
			t.Fatalf("profile update did not arrive; last profile: %+v", next)
		}
	}
	if next.Name != "Changed & ready" || next.Sign != "在线" || next.Status != StatusAway {
		t.Fatalf("profile update: %+v", next)
	}
	avatarDeadline := time.After(6 * time.Second)
	for {
		select {
		case avatar := <-avatars:
			if len(avatar) == 0 {
				return
			}
		case <-avatarDeadline:
			t.Fatal("avatar removal did not clear the image")
		}
	}
}

func TestKickHandshakeReleasesTemporaryBootstrapSession(t *testing.T) {
	gotProfile := make(chan struct{}, 1)
	tempENet, err := newENetTransport(loopback, 0, func(_ netip.AddrPort, kind uint32, _ []byte) {
		if kind == uint32(ControlProfile) {
			select {
			case gotProfile <- struct{}{}:
			default:
			}
		}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tempENet.Close()
	go tempENet.readLoop()

	svc, err := Start(Config{
		Name: "Local", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{41},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"),
		RemoteControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	tempTarget := tempENet.localAddr.AddrPort()
	controlTarget := netip.AddrPortFrom(loopback, uint16(svc.cfg.RemoteControlPort))
	id, ok := svc.recordDiscovery(Discovery{Kind: Reply, ID: [16]byte{42}, Broadcast: loopback, Trailer: tempTarget.Port()},
		netip.AddrPort{}, controlTarget, AvatarPort)
	if !ok {
		t.Fatal("failed to record discovery")
	}

	svc.kickHandshake(id, tempTarget)
	waitEvent(t, gotProfile)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if svc.enet.session(tempTarget, false) == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("temporary bootstrap session %s was not released after ControlProfile ACK", tempTarget)
}

func TestLargeLANExceedsOld64SessionLimit(t *testing.T) {
	peers := make(chan Peer, 4)
	aCfg := Config{
		Name: "Kylin", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{51},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
		Callbacks: Callbacks{Peer: func(p Peer) { peers <- p }},
	}
	bCfg := Config{
		Name: "WinPeer97", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{52},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
	}
	aCfg.RemoteControlPort = bCfg.ControlPort
	bCfg.RemoteControlPort = aCfg.ControlPort

	a, err := Start(aCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Start(bCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	// Seed 96 discovered peers (exceeding the legacy 64-entry cap).
	for i := 1; i <= 96; i++ {
		var id [16]byte
		id[0], id[1] = 0xAA, byte(i)
		control := netip.AddrPortFrom(netip.AddrFrom4([4]byte{10, 0, 1, byte(i)}), uint16(bCfg.ControlPort))
		if _, ok := a.recordDiscovery(Discovery{Kind: Reply, ID: id, Broadcast: loopback}, netip.AddrPort{}, control, AvatarPort); !ok {
			t.Fatalf("recordDiscovery rejected peer %d (< maxSessions=%d)", i, maxSessions)
		}
	}

	// Verify peer #97 can still be discovered and complete full ENet + profile handshake.
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	got, err := a.ProbePeer(ctx, netip.AddrPortFrom(loopback, uint16(bCfg.DiscoveryPort)), bCfg.ControlPort, bCfg.TransferPort)
	if err != nil {
		t.Fatalf("97th peer ProbePeer failed after 96 LAN peers: %v", err)
	}
	if got.ID != b.selfID || !got.Online || got.Name != "WinPeer97" {
		t.Fatalf("unexpected 97th peer: %+v", got)
	}
}

func TestRecordDiscoveryEvictsOldestOfflinePeerAtCapacity(t *testing.T) {
	svc, err := Start(Config{
		Name: "CapacityTest", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{61},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	base := time.Now().Add(-time.Hour)
	var oldestID string
	var onlineID string
	for i := range maxSessions {
		var raw [16]byte
		raw[0] = 0xBB
		raw[1] = byte(i >> 8)
		raw[2] = byte(i)
		control := netip.AddrPortFrom(netip.AddrFrom4([4]byte{10, 1, byte(i >> 8), byte(i)}), ControlPort)
		id, ok := svc.recordDiscovery(Discovery{Kind: Reply, ID: raw, Broadcast: loopback}, netip.AddrPort{}, control, AvatarPort)
		if !ok {
			t.Fatalf("failed to seed peer %d", i)
		}
		svc.mu.Lock()
		svc.peers[id].lastDiscovery = base.Add(time.Duration(i) * time.Second)
		if i == 0 {
			// Keep slot 0 online so eviction must skip it and evict slot 1 instead.
			svc.peers[id].peer.Online = true
			onlineID = id
		}
		if i == 1 {
			oldestID = id
		}
		svc.mu.Unlock()
	}

	var extra [16]byte
	extra[0] = 0xCC
	extraControl := netip.AddrPortFrom(netip.AddrFrom4([4]byte{10, 2, 0, 1}), ControlPort)
	extraID, ok := svc.recordDiscovery(Discovery{Kind: Reply, ID: extra, Broadcast: loopback}, netip.AddrPort{}, extraControl, AvatarPort)
	if !ok {
		t.Fatal("recordDiscovery failed at capacity even though offline peers were evictable")
	}

	svc.mu.Lock()
	defer svc.mu.Unlock()
	if svc.peers[extraID] == nil {
		t.Fatal("new peer was not recorded after eviction")
	}
	if svc.peers[onlineID] == nil {
		t.Fatal("online peer was unexpectedly evicted")
	}
	if svc.peers[oldestID] != nil {
		t.Fatalf("oldest offline peer %s was not evicted", oldestID)
	}
}

// TestDirectControlHandshakeWithoutRemoteType4Card simulates an already-running
// native 3.4.3055 peer that answers discovery on 9011, accepts ENet directly on
// its main control port, expects GoIM to proactively send ControlProfile(4) +
// X_HANDSHARK(1000) + X_READY(1018), and replies with X_HANDSHARK(1000) alone
// without echoing a type-4 card.
func TestDirectControlHandshakeWithoutRemoteType4Card(t *testing.T) {
	discSocket, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
	if err != nil {
		t.Fatal(err)
	}
	defer discSocket.Close()
	remoteDiscAddr := discSocket.LocalAddr().(*net.UDPAddr).AddrPort()

	seenControl := make(chan struct{}, 1)
	seenHandshark := make(chan struct{}, 1)
	seenReady := make(chan struct{}, 1)
	var remoteENet *ENetTransport
	remoteID := [16]byte{71}
	remoteENet, err = newENetTransport(loopback, 0, func(remote netip.AddrPort, kind uint32, _ []byte) {
		switch kind {
		case uint32(ControlProfile):
			select {
			case seenControl <- struct{}{}:
			default:
			}
		case CmdHandshark:
			select {
			case seenHandshark <- struct{}{}:
			default:
			}
			// Reply with ONLY CmdHandshark (omitting ControlProfile type-4).
			go func() {
				payload := formatProfile(wireProfile{Name: "ClassicExisting", Group: "Default"}, AvatarPort, 0, false)
				_ = remoteENet.SendAppCommand(remote, CmdHandshark, payload)
			}()
		case CmdReady:
			select {
			case seenReady <- struct{}{}:
			default:
			}
		}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer remoteENet.Close()
	go remoteENet.readLoop()
	remoteControlPort := remoteENet.localAddr.Port

	go func() {
		var buf [512]byte
		_ = discSocket.SetReadDeadline(time.Now().Add(4 * time.Second))
		n, from, err := discSocket.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			return
		}
		if d, err := ParseDiscovery(buf[:n]); err == nil && d.Kind == Announce {
			reply := Discovery{
				Kind: Reply, ID: remoteID, Broadcast: loopback,
				DiscoveryPort: remoteDiscAddr.Port(), ControlPort: uint16(remoteControlPort),
				Trailer: 59541,
			}
			if pkt, err := reply.MarshalBinary(); err == nil {
				_, _ = discSocket.WriteToUDPAddrPort(pkt, from)
			}
		}
	}()

	svc, err := Start(Config{
		Name: "KylinGoIM", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{72},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"),
		RemoteControlPort: remoteControlPort, TransferPort: freePort(t, "tcp"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	peer, err := svc.ProbePeer(ctx, remoteDiscAddr, remoteControlPort, 0)
	if err != nil {
		t.Fatalf("direct control handshake without remote type-4 failed: %v", err)
	}
	if !peer.Online || peer.Name != "ClassicExisting" || peer.ID != keyForDiscovery(remoteID) {
		t.Fatalf("unexpected peer: %+v", peer)
	}
	waitEvent(t, seenControl)
	waitEvent(t, seenHandshark)
	waitEvent(t, seenReady)
}
