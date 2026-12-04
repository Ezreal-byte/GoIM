//go:build windows

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"testing"
	"time"

	"goim/internal/ipmsg"
	"goim/internal/neiwangtong"
)

func TestWindowsStockNativePresencePreference(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("GOIM_NWT_STOCK") == "" {
		t.Skip("isolated Windows stock runner")
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	bind, remote := netip.MustParseAddr("198.18.0.2"), netip.MustParseAddr("198.18.0.1")
	name := fmt.Sprintf("GoIM presence QA %x", id[:4])
	acks := make(chan uint64, 1)
	native, err := neiwangtong.Start(neiwangtong.Config{ID: id, GoIM: true, Profile: neiwangtong.Peer{Name: name},
		BindIP: bind, DiscoveryPort: 19011, ControlPort: 19012, RemoteControlPort: 9012, TransferPort: 0x4a4a,
		DisableBroadcast: true, AllowRemote: func(ap netip.AddrPort) bool { return ap.Addr() == remote },
		Callbacks: neiwangtong.Callbacks{TextAcknowledged: func(_ string, packet uint64) {
			select {
			case acks <- packet:
			default:
			}
		}}})
	if err != nil {
		t.Fatal(err)
	}
	defer native.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	legacy, err := ipmsg.Start(ipmsg.Config{Host: "goim-presence-qa", User: name, Name: name,
		BindIP: bind, Port: 2425, DisableBroadcast: true})
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	compat, err := legacy.Probe(ctx, netip.AddrPortFrom(remote, 2425))
	if err != nil || !compat.Neiwangtong {
		t.Fatalf("initial stock legacy discovery: peer=%+v err=%v", compat, err)
	}
	peer, err := native.ProbePeer(ctx, netip.AddrPortFrom(remote, 9011), 9012, 9013)
	if err != nil {
		t.Fatal(err)
	}
	if peer.GoIM || peer.Version != "3.4.3055" {
		t.Fatalf("unexpected stock peer: %+v", peer)
	}
	legacy.SetNativePeers([]netip.Addr{remote})
	compat, err = legacy.Probe(ctx, netip.AddrPortFrom(remote, 2425))
	if !errors.Is(err, ipmsg.ErrNativePreferred) || !compat.Neiwangtong {
		t.Fatalf("stock legacy login must stay retired after the native handshake: peer=%+v err=%v", compat, err)
	}
	if err := native.SendTextWithID(peer.ID, 201, "Native presence preference QA"); err != nil {
		t.Fatal(err)
	}
	select {
	case packet := <-acks:
		if packet != 201 {
			t.Fatalf("unexpected native receipt %d", packet)
		}
	case <-ctx.Done():
		t.Fatal("stock did not acknowledge the native message:", ctx.Err())
	}
	t.Log("Official 3.4.3055 completed legacy discovery and native handshake; the legacy login was withdrawn, a repeated legacy probe was suppressed, and the native message was acknowledged")
}
