package core

import (
	"os"
	"path/filepath"
	"testing"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

func TestNeiwangtongDirectSendStartsOnlyTheMatchingPendingOffer(t *testing.T) {
	n := testNode(t, "direct fixture")
	const peer, other = "11111111111111111111111111111111", "22222222222222222222222222222222"
	n.receiveNeiwangtongPeer(neiwangtong.Peer{ID: peer, Name: "sender", Online: true})
	n.receiveNeiwangtongPeer(neiwangtong.Peer{ID: other, Name: "other", Online: true})
	n.receiveNeiwangtongFile(peer, neiwangtong.XMLSendFile{TaskID: 7, FileID: 70000, Size: 12, Name: "report.txt"})
	n.receiveNeiwangtongFile(peer, neiwangtong.XMLSendFile{TaskID: 8, FileID: 70001, Size: nativeDirectLimit + 1, Name: "huge.iso"})

	transfer := func(task string) domain.Transfer {
		for _, t := range n.Snapshot().Transfers {
			if t.RemotePacket == task {
				return t
			}
		}
		return domain.Transfer{}
	}
	n.receiveNeiwangtongDirect(other, 7)
	n.receiveNeiwangtongDirect(peer, 99)
	if got := transfer("7"); got.Status != "offered" || got.DirectDelivery {
		t.Fatalf("a request from another peer or for another task started the download: %+v", got)
	}
	n.receiveNeiwangtongDirect(peer, 8)
	if got := transfer("8"); got.Status != "offered" || got.DirectDelivery {
		t.Fatalf("a file over the direct limit was saved without a click: %+v", got)
	}
	n.receiveNeiwangtongDirect(peer, 7)
	if got := transfer("7"); got.Status == "offered" || !got.DirectDelivery {
		t.Fatalf("the matching direct request did not start the download: %+v", got)
	}
}

func TestNeiwangtongDirectSendHonorsTheSwitchAndRunningTotal(t *testing.T) {
	n := testNode(t, "direct limits")
	const peer = "11111111111111111111111111111111"
	n.receiveNeiwangtongPeer(neiwangtong.Peer{ID: peer, Name: "sender", Online: true})
	n.receiveNeiwangtongFile(peer, neiwangtong.XMLSendFile{TaskID: 1, FileID: 70010, Size: nativeDirectLimit - 10, Name: "a.bin"})
	n.receiveNeiwangtongFile(peer, neiwangtong.XMLSendFile{TaskID: 2, FileID: 70011, Size: 20, Name: "b.bin"})
	if err := n.change(func(s *domain.State) {
		s.Settings.DisableNativeDirectReceive = true
	}); err != nil {
		t.Fatal(err)
	}
	n.receiveNeiwangtongDirect(peer, 2)
	if got := n.Snapshot().Transfers[1]; got.Status != "offered" {
		t.Fatalf("direct delivery ran with the switch off: %+v", got)
	}
	if err := n.change(func(s *domain.State) {
		s.Settings.DisableNativeDirectReceive = false
		s.Transfers[0].Status, s.Transfers[0].DirectDelivery = "transferring", true
	}); err != nil {
		t.Fatal(err)
	}
	n.receiveNeiwangtongDirect(peer, 2)
	if got := n.Snapshot().Transfers[1]; got.Status != "offered" {
		t.Fatalf("direct deliveries exceeded the running total: %+v", got)
	}
}

func TestNeiwangtongDirectSendWaitsForAnUnavailableFolder(t *testing.T) {
	n := testNode(t, "direct folder")
	const peer = "11111111111111111111111111111111"
	n.receiveNeiwangtongPeer(neiwangtong.Peer{ID: peer, Name: "sender", Online: true})
	n.receiveNeiwangtongFile(peer, neiwangtong.XMLSendFile{TaskID: 3, FileID: 70020, Size: 5, Name: "c.txt"})
	blocker := filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(blocker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := n.change(func(s *domain.State) { s.Settings.DownloadDir = blocker }); err != nil {
		t.Fatal(err)
	}
	n.receiveNeiwangtongDirect(peer, 3)
	if got := n.Snapshot().Transfers[0]; got.Status != "offered" || got.DirectDelivery {
		t.Fatalf("direct delivery used an unavailable folder: %+v", got)
	}
}

func TestNativeProfileAdvertisesDirectReceiveFromTheSetting(t *testing.T) {
	if !nativeLocalProfile(domain.Peer{}, "me", domain.Settings{}).DirectReceive {
		t.Fatal("direct receive is off by default")
	}
	if nativeLocalProfile(domain.Peer{}, "me", domain.Settings{DisableNativeDirectReceive: true}).DirectReceive {
		t.Fatal("the switch did not turn off ACTIVE_SEND")
	}
}
