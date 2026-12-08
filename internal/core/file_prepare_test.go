package core

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"goim/internal/domain"
)

func TestLargeFileAppearsImmediatelyInChatAndCompletesOffer(t *testing.T) {
	sender, receiver := testNode(t, "发送方"), testNode(t, "接收方")
	connectNodes(t, sender, receiver)
	conv := direct(t, sender, receiver)

	path := filepath.Join(t.TempDir(), "big.bin")
	payload := bytes.Repeat([]byte("goim-large-file-chunk-"), 128)
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	sender.mu.Lock()
	sender.asyncFileHashThreshold = 1
	sender.prepareHashFile = func(ctx context.Context, p string, onProgress func(done int64, speed float64)) (string, int64, error) {
		onProgress(int64(len(payload)/2), 512<<20)
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return "", 0, ctx.Err()
		}
		return fileHashWithProgress(ctx, p, onProgress)
	}
	sender.mu.Unlock()

	parts := []domain.ChatDraftPart{{Path: path}}
	if err := sender.execute(domain.Command{Kind: domain.SaveDraft, ConversationID: conv, DraftParts: parts}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	sender.Submit(domain.Command{Kind: domain.SendChatDraft, ConversationID: conv, DraftParts: parts, OnResult: func(err error) {
		done <- err
	}})

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("SendChatDraft failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("SendChatDraft blocked on large-file hashing")
	}

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("background hashing did not start")
	}

	// Message must already appear in the chat with cleared draft and preparing status.
	snap := sender.Snapshot()
	if len(snap.Conversation(conv).DraftParts) != 0 {
		t.Fatalf("draft was not cleared immediately: %+v", snap.Conversation(conv).DraftParts)
	}
	msgs := snap.ChatMessages(conv)
	if len(msgs) != 1 || msgs[0].Kind != "file" || msgs[0].Status != "pending" {
		t.Fatalf("unexpected immediate message state: %+v", msgs)
	}
	if len(snap.Transfers) != 1 || snap.Transfers[0].Status != "preparing" || snap.Transfers[0].Done != int64(len(payload)/2) {
		t.Fatalf("unexpected preparing transfer state: %+v", snap.Transfers)
	}
	if len(receiver.Snapshot().Transfers) != 0 {
		t.Fatalf("receiver received offer before hash completed: %+v", receiver.Snapshot().Transfers)
	}

	close(release)
	eventually(t, "receiver receives offer after hashing", func() bool {
		return len(receiver.Snapshot().Transfers) == 1
	})
	eventually(t, "sender transitions to offered and sent", func() bool {
		s := sender.Snapshot()
		return len(s.Transfers) == 1 && s.Transfers[0].Status == "offered" && s.Transfers[0].Done == 0 &&
			len(s.ChatMessages(conv)) == 1 && s.ChatMessages(conv)[0].Status == "sent" &&
			len(s.Files) == 1 && s.Files[0].Hash != ""
	})

	receiver.startReceive(receiver.Snapshot().Transfers[0].ID, "")
	eventually(t, "receiver downloads verified file", func() bool {
		return receiver.Snapshot().Transfers[0].Status == "completed"
	})
	got, err := os.ReadFile(receiver.Snapshot().Transfers[0].Path)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("downloaded payload mismatch: err=%v len=%d", err, len(got))
	}
}

func TestRealLargeFileAboveDefaultThresholdDeliversEndToEnd(t *testing.T) {
	sender, receiver := testNode(t, "甲"), testNode(t, "乙")
	connectNodes(t, sender, receiver)
	conv := direct(t, sender, receiver)

	path := filepath.Join(t.TempDir(), "archive.bin")
	payload := bytes.Repeat([]byte("0123456789abcdef"), int(defaultAsyncFileHashThreshold/16)+1024)
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sender.sendFile(conv, path, false, ""); err != nil {
		t.Fatal(err)
	}
	if len(sender.Snapshot().ChatMessages(conv)) != 1 {
		t.Fatal("large file message did not appear immediately")
	}
	eventually(t, "offer reaches peer", func() bool { return len(receiver.Snapshot().Transfers) == 1 })
	receiver.startReceive(receiver.Snapshot().Transfers[0].ID, "")
	eventually(t, "download completes", func() bool { return receiver.Snapshot().Transfers[0].Status == "completed" })
	got, err := os.ReadFile(receiver.Snapshot().Transfers[0].Path)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("payload mismatch: err=%v len=%d", err, len(got))
	}
}

