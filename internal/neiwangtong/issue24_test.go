package neiwangtong

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"
)

// Long-running stock 3.4.3055 clients embed raw C0 control bytes (seen:
// U+0003) inside X_HANDSHARK profile fields. A strict XML decoder rejected
// every such profile, so no stock contact ever came online (issue #24).
func TestHandsharkWithControlCharactersIsAccepted(t *testing.T) {
	raw := []byte("<X_HANDSHARK docver=\"1\">\r\n<FEATURE><MAJOR>3</MAJOR><MINOR>4</MINOR><BUILD>3055</BUILD></FEATURE>\r\n" +
		"<INFO><NAME>原版\x03测试</NAME><GROUP>Default</GROUP><DEPARTMENT>研发\x03测试\x1f</DEPARTMENT><STATUS>0</STATUS></INFO>" +
		"<NET><FILE_TRAN_TCP_PORT>13603</FILE_TRAN_TCP_PORT></NET></X_HANDSHARK>\x00")
	hs, err := ParseHandshark(raw)
	if err != nil {
		t.Fatalf("stock profile with control characters rejected: %v", err)
	}
	if hs.Info.Name != "原版 测试" || hs.Info.Department != "研发 测试 " || !validWireProfile(hs.Info) {
		t.Fatalf("unexpected profile: %+v", hs.Info)
	}
	if hs.Features.Build != 3055 {
		t.Fatalf("features lost: %+v", hs.Features)
	}
}

func TestSanitizeNativeXMLKeepsValidInput(t *testing.T) {
	in := []byte("<A>中文\t\r\n</A>")
	if out := sanitizeNativeXML(in); &out[0] != &in[0] {
		t.Fatal("clean input was copied")
	}
}

