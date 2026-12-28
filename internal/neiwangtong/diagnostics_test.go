package neiwangtong

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"goim/internal/netdiag"
)

func TestACKWhileCallbackBlocked(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	server, err := newENetTransport(loopback, 0, func(netip.AddrPort, uint32, []byte) { close(entered); <-release }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	defer close(release)
	server.diag = new(netdiag.Recorder)
	go server.readLoop()
	client, err := newENetTransport(loopback, 0, func(netip.AddrPort, uint32, []byte) {}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	go client.readLoop()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	target := server.localAddr.AddrPort()
	if err := client.Connect(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := client.SendAppCommand(target, CmdSendMsg, []byte("block")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := server.sendAppCommand(client.localAddr.AddrPort(), CmdHeartbeat, []byte("ping"), []time.Duration{time.Second}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(server.diag.Report().String(), "fast_ack=") {
		t.Fatal("ACK waited on application callback")
	}
}

func TestDropRechecksLateACKAndExpiry(t *testing.T) {
	tr, err := newENetTransport(loopback, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	tr.diag = new(netdiag.Recorder)
	s := tr.session(tr.localAddr.AddrPort(), true)
	s.activateLocked()
	keys := []fragmentKey{{channel: 0, start: 1}}
	if !tr.drop(s, netdiag.HeartbeatTimeout, time.Time{}, keys) {
		t.Fatal("late ACK lost")
	}
	tr.drop(s, netdiag.Expired, time.Now().Add(-time.Second), nil)
	if s.closed {
		t.Fatal("fresh session closed")
	}
	s.pending[keys[0]] = make(chan struct{}, 1)
	tr.drop(s, netdiag.ReliableTimeout, time.Time{}, keys)
	tr.drop(s, netdiag.RemoteDisconnect, time.Time{}, nil)
	report := tr.diag.Report().String()
	if !strings.Contains(report, "reliable_timeout=1") || strings.Contains(report, "disconnect=") || strings.Contains(report, "hb_timeout=") {
		t.Fatal(report)
	}
}

func TestBroadcastCacheSelectionChange(t *testing.T) {
	name := "other"
	s := &Service{cfg: Config{Interface: func() string { return name }, Diagnostics: new(netdiag.Recorder)}}
	peer := netip.MustParseAddr("192.0.2.1")
	want := netip.MustParseAddr("192.0.2.255")
	s.broadcasts = broadcastCache{name: name, until: time.Now().Add(time.Minute), routes: []broadcastRoute{{netip.PrefixFrom(peer, 24), want}}}
	if s.broadcastFor(peer) != want {
		t.Fatal("missed warm broadcast route")
	}
	name = "missing-adapter-for-test"
	if s.broadcastFor(peer) == want || !strings.Contains(s.cfg.Diagnostics.Report().String(), "adapter_change=") {
		t.Fatal("stale broadcast route")
	}
}
