package core

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"goim/internal/domain"
)

func TestServeFileSlowHashOutlivesHandshakeDeadlines(t *testing.T) {
	sender, receiver := testNode(t, "发件人"), testNode(t, "收件人")
	connectNodes(t, sender, receiver)

	sender.handshakeTimeout = 150 * time.Millisecond
	receiver.receiveHandshakeTimeout = 150 * time.Millisecond

	var incomingDuringHash atomic.Int32
	incomingDuringHash.Store(-1)
	var hashCalls atomic.Int32
	sender.mu.Lock()
	sender.serveHashFile = func(ctx context.Context, path string) (string, error) {
		hashCalls.Add(1)
		sender.mu.Lock()
		incomingDuringHash.Store(int32(len(sender.incoming)))
		sender.mu.Unlock()
		select {
		case <-time.After(450 * time.Millisecond):
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return fileHashContext(ctx, path)
	}
	sender.mu.Unlock()

	payload := bytes.Repeat([]byte("goim-large-file-timeout-regression-"), 2048)
	source := filepath.Join(t.TempDir(), "slow-hash.bin")
	if err := os.WriteFile(source, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := sender.sendFile(direct(t, sender, receiver), source, false, ""); err != nil {
		t.Fatal(err)
	}

	var receiveTransferID string
	eventually(t, "receiver gets file offer", func() bool {
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.Direction == "receive" && tr.Name == "slow-hash.bin" {
				receiveTransferID = tr.ID
				return true
			}
		}
		return false
	})

	if err := receiver.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: receiveTransferID}); err != nil {
		t.Fatal(err)
	}

	var dest string
	eventually(t, "transfer completes after slow sender hash", func() bool {
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.ID == receiveTransferID && tr.Status == "completed" {
				dest = tr.Path
				return true
			}
		}
		return false
	})

	if hashCalls.Load() == 0 {
		t.Fatal("expected slow serveHashFile path to run")
	}
	if got := incomingDuringHash.Load(); got != 0 {
		t.Fatalf("authenticated file_request remained in incoming budget: len=%d, want 0", got)
	}
	gotBytes, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatal("received payload mismatch")
	}
}

func TestServeFileFastVerifySkipsRedundantHashForLargeUnchangedFile(t *testing.T) {
	sender, receiver := testNode(t, "发件人"), testNode(t, "收件人")
	connectNodes(t, sender, receiver)

	sender.serveFastVerifyThreshold = 1024
	var hashCalls atomic.Int32
	sender.mu.Lock()
	sender.serveHashFile = func(ctx context.Context, path string) (string, error) {
		hashCalls.Add(1)
		return fileHashContext(ctx, path)
	}
	sender.mu.Unlock()

	payload := bytes.Repeat([]byte("A"), 4096)
	source := filepath.Join(t.TempDir(), "large-unchanged.bin")
	if err := os.WriteFile(source, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	if err := os.Chtimes(source, past, past); err != nil {
		t.Fatal(err)
	}

	if err := sender.sendFile(direct(t, sender, receiver), source, false, ""); err != nil {
		t.Fatal(err)
	}

	var receiveTransferID string
	eventually(t, "receiver gets offer", func() bool {
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.Direction == "receive" && tr.Name == "large-unchanged.bin" {
				receiveTransferID = tr.ID
				return true
			}
		}
		return false
	})

	if err := receiver.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: receiveTransferID}); err != nil {
		t.Fatal(err)
	}

	var dest string
	eventually(t, "fast-verified transfer completes", func() bool {
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.ID == receiveTransferID && tr.Status == "completed" {
				dest = tr.Path
				return true
			}
		}
		return false
	})

	if got := hashCalls.Load(); got != 0 {
		t.Fatalf("expected fast verify to skip redundant pre-hash, got %d calls", got)
	}
	gotBytes, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatal("received payload mismatch")
	}

	// Send a second large file, then mutate it before the receiver accepts; serveFile must fall back to full hash and reject.
	source2 := filepath.Join(t.TempDir(), "large-mutated.bin")
	if err := os.WriteFile(source2, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(source2, past, past); err != nil {
		t.Fatal(err)
	}
	if err := sender.sendFile(direct(t, sender, receiver), source2, false, ""); err != nil {
		t.Fatal(err)
	}
	var secondID string
	eventually(t, "receiver gets second offer", func() bool {
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.Direction == "receive" && tr.Name == "large-mutated.bin" {
				secondID = tr.ID
				return true
			}
		}
		return false
	})
	modified := bytes.Repeat([]byte("B"), 4096)
	if err := os.WriteFile(source2, modified, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := receiver.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: secondID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "modified source rejected via full hash fallback", func() bool {
		if hashCalls.Load() == 0 {
			return false
		}
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.ID == secondID && tr.Status == "failed" {
				return true
			}
		}
		return false
	})
}
