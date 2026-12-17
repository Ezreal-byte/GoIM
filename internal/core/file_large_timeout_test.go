package core

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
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

func TestDownloadTimesOutWhenPeerNeverSendsFileReady(t *testing.T) {
	sender, receiver := testNode(t, "发件人"), testNode(t, "收件人")
	connectNodes(t, sender, receiver)

	receiver.receiveReadyTimeout = 200 * time.Millisecond
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	sender.mu.Lock()
	sender.serveHashFile = func(ctx context.Context, path string) (string, error) {
		select {
		case <-block:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return fileHashContext(ctx, path)
	}
	sender.mu.Unlock()

	source := filepath.Join(t.TempDir(), "stalled-ready.bin")
	if err := os.WriteFile(source, bytes.Repeat([]byte("Z"), 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sender.sendFile(direct(t, sender, receiver), source, false, ""); err != nil {
		t.Fatal(err)
	}
	var tid string
	eventually(t, "receiver gets offer", func() bool {
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.Direction == "receive" && tr.Name == "stalled-ready.bin" {
				tid = tr.ID
				return true
			}
		}
		return false
	})
	if err := receiver.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: tid}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "receiver times out waiting for file_ready", func() bool {
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.ID == tid && tr.Status == "failed" {
				return true
			}
		}
		return false
	})
}

func TestServeFileEnforcesConcurrentSlotLimit(t *testing.T) {
	sender, receiver, other := testNode(t, "发件人"), testNode(t, "收件人A"), testNode(t, "收件人B")
	connectNodes(t, sender, receiver)
	connectNodes(t, sender, other)

	sender.mu.Lock()
	sender.fileServeLimit = 2
	sender.fileServePeerLimit = 1
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	sender.serveHashFile = func(ctx context.Context, path string) (string, error) {
		if strings.HasSuffix(path, "slot-1.bin") {
			select {
			case entered <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return fileHashContext(ctx, path)
	}
	sender.mu.Unlock()
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})

	conv := direct(t, sender, receiver)
	convOther := direct(t, sender, other)
	src1 := filepath.Join(t.TempDir(), "slot-1.bin")
	src2 := filepath.Join(t.TempDir(), "slot-2.bin")
	srcOther := filepath.Join(t.TempDir(), "slot-other.bin")
	if err := os.WriteFile(src1, bytes.Repeat([]byte("1"), 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src2, bytes.Repeat([]byte("2"), 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcOther, bytes.Repeat([]byte("3"), 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sender.sendFile(conv, src1, false, ""); err != nil {
		t.Fatal(err)
	}
	if err := sender.sendFile(conv, src2, false, ""); err != nil {
		t.Fatal(err)
	}
	if err := sender.sendFile(convOther, srcOther, false, ""); err != nil {
		t.Fatal(err)
	}
	var id1, id2, idOther string
	eventually(t, "receivers get offers", func() bool {
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.Direction == "receive" && tr.Name == "slot-1.bin" {
				id1 = tr.ID
			}
			if tr.Direction == "receive" && tr.Name == "slot-2.bin" {
				id2 = tr.ID
			}
		}
		for _, tr := range other.Snapshot().Transfers {
			if tr.Direction == "receive" && tr.Name == "slot-other.bin" {
				idOther = tr.ID
			}
		}
		return id1 != "" && id2 != "" && idOther != ""
	})

	if err := receiver.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: id1}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first transfer did not enter serveFile")
	}

	// Same peer's second concurrent transfer is rejected with concurrency error (not source-changed).
	if err := receiver.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: id2}); err != nil {
		t.Fatal(err)
	}
	var rejectedErr string
	eventually(t, "second concurrent transfer from same peer rejected", func() bool {
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.ID == id2 && tr.Status == "failed" {
				rejectedErr = tr.Error
				return true
			}
		}
		return false
	})
	if !strings.Contains(rejectedErr, "并发已达上限") {
		t.Fatalf("expected concurrency rejection message, got %q", rejectedErr)
	}

	// Another peer can still transfer concurrently without being starved by receiver A.
	if err := other.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: idOther}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "other peer completes while first peer holds its per-peer slot", func() bool {
		for _, tr := range other.Snapshot().Transfers {
			if tr.ID == idOther && tr.Status == "completed" {
				return true
			}
		}
		return false
	})

	close(release)
	eventually(t, "first transfer completes after release", func() bool {
		for _, tr := range receiver.Snapshot().Transfers {
			if tr.ID == id1 && tr.Status == "completed" {
				return true
			}
		}
		return false
	})
}

func TestFileReadyTimeoutAvoidsOverflow(t *testing.T) {
	if got := fileReadyTimeout(0); got != 60*time.Second {
		t.Fatalf("fileReadyTimeout(0) = %v, want 60s", got)
	}
	if got := fileReadyTimeout(math.MaxInt64); got != 15*time.Minute {
		t.Fatalf("fileReadyTimeout(MaxInt64) = %v, want 15m", got)
	}
}

func TestReceiveOfferClearsSourceModTimeAndPublicFileStripsLocalFields(t *testing.T) {
	raw := domain.File{
		ID:            newID(),
		Name:          "secret.bin",
		Size:          128,
		Hash:          "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		SourcePath:    `C:\private\secret.bin`,
		SourceModTime: time.Now().UnixNano(),
	}
	pub := publicFile(raw)
	if pub.SourcePath != "" || pub.SourceModTime != 0 {
		t.Fatalf("publicFile did not strip local fields: %+v", pub)
	}

	sender, receiver := testNode(t, "发件人"), testNode(t, "收件人")
	connectNodes(t, sender, receiver)
	raw.SenderID = sender.Snapshot().Self.ID
	raw.ConversationID = direct(t, sender, receiver)
	if err := receiver.receiveOffer(sender.Snapshot().Self.ID, envelope{
		Type:       "file_offer",
		TransferID: newID(),
		File:       raw,
	}); err != nil {
		t.Fatalf("receiveOffer failed: %v", err)
	}
	stored := receiver.Snapshot().File(raw.ID)
	if stored.ID == "" {
		t.Fatal("received file missing from snapshot")
	}
	if stored.SourcePath != "" || stored.SourceModTime != 0 {
		t.Fatalf("receiveOffer did not clear local metadata: SourcePath=%q SourceModTime=%d", stored.SourcePath, stored.SourceModTime)
	}
}