func TestCancelPreparingFileStopsHashingWithoutSendingOffer(t *testing.T) {
	sender, receiver := testNode(t, "发送方"), testNode(t, "接收方")
	connectNodes(t, sender, receiver)
	conv := direct(t, sender, receiver)

	path := filepath.Join(t.TempDir(), "cancel.bin")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 2048), 0o600); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	sender.mu.Lock()
	sender.asyncFileHashThreshold = 1
	sender.prepareHashFile = func(ctx context.Context, _ string, _ func(done int64, speed float64)) (string, int64, error) {
		started <- struct{}{}
		<-ctx.Done()
		canceled <- struct{}{}
		return "", 0, ctx.Err()
	}
	sender.mu.Unlock()

	if err := sender.sendFile(conv, path, false, ""); err != nil {
		t.Fatal(err)
	}
	<-started
	tid := sender.Snapshot().Transfers[0].ID
	if err := sender.execute(domain.Command{Kind: domain.CancelTransfer, TransferID: tid}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("cancelling preparing transfer did not stop hashing")
	}
	snap := sender.Snapshot()
	if snap.Transfers[0].Status != "cancelled" || !snap.Transfers[0].Revoked {
		t.Fatalf("unexpected transfer after cancel: %+v", snap.Transfers[0])
	}
	if snap.ChatMessages(conv)[0].Status == "pending" {
		t.Fatalf("message remained pending after cancel: %+v", snap.ChatMessages(conv)[0])
	}
	if len(receiver.Snapshot().Transfers) != 0 {
		t.Fatalf("cancelled preparing file still reached receiver: %+v", receiver.Snapshot().Transfers)
	}
}

func TestRecallPreparingFileStopsHashingWithoutSendingOffer(t *testing.T) {
	sender, receiver := testNode(t, "发送方"), testNode(t, "接收方")
	connectNodes(t, sender, receiver)
	conv := direct(t, sender, receiver)

	path := filepath.Join(t.TempDir(), "recall.bin")
	if err := os.WriteFile(path, bytes.Repeat([]byte("r"), 2048), 0o600); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	sender.mu.Lock()
	sender.asyncFileHashThreshold = 1
	sender.prepareHashFile = func(ctx context.Context, _ string, _ func(done int64, speed float64)) (string, int64, error) {
		started <- struct{}{}
		<-ctx.Done()
		canceled <- struct{}{}
		return "", 0, ctx.Err()
	}
	sender.mu.Unlock()

	if err := sender.sendFile(conv, path, false, ""); err != nil {
		t.Fatal(err)
	}
	<-started
	msgID := sender.Snapshot().ChatMessages(conv)[0].ID
	if err := sender.execute(domain.Command{Kind: domain.RecallMessage, ConversationID: conv, MessageID: msgID}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("recalling preparing message did not stop hashing")
	}
	if len(sender.Snapshot().Files) != 0 {
		t.Fatalf("recalled preparing file remained in state: %+v", sender.Snapshot().Files)
	}
	if len(receiver.Snapshot().Transfers) != 0 {
		t.Fatalf("recalled preparing file reached receiver: %+v", receiver.Snapshot().Transfers)
	}
}

func TestPreparingFileFailureAndRetryCompletesOffer(t *testing.T) {
	sender, receiver := testNode(t, "发送方"), testNode(t, "接收方")
	connectNodes(t, sender, receiver)
	conv := direct(t, sender, receiver)

	path := filepath.Join(t.TempDir(), "retry.bin")
	payload := bytes.Repeat([]byte("retry-data-"), 256)
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	var attempts atomic.Int32
	sender.mu.Lock()
	sender.asyncFileHashThreshold = 1
	sender.prepareHashFile = func(ctx context.Context, p string, onProgress func(done int64, speed float64)) (string, int64, error) {
		if attempts.Add(1) == 1 {
			return "", 0, errors.New("磁盘读取失败")
		}
		return fileHashWithProgress(ctx, p, onProgress)
	}
	sender.mu.Unlock()

	if err := sender.sendFile(conv, path, false, ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "preparing failure recorded", func() bool {
		s := sender.Snapshot()
		return len(s.Transfers) == 1 && s.Transfers[0].Status == "failed" &&
			s.Transfers[0].Error == "磁盘读取失败" &&
			s.ChatMessages(conv)[0].Status == "failed"
	})

	tid := sender.Snapshot().Transfers[0].ID
	if err := sender.execute(domain.Command{Kind: domain.RetryTransfer, TransferID: tid}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "retried offer delivered", func() bool {
		return len(receiver.Snapshot().Transfers) == 1 &&
			sender.Snapshot().Transfers[0].Status == "offered" &&
			sender.Snapshot().ChatMessages(conv)[0].Status == "sent"
	})
	receiver.startReceive(receiver.Snapshot().Transfers[0].ID, "")
	eventually(t, "retried download completed", func() bool {
		return receiver.Snapshot().Transfers[0].Status == "completed"
	})
}

