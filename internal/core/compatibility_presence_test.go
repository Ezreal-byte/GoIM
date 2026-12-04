package core

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

func TestNativeHandshakeRetiresRemoteLegacyLoginAndReseedsOnRebind(t *testing.T) {
	n := testNode(t, "GoIM presence")
	legacyCfg := domain.CompatibilityConfig{Enabled: true, Port: freeCompatibilityPort(t)}
	nativeCfg := domain.CompatibilityConfig{Enabled: true, Port: freeCompatibilityPort(t)}
	for transport, cfg := range map[string]domain.CompatibilityConfig{legacyIPMSG: legacyCfg, transportNWT: nativeCfg} {
		if err := n.setCompatibility(transport, cfg); err != nil {
			t.Fatal(err)
		}
	}
	remoteIP := netip.MustParseAddr("127.0.0.2")
	legacy, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(remoteIP, 0)))
	if err != nil {
		t.Skipf("secondary loopback unavailable: %v", err)
	}
	defer legacy.Close()
	send := func(command int) {
		t.Helper()
		_, err := legacy.WriteToUDP([]byte(fmt.Sprintf("1@shiyeline:1:stock:remote:%d:Stock", command)),
			&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: legacyCfg.Port})
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func(want int) {
		t.Helper()
		legacy.SetReadDeadline(time.Now().Add(3 * time.Second))
		var packet [4096]byte
		count, _, err := legacy.ReadFromUDP(packet[:])
		if err != nil {
			t.Fatal(err)
		}
		fields := strings.SplitN(string(packet[:count]), ":", 6)
		if len(fields) < 5 {
			t.Fatalf("invalid reply: %q", packet[:count])
		}
		command, err := strconv.Atoi(fields[4])
		if err != nil || command&0xff != want {
			t.Fatalf("command=%d, want %d: %q", command, want, packet[:count])
		}
	}
	send(1)
	read(3) // A discovery announcement alone has not completed a native handshake.
	remoteCfg := neiwangtong.Config{ID: [16]byte{21}, Name: "Stock",
		BindIP: remoteIP, DisableBroadcast: true, DiscoveryPort: freeCompatibilityPort(t),
		ControlPort: int(neiwangtong.ControlPort), TransferPort: freeCompatibilityPort(t)}
	remote, err := neiwangtong.Start(remoteCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	n.mu.Lock()
	local := n.neiwangtong
	n.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	peer, err := local.ProbePeer(ctx, netip.AddrPortFrom(remoteIP, uint16(remoteCfg.DiscoveryPort)), remoteCfg.ControlPort, remoteCfg.TransferPort)
	if err != nil {
		t.Fatal(err)
	}
	read(2)
	eventually(t, "native peer online", func() bool { return n.Snapshot().Peer(peer.ID).Online })
	send(1)
	read(2)
	// Recreating only the IPMSG adapter must inherit the established native route.
	legacyCfg.Enabled = false
	if err := n.setCompatibility(legacyIPMSG, legacyCfg); err != nil {
		t.Fatal(err)
	}
	read(2) // Shutdown withdraws the old service login too.
	legacyCfg.Enabled = true
	if err := n.setCompatibility(legacyIPMSG, legacyCfg); err != nil {
		t.Fatal(err)
	}
	send(1)
	read(2)
	// Disabling native compatibility must not leave a permanent legacy ban.
	nativeCfg.Enabled = false
	if err := n.setCompatibility(transportNWT, nativeCfg); err != nil {
		t.Fatal(err)
	}
	send(1)
	read(3)
}
