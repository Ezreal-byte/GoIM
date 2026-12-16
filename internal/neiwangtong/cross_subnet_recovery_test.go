package neiwangtong

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"
)

func testFreeUDPPort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	port := c.LocalAddr().(*net.UDPAddr).Port
	_ = c.Close()
	return port
}

func testFreeTCPPort(t *testing.T) int {
	t.Helper()
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port
}

func TestProbeDiscoveryReconnectsWithoutBroadcast(t *testing.T) {
	p1, p2, p3 := testFreeUDPPort(t), testFreeUDPPort(t), testFreeTCPPort(t)
	q1, q2, q3 := testFreeUDPPort(t), testFreeUDPPort(t), testFreeTCPPort(t)

	onlineA := make(chan Peer, 4)
	onlineB := make(chan Peer, 4)
	receivedA := make(chan string, 4)
	receivedB := make(chan string, 4)

	svcA, err := Start(Config{
		ID:                [16]byte{0x11, 0x22, 0x33, 0x44},
		Name:              "GoIM-Linux",
		GoIM:              true,
		DiscoveryPort:     p1,
		ControlPort:       p2,
		RemoteControlPort: q2,
		TransferPort:      p3,
		BindIP:            netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast:  true,
		Callbacks: Callbacks{
			Peer: func(p Peer) {
				if p.Online {
					select {
					case onlineA <- p:
					default:
					}
				}
			},
			Text: func(_ string, _ uint64, text string) {
				receivedA <- text
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svcA.Close()

	svcB, err := Start(Config{
		ID:                [16]byte{0x55, 0x66, 0x77, 0x88},
		Name:              "Stock-Win-CrossSubnet",
		DiscoveryPort:     q1,
		ControlPort:       q2,
		RemoteControlPort: p2,
		TransferPort:      q3,
		BindIP:            netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast:  true,
		Callbacks: Callbacks{
			Peer: func(p Peer) {
				if p.Online {
					select {
					case onlineB <- p:
					default:
					}
				}
			},
			Text: func(_ string, _ uint64, text string) {
				receivedB <- text
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svcB.Close()

	// Cross-subnet unicast discovery probe (no broadcast).
	svcA.ProbeDiscovery(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(q1)))

	var peerB Peer
	select {
	case peerB = <-onlineA:
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for cross-subnet peer to come online on A via ProbeDiscovery")
	}
	select {
	case <-onlineB:
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for cross-subnet peer to come online on B via ProbeDiscovery")
	}

	if err := svcA.SendTextConfirmed(context.Background(), peerB.ID, 1, "m1", "hello cross-subnet", time.Now()); err != nil {
		t.Fatalf("send A->B failed: %v", err)
	}
	select {
	case got := <-receivedB:
		if got != "hello cross-subnet" {
			t.Fatalf("unexpected A->B text: %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for A->B text")
	}

	if err := svcB.SendTextConfirmed(context.Background(), svcA.selfID, 1, "m2", "reply cross-subnet", time.Now()); err != nil {
		t.Fatalf("send B->A failed: %v", err)
	}
	select {
	case got := <-receivedA:
		if got != "reply cross-subnet" {
			t.Fatalf("unexpected B->A text: %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for B->A text")
	}
}

func TestUnknownENetPeerTriggersReverseDiscovery(t *testing.T) {
	discPort, ctrlPort, tcpPort := testFreeUDPPort(t), testFreeUDPPort(t), testFreeTCPPort(t)
	remoteCtrlPort := testFreeUDPPort(t)

	// Listen on a separate socket for the reverse discovery Announce.
	// Bind Service A's DiscoveryPort to a known port where our spy listens?
	// Instead, bind Service A on discPort and have spy listen on a second
	// port, then verify probeUnknownRemote rate-limiting and packet emission.
	spyConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer spyConn.Close()
	spyPort := spyConn.LocalAddr().(*net.UDPAddr).Port

	svcA, err := Start(Config{
		ID:                [16]byte{0x91, 0x92, 0x93, 0x94},
		Name:              "GoIM-Restarted",
		GoIM:              true,
		DiscoveryPort:     discPort,
		ControlPort:       ctrlPort,
		RemoteControlPort: remoteCtrlPort,
		TransferPort:      tcpPort,
		BindIP:            netip.MustParseAddr("127.0.0.1"),
		DisableBroadcast:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svcA.Close()

	// Point svcA's configured discovery port at spyPort so we can observe the
	// reverse unicast discovery packet on 127.0.0.1 without port conflict.
	svcA.cfg.DiscoveryPort = spyPort

	unknownRemote := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(remoteCtrlPort))
	// Simulate an unknown peer sending CmdSendMsg right after GoIM restarted.
	svcA.onENetCommand(unknownRemote, CmdSendMsg, []byte(`<X_SEND_MSG />`))

	_ = spyConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var buf [discoverySize + 16]byte
	n, _, err := spyConn.ReadFromUDPAddrPort(buf[:])
	if err != nil {
		t.Fatalf("expected reverse unicast discovery Announce for unknown ENet peer, got error: %v", err)
	}
	d, err := ParseDiscovery(buf[:n])
	if err != nil || d.Kind != Announce || d.ID != svcA.cfg.ID {
		t.Fatalf("unexpected reverse discovery packet: d=%+v err=%v", d, err)
	}

	// Second call within reverseProbeCooldown must be rate-limited.
	svcA.onENetCommand(unknownRemote, CmdSendMsg, []byte(`<X_SEND_MSG />`))
	_ = spyConn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	if n2, _, err := spyConn.ReadFromUDPAddrPort(buf[:]); err == nil {
		t.Fatalf("expected reverse probe to be rate-limited, but got %d bytes", n2)
	}
}