func TestPreparingFileRecoversAsFailedAfterRestartAndCanRetry(t *testing.T) {
	sender, receiver := testNode(t, "发送方"), testNode(t, "接收方")
	connectNodes(t, sender, receiver)
	conv := direct(t, sender, receiver)

	path := filepath.Join(t.TempDir(), "restart.bin")
	payload := bytes.Repeat([]byte("restart-payload-"), 256)
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{}, 1)
	sender.mu.Lock()
	sender.asyncFileHashThreshold = 1
	sender.prepareHashFile = func(ctx context.Context, _ string, _ func(done int64, speed float64)) (string, int64, error) {
		started <- struct{}{}
		<-ctx.Done()
		return "", 0, ctx.Err()
	}
	sender.mu.Unlock()

	if err := sender.sendFile(conv, path, false, ""); err != nil {
		t.Fatal(err)
	}
	<-started

	dir := sender.dir
	if err := sender.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := testNodeAt(t, "发送方", dir)
	snap := restarted.Snapshot()
	if len(snap.Transfers) != 1 || snap.Transfers[0].Status != "failed" || snap.Transfers[0].Error != "应用退出，文件校验已中断" {
		t.Fatalf("preparing transfer did not recover cleanly: %+v", snap.Transfers)
	}
	if snap.ChatMessages(conv)[0].Status != "failed" {
		t.Fatalf("message did not recover as failed: %+v", snap.ChatMessages(conv)[0])
	}

	connectNodes(t, restarted, receiver)
	if err := restarted.execute(domain.Command{Kind: domain.RetryTransfer, TransferID: snap.Transfers[0].ID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "restarted retry delivers offer", func() bool {
		return len(receiver.Snapshot().Transfers) == 1 && restarted.Snapshot().Transfers[0].Status == "offered"
	})
}

func TestGroupLargeFileHashesOnceAndCancellingOnePeerKeepsOthers(t *testing.T) {
	a, b, c := testNode(t, "甲"), testNode(t, "乙"), testNode(t, "丙")
	connectNodes(t, a, b)
	connectNodes(t, a, c)
	if err := a.createGroup("大文件群", []string{b.Snapshot().Self.ID, c.Snapshot().Self.ID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "invites delivered", func() bool {
		return len(b.Snapshot().Invitations) == 1 && len(c.Snapshot().Invitations) == 1
	})
	_ = b.answerInvite(b.Snapshot().Invitations[0].ID, true)
	_ = c.answerInvite(c.Snapshot().Invitations[0].ID, true)
	eventually(t, "members joined", func() bool {
		return len(a.Snapshot().Groups) == 1 && len(a.Snapshot().Groups[0].Members) == 3
	})
	groupConv := "group:" + a.Snapshot().Groups[0].ID

	path := filepath.Join(t.TempDir(), "group-big.bin")
	payload := bytes.Repeat([]byte("group-data-"), 256)
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	var hashCalls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	a.mu.Lock()
	a.asyncFileHashThreshold = 1
	a.prepareHashFile = func(ctx context.Context, p string, onProgress func(done int64, speed float64)) (string, int64, error) {
		hashCalls.Add(1)
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return "", 0, ctx.Err()
		}
		return fileHashWithProgress(ctx, p, onProgress)
	}
	a.mu.Unlock()

	if err := a.sendFile(groupConv, path, false, ""); err != nil {
		t.Fatal(err)
	}
	<-started

	// Cancel transfer for peer B while hashing is still running.
	var bTransferID string
	for _, tr := range a.Snapshot().Transfers {
		if tr.PeerID == b.Snapshot().Self.ID {
			bTransferID = tr.ID
		}
	}
	if bTransferID == "" {
		t.Fatal("missing transfer for peer B")
	}
	if err := a.execute(domain.Command{Kind: domain.CancelTransfer, TransferID: bTransferID}); err != nil {
		t.Fatal(err)
	}

	close(release)
	eventually(t, "peer C receives offer", func() bool {
		return len(c.Snapshot().Transfers) == 1
	})
	if hashCalls.Load() != 1 {
		t.Fatalf("expected file to be hashed once for the group, got %d", hashCalls.Load())
	}
	if len(b.Snapshot().Transfers) != 0 {
		t.Fatalf("cancelled peer B still received an offer: %+v", b.Snapshot().Transfers)
	}
}
