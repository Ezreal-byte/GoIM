package core

import (
	"bytes"
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"goim/internal/domain"
)

func completedChatFile(t *testing.T) (*Node, *Node, domain.Transfer, string) {
	t.Helper()
	a, b := testNode(t, "sender"), testNode(t, "recipient")
	connectNodes(t, a, b)
	path := filepath.Join(t.TempDir(), "again.txt")
	if err := os.WriteFile(path, []byte("download again"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.sendFile(direct(t, a, b), path, false, ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "chat offer", func() bool { return len(b.Snapshot().Transfers) == 1 })
	id := b.Snapshot().Transfers[0].ID
	if err := b.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: id}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "first download and receipt", func() bool {
		return b.Snapshot().Transfers[0].Status == "completed" && a.Snapshot().Transfers[0].Status == "completed"
	})
	return a, b, b.Snapshot().Transfers[0], path
}

func TestChatFileRedownloadAfterDeletionPreservesHistoryAndCopies(t *testing.T) {
	a, b, original, source := completedChatFile(t)
	if err := os.Remove(original.Path); err != nil {
		t.Fatal(err)
	}
	for count := 2; count <= 3; count++ {
		if err := b.execute(domain.Command{Kind: domain.RetryTransfer, TransferID: original.ID}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "new download", func() bool {
			s := b.Snapshot()
			return len(s.Transfers) == count && s.Transfers[count-1].Status == "completed"
		})
		s := b.Snapshot()
		if s.Transfers[0].Status != "completed" || s.Transfers[0].Path != original.Path || s.Transfers[0].RedownloadPending {
			t.Fatalf("original completion was replaced: %+v", s.Transfers[0])
		}
		if len(s.Messages) != 1 || s.Transfers[count-1].ID == original.ID {
			t.Fatal("repeat download changed the chat message or reused the original transfer")
		}
		want, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(s.Transfers[count-1].Path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("repeat download contents: %q %v", got, err)
		}
	}
	s := b.Snapshot()
	if s.Transfers[1].Path == s.Transfers[2].Path {
		t.Fatal("repeat download overwrote an existing copy")
	}
	if err := a.execute(domain.Command{Kind: domain.StopFileDownload, FileID: original.FileID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "all completed grants withdrawn", func() bool {
		for _, row := range b.Snapshot().Transfers {
			if !row.Revoked || row.Status != "completed" {
				return false
			}
		}
		return true
	})
	if err := b.execute(domain.Command{Kind: domain.RetryTransfer, TransferID: original.ID}); err == nil {
		t.Fatal("withdrawn file could be requested again")
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal("stopping downloads removed the sender's source")
	}
}

func TestChatFileRedownloadRespectsSenderSettingAndSource(t *testing.T) {
	for _, reason := range []string{"disabled", "renamed", "modified"} {
		t.Run(reason, func(t *testing.T) {
			a, b, original, source := completedChatFile(t)
			var err error
			switch reason {
			case "disabled":
				err = a.execute(domain.Command{Kind: domain.SetSetting, Setting: "allow_file_redownload", Bool: false})
			case "renamed":
				err = os.Rename(source, source+".moved")
			case "modified":
				err = os.WriteFile(source, []byte("changed source"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := b.execute(domain.Command{Kind: domain.RetryTransfer, TransferID: original.ID}); err != nil {
				t.Fatal(err)
			}
			eventually(t, "repeat download denied", func() bool {
				s := b.Snapshot()
				return !s.Transfers[0].RedownloadPending && s.Error != ""
			})
			s := b.Snapshot()
			if len(s.Transfers) != 1 || s.Transfers[0].Status != "completed" || s.Transfers[0].Revoked {
				t.Fatalf("denial destroyed the completed download: %+v", s.Transfers)
			}
			if reason == "disabled" {
				if !strings.Contains(s.Error, "关闭") {
					t.Fatal(s.Error)
				}
				if err := a.execute(domain.Command{Kind: domain.SetSetting, Setting: "allow_file_redownload", Bool: true}); err != nil {
					t.Fatal(err)
				}
				if err := b.execute(domain.Command{Kind: domain.RetryTransfer, TransferID: original.ID}); err != nil {
					t.Fatal(err)
				}
				eventually(t, "download after re-enabling", func() bool {
					s := b.Snapshot()
					return len(s.Transfers) == 2 && s.Transfers[1].Status == "completed"
				})
			}
		})
	}
}

func TestChatFileRedownloadSettingPersists(t *testing.T) {
	dir := t.TempDir()
	n := testNodeAt(t, "sender", dir)
	if n.Snapshot().Settings.DisableFileRedownload {
		t.Fatal("repeat downloads must default to enabled")
	}
	if err := n.execute(domain.Command{Kind: domain.SetSetting, Setting: "allow_file_redownload", Bool: false}); err != nil {
		t.Fatal(err)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	if !testNodeAt(t, "sender", dir).Snapshot().Settings.DisableFileRedownload {
		t.Fatal("repeat-download preference was lost on restart")
	}
}

func TestChatFileRedownloadCannotBypassDisabledSettingWithOldGrant(t *testing.T) {
	a, b, original, _ := completedChatFile(t)
	if err := a.execute(domain.Command{Kind: domain.SetSetting, Setting: "allow_file_redownload", Bool: false}); err != nil {
		t.Fatal(err)
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 3 * time.Second}, "tcp", a.listener.Addr().String(), b.tls.Clone())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := readFrame(conn); err != nil {
		t.Fatal(err)
	}
	request := b.hello()
	request.Type, request.TransferID, request.File = "file_request", original.ID, domain.File{ID: original.FileID}
	if err := writeFrame(conn, request); err != nil {
		t.Fatal(err)
	}
	reply, err := readFrame(conn)
	if err != nil || reply.Type != "file_error" || !strings.Contains(reply.Status, "关闭") {
		t.Fatalf("old completed grant remained usable: %+v %v", reply, err)
	}
}

func TestChatFileRedownloadCanCancelPendingRequestWithoutDeletingCopy(t *testing.T) {
	a, b, original, _ := completedChatFile(t)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if err := b.execute(domain.Command{Kind: domain.RetryTransfer, TransferID: original.ID}); err != nil {
		t.Fatal(err)
	}
	if err := b.execute(domain.Command{Kind: domain.CancelTransfer, TransferID: original.ID}); err != nil {
		t.Fatal(err)
	}
	row := b.Snapshot().Transfers[0]
	if row.RedownloadPending || row.Status != "completed" || row.Path != original.Path {
		t.Fatalf("cancellation discarded the completion: %+v", row)
	}
	if _, err := os.Stat(original.Path); err != nil {
		t.Fatal(err)
	}
	lateID := newID()
	if err := b.receiveOffer(a.Snapshot().Self.ID, envelope{File: b.Snapshot().File(original.FileID), TransferID: lateID, RetryOf: original.ID}); err != nil {
		t.Fatal(err)
	}
	if len(b.Snapshot().Transfers) != 1 {
		t.Fatal("a late response restarted the cancelled download")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, delivery := range b.data.Outbox {
		if delivery.Envelope.Type == "file_retry" {
			t.Fatal("cancelled request remains queued")
		}
	}
}