// Stock 3.4.3055 opens its own ENet session from the source port named in
// its discovery trailer and can send X_HANDSHARK + X_READY only there.
func TestProfileFromAdvertisedENetSourcePort(t *testing.T) {
	peers := make(chan Peer, 8)
	s, err := Start(Config{
		Name: "Receiver", BindIP: loopback, DisableBroadcast: true,
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"), TransferPort: freePort(t, "tcp"),
		Callbacks: Callbacks{Peer: func(p Peer) { peers <- p }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	control := netip.AddrPortFrom(loopback, 9012)
	source := netip.AddrPortFrom(loopback, 53928)
	id, ok := s.recordDiscovery(Discovery{ID: [16]byte{24}, Trailer: source.Port()},
		netip.AddrPortFrom(loopback, 9011), control, AvatarPort)
	if !ok {
		t.Fatal("could not record discovery")
	}
	// A different port that was never advertised must stay unattributed.
	s.onENetCommand(netip.AddrPortFrom(loopback, 53929), CmdHandshark,
		[]byte(`<X_HANDSHARK docver="1"><INFO><NAME>Impostor</NAME></INFO></X_HANDSHARK>`))
	s.onENetCommand(source, CmdHandshark,
		[]byte(`<X_HANDSHARK docver="1"><FEATURE><MAJOR>3</MAJOR><MINOR>4</MINOR><BUILD>3055</BUILD></FEATURE><INFO><NAME>存量内网通</NAME><STATUS>0</STATUS></INFO></X_HANDSHARK>`))
	p := waitEvent(t, peers)
	if p.ID != id || !p.Online || p.Name != "存量内网通" || p.Version != "3.4.3055" {
		t.Fatalf("unexpected peer: %+v", p)
	}
	select {
	case extra := <-peers:
		t.Fatalf("unadvertised port produced a peer: %+v", extra)
	default:
	}
}

const issue24Profile = "<X_HANDSHARK docver=\"1\"><FEATURE><MAJOR>3</MAJOR><MINOR>4</MINOR><BUILD>3055</BUILD></FEATURE>" +
	"<INFO><NAME>存量\x03内网通</NAME><GROUP>Default</GROUP><STATUS>0</STATUS></INFO></X_HANDSHARK>"

// stockClient models one stock 3.4.3055 instance: a main control transport
// (9012) and its own outbound transport from the trailer port.
type stockClient struct {
	main, outbound *ENetTransport
	id             [16]byte
}

func startStockClient(t *testing.T, id [16]byte) *stockClient {
	t.Helper()
	c := &stockClient{id: id}
	var err error
	c.main, err = newENetTransport(loopback, 0, func(remote netip.AddrPort, kind uint32, _ []byte) {
		if kind == CmdHandshark {
			go func() {
				_ = c.main.SendAppCommand(remote, CmdHandshark, []byte(issue24Profile))
				_ = c.main.SendAppCommand(remote, CmdReady, formatReady(keyForDiscovery(id)))
			}()
		}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.main.Close() })
	go c.main.readLoop()
	c.outbound, err = newENetTransport(loopback, 0, func(netip.AddrPort, uint32, []byte) {}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.outbound.Close() })
	go c.outbound.readLoop()
	return c
}

func (c *stockClient) card(kind DiscoveryKind) Discovery {
	return Discovery{Kind: kind, ID: c.id, Broadcast: loopback,
		ControlPort: uint16(c.main.localAddr.Port), Trailer: uint16(c.outbound.localAddr.Port)}
}

// dialProfile opens the stock client's own session to svc and sends the
// optional type-4 card, the control-byte profile and X_READY on it.
func (c *stockClient) dialProfile(t *testing.T, svc *Service, withCard bool) netip.AddrPort {
	t.Helper()
	target := netip.AddrPortFrom(loopback, uint16(svc.cfg.ControlPort))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.outbound.Connect(ctx, target); err != nil {
		t.Fatal(err)
	}
	if withCard {
		packet, _ := c.card(ControlProfile).MarshalBinary()
		if err := c.outbound.SendAppCommand(target, uint32(ControlProfile), packet); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.outbound.SendAppCommand(target, CmdHandshark, []byte(issue24Profile)); err != nil {
		t.Fatal(err)
	}
	if err := c.outbound.SendAppCommand(target, CmdReady, formatReady(keyForDiscovery(c.id))); err != nil {
		t.Fatal(err)
	}
	return c.outbound.localAddr.AddrPort()
}

func startIssue24Service(t *testing.T, remoteControl int, peers chan Peer) *Service {
	t.Helper()
	svc, err := Start(Config{
		Name: "KylinGoIM", BindIP: loopback, DisableBroadcast: true, ID: [16]byte{0x24, 1},
		DiscoveryPort: freePort(t, "udp"), ControlPort: freePort(t, "udp"),
		RemoteControlPort: remoteControl, TransferPort: freePort(t, "tcp"),
		Callbacks: Callbacks{Peer: func(p Peer) { peers <- p }},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return svc
}

func waitPeerState(t *testing.T, peers <-chan Peer, id string, online bool) Peer {
	t.Helper()
	for {
		p := waitEvent(t, peers)
		if p.ID == id && p.Online == online {
			return p
		}
	}
}

func (s *Service) peerControl(id string) (netip.AddrPort, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.peers[id]
	return p.control, p.peer.Online
}

// Issue #24 end to end: the stock client announces on 9011, dials us from its
// trailer port with a control-byte profile and also answers on 9012. Closing
// one session keeps the contact online; X_QUIT takes it offline.
func TestStockClientTrailerSessionComesOnline(t *testing.T) {
	stock := startStockClient(t, [16]byte{0x24, 2})
	peers := make(chan Peer, 32)
	svc := startIssue24Service(t, stock.main.localAddr.Port, peers)
	id := keyForDiscovery(stock.id)

	disc, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback, 0)))
	if err != nil {
		t.Fatal(err)
	}
	defer disc.Close()
	announce, _ := stock.card(Announce).MarshalBinary()
	if _, err := disc.WriteToUDPAddrPort(announce, netip.AddrPortFrom(loopback, uint16(svc.cfg.DiscoveryPort))); err != nil {
		t.Fatal(err)
	}
	mainControl := netip.AddrPortFrom(loopback, uint16(stock.main.localAddr.Port))
	waitPeerState(t, peers, id, true)
	source := stock.dialProfile(t, svc, false)

	// Both sessions end up verified for the same contact.
	deadline := time.Now().Add(3 * time.Second)
	for {
		svc.mu.Lock()
		both := svc.verified[source] == id && svc.verified[mainControl] == id
		svc.mu.Unlock()
		if both {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("stock trailer and 9012 sessions were not both verified")
		}
		time.Sleep(20 * time.Millisecond)
	}
	current, _ := svc.peerControl(id)
	other := source
	if current == source {
		other = mainControl
	}

	// Closing the current session must not take the contact offline.
	svc.enet.dropTarget(current)
	if control, online := svc.peerControl(id); !online || control != other {
		t.Fatalf("after closing %s: control=%s online=%t, want %s online", current, control, online, other)
	}
	select {
	case p := <-peers:
		if p.ID == id && !p.Online {
			t.Fatal("closing one stock session reported the contact offline")
		}
	case <-time.After(200 * time.Millisecond):
	}

	// A real X_QUIT on the surviving session ends the contact.
	sender := stock.main
	if other == source {
		sender = stock.outbound
	}
	if err := sender.SendAppCommand(netip.AddrPortFrom(loopback, uint16(svc.cfg.ControlPort)), CmdQuit, []byte(`<X_QUIT docver="1"/>`)); err != nil {
		t.Fatal(err)
	}
	waitPeerState(t, peers, id, false)
}

// The stock client's own session can carry its card and profile before its
// 9011 discovery reaches us.
func TestStockProfileBeforeDiscoveryComesOnline(t *testing.T) {
	stock := startStockClient(t, [16]byte{0x24, 3})
	peers := make(chan Peer, 32)
	svc := startIssue24Service(t, stock.main.localAddr.Port, peers)
	// Keep 9012 silent so only the stock client's own session can verify it.
	_ = stock.main.Close()
	source := stock.dialProfile(t, svc, true)
	p := waitPeerState(t, peers, keyForDiscovery(stock.id), true)
	if p.Name != "存量 内网通" || p.Version != "3.4.3055" || p.Address != source.String() {
		t.Fatalf("unexpected peer: %+v", p)
	}
}
