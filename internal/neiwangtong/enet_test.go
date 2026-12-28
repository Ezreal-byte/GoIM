package neiwangtong

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"goim/internal/netdiag"
)

func TestENetPeerCanReconnectOnTheSamePort(t *testing.T) {
	lost := make(chan netip.AddrPort, 1)
	received := make(chan string, 2)
	server, err := newENetTransport(loopback, 0, func(_ netip.AddrPort, _ uint32, payload []byte) {
		received <- string(payload)
	}, func(addr netip.AddrPort) {
		select {
		case lost <- addr:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	go server.readLoop()
	target := server.localAddr.AddrPort()
	connect := func(port int, message string) *ENetTransport {
		t.Helper()
		client, err := newENetTransport(loopback, port, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		go client.readLoop()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := client.Connect(ctx, target); err != nil {
			t.Fatal(err)
		}
		if err := client.SendAppCommand(target, CmdSendMsg, []byte(message)); err != nil {
			t.Fatal(err)
		}
		if got := waitEvent(t, received); got != message {
			t.Fatalf("message after connecting: got %q, want %q", got, message)
		}
		return client
	}
	client := connect(0, "first session")
	addr := client.localAddr.AddrPort()
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, lost); got != addr {
		t.Fatalf("disconnected endpoint: got %v, want %v", got, addr)
	}
	connect(int(addr.Port()), "replacement session")
}

func TestENetAcceptConnectRejectsDisallowedRemote(t *testing.T) {
	server, err := newENetTransport(loopback, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	server.allow = func(netip.AddrPort) bool { return false }
	go server.readLoop()

	client, err := newENetTransport(loopback, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	go client.readLoop()

	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	if err := client.Connect(ctx, server.localAddr.AddrPort()); err == nil {
		t.Fatal("disallowed remote unexpectedly completed ENet connect")
	}
	server.mu.Lock()
	sessions := len(server.sessions)
	server.mu.Unlock()
	if sessions != 0 {
		t.Fatalf("server allocated %d session(s) for disallowed remote, want 0", sessions)
	}
}

// TestENetSessionIDAsymmetricVerifyHandshake verifies ENet 1.3 verifyConnect
// session ID polarity in both directions when incomingSessionID != outgoingSessionID.
func TestENetSessionIDAsymmetricVerifyHandshake(t *testing.T) {
	t.Run("outbound client matches asymmetric server VERIFY", func(t *testing.T) {
		rawServer, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
		if err != nil {
			t.Fatal(err)
		}
		defer rawServer.Close()
		serverAddr := rawServer.LocalAddr().(*net.UDPAddr).AddrPort()

		gotApp := make(chan string, 1)
		client, err := newENetTransport(loopback, 0, func(_ netip.AddrPort, _ uint32, payload []byte) {
			gotApp <- string(payload)
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		go client.readLoop()

		// Values as libenet 1.3 sends them: verifyConnect.incomingSessionID is
		// the server's outgoing ID and verifyConnect.outgoingSessionID its
		// incoming ID. Checked against real libenet 1.3.17.
		const (
			serverIncoming byte   = 2 // client must stamp 2 in outgoing headers
			serverOutgoing byte   = 1 // server stamps 1 in its outgoing headers
			serverSlot     uint16 = 0x02ac
		)
		serverErr := make(chan error, 1)
		go func() {
			var buf [2048]byte
			_ = rawServer.SetReadDeadline(time.Now().Add(3 * time.Second))
			n, from, err := rawServer.ReadFromUDPAddrPort(buf[:])
			if err != nil {
				serverErr <- err
				return
			}
			if n < 52 || buf[4] != enetAckFlag|enetConnect {
				serverErr <- errDiscovery
				return
			}
			clientSlot := binary.BigEndian.Uint16(buf[8:10])
			cookie := buf[44:48]

			// Send ENet 1.3 VERIFY: incomingSessionID (c[6]) = server outgoing 1,
			// outgoingSessionID (c[7]) = server incoming 2.
			verify := make([]byte, 48)
			timedHeader(verify, clientSlot|uint16(serverOutgoing)<<12)
			copy(verify[4:], buf[4:48])
			verify[4] = enetAckFlag | enetVerify
			binary.BigEndian.PutUint16(verify[6:], 1)
			binary.BigEndian.PutUint16(verify[8:], serverSlot)
			verify[10], verify[11] = serverOutgoing, serverIncoming
			binary.BigEndian.PutUint32(verify[12:], 1400)
			binary.BigEndian.PutUint32(verify[20:], 1)
			copy(verify[44:], cookie)
			if _, err := rawServer.WriteToUDPAddrPort(verify, from); err != nil {
				serverErr <- err
				return
			}

			// Expect client ACK header to carry peer=serverSlot | (serverIncoming<<12).
			n, _, err = rawServer.ReadFromUDPAddrPort(buf[:])
			if err != nil {
				serverErr <- err
				return
			}
			ackHdr := binary.BigEndian.Uint16(buf[:2])
			wantHdr := serverSlot | uint16(serverIncoming)<<12
			if n < 10 || buf[2] != enetAck || ackHdr != wantHdr {
				serverErr <- ErrNotConnected
				return
			}

			// Send a reliable app frame stamped with serverOutgoing=1 and verify client accepts it.
			cipher, err := Encrypt(nil, []byte("asymmetric-ok"), Key)
			if err != nil {
				serverErr <- err
				return
			}
			frame := make([]byte, 8+len(cipher))
			binary.BigEndian.PutUint32(frame[0:4], uint32(len(frame)))
			binary.BigEndian.PutUint32(frame[4:8], CmdSendMsg)
			copy(frame[8:], cipher)
			pkt := make([]byte, 10+len(frame))
			timedHeader(pkt, clientSlot|uint16(serverOutgoing)<<12)
			pkt[4] = enetAckFlag | enetReliable
			pkt[5] = 0
			binary.BigEndian.PutUint16(pkt[6:], 1)
			binary.BigEndian.PutUint16(pkt[8:], uint16(len(frame)))
			copy(pkt[10:], frame)
			_, err = rawServer.WriteToUDPAddrPort(pkt, from)
			serverErr <- err
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := client.Connect(ctx, serverAddr); err != nil {
			t.Fatalf("client Connect failed: %v", err)
		}
		if err := <-serverErr; err != nil {
			t.Fatalf("asymmetric server check failed: %v", err)
		}
		if got := waitEvent(t, gotApp); got != "asymmetric-ok" {
			t.Fatalf("got payload %q, want %q", got, "asymmetric-ok")
		}
	})

	t.Run("inbound server sends ENet 1.3 VERIFY polarity and accepts ACK", func(t *testing.T) {
		connected := make(chan netip.AddrPort, 2)
		server, err := newENetTransport(loopback, 0, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer server.Close()
		server.onConnected = func(remote netip.AddrPort, _ *enetSession) {
			connected <- remote
		}
		go server.readLoop()
		serverAddr := server.localAddr.AddrPort()

		rawClient, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
		if err != nil {
			t.Fatal(err)
		}
		defer rawClient.Close()
		clientAddr := rawClient.LocalAddr().(*net.UDPAddr).AddrPort()

		// Send CONNECT with c[6]=1, c[7]=0 -> server computes outgoing=(1+1)&3=2, incoming=(0+1)&3=1.
		var connPkt [52]byte
		timedHeader(connPkt[:], enetNoPeer)
		connPkt[4], connPkt[5] = enetAckFlag|enetConnect, 255
		binary.BigEndian.PutUint16(connPkt[6:], 1)
		binary.BigEndian.PutUint16(connPkt[8:], 7) // client localSlot
		connPkt[10], connPkt[11] = 1, 0            // distinct hints
		binary.BigEndian.PutUint32(connPkt[12:], 1400)
		binary.BigEndian.PutUint32(connPkt[16:], 65536)
		binary.BigEndian.PutUint32(connPkt[20:], 1)
		binary.BigEndian.PutUint32(connPkt[32:], 5000)
		binary.BigEndian.PutUint32(connPkt[36:], 2)
		binary.BigEndian.PutUint32(connPkt[40:], 2)
		copy(connPkt[44:], []byte{0xde, 0xad, 0xbe, 0xef})
		if _, err := rawClient.WriteToUDPAddrPort(connPkt[:], serverAddr); err != nil {
			t.Fatal(err)
		}

		var buf [512]byte
		_ = rawClient.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, _, err := rawClient.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			t.Fatal(err)
		}
		if n < 48 || buf[4]&15 != enetVerify {
			t.Fatalf("expected VERIFY, got n=%d cmd=%d", n, buf[4]&15)
		}
		verifyHdr := binary.BigEndian.Uint16(buf[:2])
		serverSlot := binary.BigEndian.Uint16(buf[8:10])
		// ENet 1.3: byte 6 is the server's new outgoing ID (connect.incoming+1)
		// and byte 7 its new incoming ID (connect.outgoing+1).
		serverOutgoing := buf[10]
		serverIncoming := buf[11]
		if serverOutgoing != 2 || serverIncoming != 1 {
			t.Fatalf("VERIFY session IDs = (byte6=%d, byte7=%d), want (2, 1)", serverOutgoing, serverIncoming)
		}
		if gotHdrSess := byte(verifyHdr>>12) & 3; gotHdrSess != serverOutgoing {
			t.Fatalf("VERIFY header session = %d, want server outgoing %d", gotHdrSess, serverOutgoing)
		}

		// A libenet client adopts byte 7 as its outgoing ID and stamps it on
		// the ACK; the server accepts it because it equals its incoming ID.
		var ack [10]byte
		binary.BigEndian.PutUint16(ack[:2], serverSlot|uint16(serverIncoming)<<12)
		ack[2], ack[3] = enetAck, 255
		binary.BigEndian.PutUint16(ack[4:6], 1)
		binary.BigEndian.PutUint16(ack[6:8], 1)
		copy(ack[8:10], buf[2:4])
		if _, err := rawClient.WriteToUDPAddrPort(ack[:], serverAddr); err != nil {
			t.Fatal(err)
		}

		if got := waitEvent(t, connected); got != clientAddr {
			t.Fatalf("onConnected = %v, want %v", got, clientAddr)
		}
	})
}

func TestENetReliableRetrySurvivesTransientPacketLoss(t *testing.T) {
	rawServer, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
	if err != nil {
		t.Fatal(err)
	}
	defer rawServer.Close()
	serverAddr := rawServer.LocalAddr().(*net.UDPAddr).AddrPort()

	client, err := newENetTransport(loopback, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	go client.readLoop()

	done := make(chan error, 1)
	go func() {
		var buf [2048]byte
		_ = rawServer.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, from, err := rawServer.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			done <- err
			return
		}
		clientSlot := binary.BigEndian.Uint16(buf[8:10])
		cookie := buf[44:48]

		verify := make([]byte, 48)
		timedHeader(verify, clientSlot)
		copy(verify[4:], buf[4:48])
		verify[4] = enetAckFlag | enetVerify
		binary.BigEndian.PutUint16(verify[6:], 1)
		binary.BigEndian.PutUint16(verify[8:], 5) // server slot
		verify[10], verify[11] = 0, 0
		binary.BigEndian.PutUint32(verify[12:], 1400)
		binary.BigEndian.PutUint32(verify[20:], 1)
		copy(verify[44:], cookie)
		if _, err := rawServer.WriteToUDPAddrPort(verify, from); err != nil {
			done <- err
			return
		}
		// Read client's ACK for VERIFY, then drop the first 3 reliable frames
		// (exceeding the legacy 1.55s timeout) and ACK only the 4th attempt.
		reliableSeen := 0
		for reliableSeen < 4 {
			n, _, err = rawServer.ReadFromUDPAddrPort(buf[:])
			if err != nil {
				done <- err
				return
			}
			if n < 6 {
				continue
			}
			hdr := binary.BigEndian.Uint16(buf[:2])
			off := 2
			if hdr&enetTimed != 0 {
				off = 4
			}
			if off+4 > n || buf[off]&15 != enetReliable {
				continue
			}
			reliableSeen++
			if reliableSeen < 4 {
				continue
			}
			var ack [10]byte
			binary.BigEndian.PutUint16(ack[:2], clientSlot)
			ack[2], ack[3] = enetAck, buf[off+1]
			copy(ack[4:6], buf[off+2:off+4])
			copy(ack[6:8], buf[off+2:off+4])
			copy(ack[8:10], buf[2:4])
			_, err = rawServer.WriteToUDPAddrPort(ack[:], from)
			done <- err
			return
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Connect(ctx, serverAddr); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	if err := client.SendAppCommand(serverAddr, CmdHeartbeat, []byte(`<X_HEARTBEAT docver="1" />`)); err != nil {
		t.Fatalf("SendAppCommand failed across 3 dropped attempts: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("server loop failed: %v", err)
	}
	if !client.connected(serverAddr) {
		t.Fatal("session was unexpectedly dropped after transient packet loss")
	}
}

func TestSendHeartbeatDropsSessionOnTimeoutWithoutSequenceGap(t *testing.T) {
	oldRetries := enetHeartbeatRetries
	enetHeartbeatRetries = []time.Duration{20 * time.Millisecond, 20 * time.Millisecond, 20 * time.Millisecond}
	defer func() { enetHeartbeatRetries = oldRetries }()

	rawServer, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer rawServer.Close()
	serverAddr := rawServer.LocalAddr().(*net.UDPAddr).AddrPort()

	lost := make(chan netip.AddrPort, 1)
	client, err := newENetTransport(netip.MustParseAddr("127.0.0.1"), 0,
		func(netip.AddrPort, uint32, []byte) {},
		func(addr netip.AddrPort) { lost <- addr })
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	client.diag = new(netdiag.Recorder)
	go client.readLoop()

	go func() {
		var buf [4096]byte
		_ = rawServer.SetReadDeadline(time.Now().Add(3 * time.Second))
		n, from, err := rawServer.ReadFromUDPAddrPort(buf[:])
		if err != nil || n < 48 {
			return
		}
		clientSlot := binary.BigEndian.Uint16(buf[8:10])
		verify := make([]byte, 48)
		timedHeader(verify, clientSlot)
		copy(verify[4:], buf[4:48])
		verify[4] = enetAckFlag | enetVerify
		binary.BigEndian.PutUint16(verify[6:], 1)
		binary.BigEndian.PutUint16(verify[8:], 5)
		verify[10], verify[11] = 0, 0
		binary.BigEndian.PutUint32(verify[12:], 1400)
		binary.BigEndian.PutUint32(verify[20:], 1)
		copy(verify[44:], buf[44:48])
		_, _ = rawServer.WriteToUDPAddrPort(verify, from)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Connect(ctx, serverAddr); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	// Exhausting single-frame retries must immediately drop the session so
	// channel 0 never continues with a missing sequence number K.
	if err := client.SendHeartbeat(serverAddr, []byte(`<X_HEARTBEAT docver="1" />`)); err == nil {
		t.Fatal("expected unacked heartbeat to return timeout error")
	}
	if report := client.diag.Report().String(); !strings.Contains(report, "hb_timeout=1") || !strings.Contains(report, "retry=") || strings.Contains(report, "reliable_timeout=") {
		t.Fatal(report)
	}
	if client.connected(serverAddr) {
		t.Fatal("session stayed connected after reliable heartbeat timed out (would leave sequence gap)")
	}
	select {
	case addr := <-lost:
		if addr != serverAddr {
			t.Fatalf("lost addr = %s, want %s", addr, serverAddr)
		}
	case <-time.After(time.Second):
		t.Fatal("expected onLost callback after heartbeat timeout")
	}
}

func TestRunHeartbeatSweepDoesNotStarveHealthyPeerBehindDeadPeers(t *testing.T) {
	oldRetries := enetHeartbeatRetries
	enetHeartbeatRetries = []time.Duration{150 * time.Millisecond, 150 * time.Millisecond, 150 * time.Millisecond}
	defer func() { enetHeartbeatRetries = oldRetries }()

	client, err := newENetTransport(netip.MustParseAddr("127.0.0.1"), 0,
		func(netip.AddrPort, uint32, []byte) {}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	go client.readLoop()

	healthyGot := make(chan struct{}, 1)
	healthyServer, err := newENetTransport(netip.MustParseAddr("127.0.0.1"), 0,
		func(_ netip.AddrPort, kind uint32, _ []byte) {
			if kind == CmdHeartbeat {
				select {
				case healthyGot <- struct{}{}:
				default:
				}
			}
		}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer healthyServer.Close()
	go healthyServer.readLoop()

	healthyAddr := healthyServer.localAddr.AddrPort()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Connect(ctx, healthyAddr); err != nil {
		t.Fatalf("connect healthy peer: %v", err)
	}

	// Place 40 dead (unacked) active sessions ahead of the 1 healthy peer.
	// With coupled ACK-wait slots (16), 40 dead peers would delay the healthy
	// peer by >900ms; decoupled launch pacing must deliver within ~250ms.
	targets := make([]netip.AddrPort, 0, 41)
	client.mu.Lock()
	for i := range 40 {
		dead := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(40000+i))
		client.sessions[dead] = &enetSession{
			target:    dead,
			localSlot: uint16(i + 100),
			active:    true,
			ready:     make(chan struct{}),
			done:      make(chan struct{}),
			lastSeen:  time.Now(),
			mtu:       1400,
			pending:   make(map[fragmentKey]chan struct{}),
			fragments: make(map[fragmentKey]*enetFragments),
		}
		targets = append(targets, dead)
	}
	client.mu.Unlock()
	targets = append(targets, healthyAddr)

	svcCtx, svcCancel := context.WithCancel(context.Background())
	defer svcCancel()
	svc := &Service{
		ctx:          svcCtx,
		cancel:       svcCancel,
		enet:         client,
		heartbeating: make(map[netip.AddrPort]bool),
	}

	start := time.Now()
	svc.runHeartbeatSweep(targets)
	select {
	case <-healthyGot:
		if elapsed := time.Since(start); elapsed > 400*time.Millisecond {
			t.Fatalf("healthy peer waited %v behind dead peers (starved by ACK waits)", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("healthy peer never received heartbeat behind dead peers")
	}
	// Cancel sweep and wait for all spawned heartbeat goroutines to exit before
	// deferred cleanup restores enetHeartbeatRetries (prevents -race failure).
	svcCancel()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		svc.mu.Lock()
		remaining := len(svc.heartbeating)
		svc.mu.Unlock()
		if remaining == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
}
