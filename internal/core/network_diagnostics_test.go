package core

import (
	"net"
	"strings"
	"testing"
	"time"

	"goim/internal/domain"
)

func TestOnlyLivenessDoesNotScheduleStoreWrite(t *testing.T) {
	n, err := New(Options{DataDir: t.TempDir(), Listen: "127.0.0.1:0", DisableDiscovery: true, DisableCompatibility: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	p := domain.Peer{ID: "native", Name: "test", Online: true, Presence: domain.PresenceOnline, Transport: transportNWT, ClientType: domain.ClientNeiwangtong}
	n.observeCompatibilityPeer(p)
	if err := n.durable(func(*persisted) []pending { return nil }); err != nil {
		t.Fatal(err)
	}
	p.Online = false
	n.observeCompatibilityPeer(p)
	p.Online = true
	n.observeCompatibilityPeer(p)
	n.mu.Lock()
	dirty := n.compatDirty || n.compatSaveTimer != nil
	n.mu.Unlock()
	if dirty {
		t.Fatal("liveness-only updates scheduled a write")
	}
	n.sampleNetwork()
	if report := n.NetworkDiagnostics().String(); !strings.Contains(report, "nwt=1") || !strings.Contains(report, "volatile=") {
		t.Fatal(report)
	}
	p.Name = "renamed"
	n.observeCompatibilityPeer(p)
	n.mu.Lock()
	dirty = n.compatDirty
	n.mu.Unlock()
	if !dirty {
		t.Fatal("profile change was not saved")
	}
}

func TestSelectedNetworkCacheInvalidated(t *testing.T) {
	n := new(Node)
	n.data.State.Settings.Network = "missing-interface-for-test"
	n.interfaceCache.name = n.data.State.Settings.Network
	n.interfaceCache.until = time.Now().Add(time.Minute)
	n.interfaceCache.addresses = []net.Addr{&net.IPNet{IP: net.IPv4(192, 0, 2, 5), Mask: net.CIDRMask(24, 32)}}
	remote := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 10), Port: 9012}
	if !n.allowedRemote(remote) {
		t.Fatal("selected subnet missed")
	}
	n.invalidateNetworkCaches()
	if n.allowedRemote(remote) {
		t.Fatal("vanished adapter allowed a peer")
	}
	n.data.State.Settings.Network = "auto"
	if !n.allowedRemote(remote) {
		t.Fatal("automatic selection retained an old filter")
	}
}
