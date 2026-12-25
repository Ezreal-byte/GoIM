package neiwangtong

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFolderTransferMultiBatchByCount(t *testing.T) {
	source := t.TempDir()
	// 115 files + 1 empty file + 2 empty directories = 118 items (> 100-item batch limit).
	expected := make(map[string][]byte, 116)
	for i := 0; i < 115; i++ {
		rel := fmt.Sprintf("sub-%02d/file-%03d.bin", i/20, i)
		full := filepath.Join(source, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		payload := []byte(fmt.Sprintf("payload-%03d-%s", i, bytes.Repeat([]byte{'a' + byte(i%26)}, 64)))
		if err := os.WriteFile(full, payload, 0600); err != nil {
			t.Fatal(err)
		}
		expected[rel] = payload
	}
	emptyFileRel := "sub-00/empty.txt"
	if err := os.WriteFile(filepath.Join(source, filepath.FromSlash(emptyFileRel)), nil, 0600); err != nil {
		t.Fatal(err)
	}
	expected[emptyFileRel] = nil
	for _, dir := range []string{"empty-a", "nested/empty-b"} {
		if err := os.MkdirAll(filepath.Join(source, filepath.FromSlash(dir)), 0700); err != nil {
			t.Fatal(err)
		}
	}

	tree, err := InspectDirectory(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.items) != 118 {
		t.Fatalf("expected 118 items, got %d", len(tree.items))
	}

	const task = "abcdef0123456789abcdef0123456789"
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	sent := make(chan error, 1)
	go func() {
		defer server.Close()
		sent <- sendDirectory(context.Background(), server, task, tree, nil)
	}()

	init, err := requireFolderFrame(client, 1, 684)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	if err := receiveDirectory(context.Background(), client, init, tree.offer(task), directoryTarget{path: dest}, nil); err != nil {
		t.Fatalf("receiveDirectory failed: %v", err)
	}
	_ = client.Close()
	if err := <-sent; err != nil {
		t.Fatalf("sendDirectory failed: %v", err)
	}

	for rel, want := range expected {
		got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(rel)))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("mismatch for %s: err=%v len=%d want=%d", rel, err, len(got), len(want))
		}
	}
	for _, dir := range []string{"empty-a", "nested/empty-b"} {
		entries, err := os.ReadDir(filepath.Join(dest, filepath.FromSlash(dir)))
		if err != nil || len(entries) != 0 {
			t.Fatalf("empty dir %s not preserved: err=%v entries=%d", dir, err, len(entries))
		}
	}
}

func TestFolderTransferMultiBatchByBytes(t *testing.T) {
	oldBytes := folderBatchMaxBytes
	folderBatchMaxBytes = 40 << 10
	defer func() { folderBatchMaxBytes = oldBytes }()

	source := t.TempDir()
	files := map[string][]byte{
		"a.bin": bytes.Repeat([]byte("A"), 50<<10),
		"b.bin": bytes.Repeat([]byte("B"), 50<<10),
		"c.bin": bytes.Repeat([]byte("C"), 20<<10),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(source, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := InspectDirectory(source)
	if err != nil {
		t.Fatal(err)
	}

	const task = "0123456789abcdef0123456789abcdef"
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	sent := make(chan error, 1)
	go func() {
		defer server.Close()
		sent <- sendDirectory(context.Background(), server, task, tree, nil)
	}()

	init, err := requireFolderFrame(client, 1, 684)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	if err := receiveDirectory(context.Background(), client, init, tree.offer(task), directoryTarget{path: dest}, nil); err != nil {
		t.Fatalf("receiveDirectory failed: %v", err)
	}
	_ = client.Close()
	if err := <-sent; err != nil {
		t.Fatalf("sendDirectory failed: %v", err)
	}

	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(dest, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("mismatch for %s: err=%v", name, err)
		}
	}
}

func TestFolderSendAcceptsIntermediateProgressAcksAndSkipAction(t *testing.T) {
	source := t.TempDir()
	bigData := bytes.Repeat([]byte("0123456789abcdef"), 6500) // 104,000 bytes (> 3 blocks)
	skipData := bytes.Repeat([]byte("skipped"), 500)
	if err := os.WriteFile(filepath.Join(source, "01-big.bin"), bigData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "02-skip.bin"), skipData, 0600); err != nil {
		t.Fatal(err)
	}
	tree, err := InspectDirectory(source)
	if err != nil {
		t.Fatal(err)
	}

	const task = "fedcba9876543210fedcba9876543210"
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	sent := make(chan error, 1)
	go func() {
		defer server.Close()
		sent <- sendDirectory(context.Background(), server, task, tree, nil)
	}()

	// Mock stock receiver:
	// - Accepts init & sends ready
	// - Reads Frame 3 manifest
	// - Replies Frame 4 with action=0 for item 0 and action=1 (skip existing) for item 1
	// - Emits intermediate Frame 6 after EVERY 32 KiB block of item 0 (simulating 500 ms periodic ACK)
	// - Emits Frame 6 with offset=0, action=1 for skipped item 1 (matching stock RecvDataSkip)
	if _, err := requireFolderFrame(client, 1, 684); err != nil {
		t.Fatal(err)
	}
	ok := newFolderFrame(2, 672)
	putFolderString(ok[folderTaskStart:folderTaskEnd], task, binary.BigEndian)
	if err := writeFolderFrame(client, ok); err != nil {
		t.Fatal(err)
	}
	if _, err := requireFolderFrame(client, 3, folderManifestHead+2*folderManifestItem); err != nil {
		t.Fatal(err)
	}
	ack := newFolderFrame(4, folderManifestHead+2*folderManifestAck)
	binary.BigEndian.PutUint32(ack[32:36], 2)
	// Item 0: normal transfer from 0
	binary.BigEndian.PutUint32(ack[folderManifestHead:folderManifestHead+4], 0)
	// Item 1: skip existing file (action=1)
	at1 := folderManifestHead + folderManifestAck
	binary.BigEndian.PutUint32(ack[at1:at1+4], 1)
	binary.BigEndian.PutUint32(ack[at1+12:at1+16], 1)
	if err := writeFolderFrame(client, ack); err != nil {
		t.Fatal(err)
	}

	// Receive item 0 with intermediate Frame 6 after every block.
	start0, err := requireFolderFrame(client, 5, folderBlockHeader+1)
	if err != nil || binary.BigEndian.Uint32(start0[40:44]) != 2 {
		t.Fatalf("item 0 start frame: err=%v", err)
	}
	var got bytes.Buffer
	for got.Len() < len(bigData) {
		frame, err := readFolderFrame(client, 5, folderBlockHeader+folderBlockSize, false)
		if err != nil {
			t.Fatal(err)
		}
		got.Write(frame[folderBlockHeader:])
		if err := writeFolderItemAck(client, 0, uint64(got.Len()), 0); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(got.Bytes(), bigData) {
		t.Fatal("item 0 content mismatch")
	}

	// Receive item 1 skip marker (marker=1) and send RecvDataSkip ACK (offset=0, action=1).
	start1, err := requireFolderFrame(client, 5, folderBlockHeader+1)
	if err != nil || binary.BigEndian.Uint32(start1[32:36]) != 1 || binary.BigEndian.Uint32(start1[40:44]) != 1 {
		t.Fatalf("item 1 skip frame: err=%v marker=%d", err, binary.BigEndian.Uint32(start1[40:44]))
	}
	if err := writeFolderItemAck(client, 1, 0, 1); err != nil {
		t.Fatal(err)
	}

	if _, err := requireFolderFrame(client, 7, 72); err != nil {
		t.Fatal(err)
	}
	if err := writeFolderFrame(client, newFolderFrame(8, 72)); err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	if err := <-sent; err != nil {
		t.Fatalf("sendDirectory rejected valid intermediate/skip ACKs: %v", err)
	}
}

func TestFolderSendRejectsRegressingProgressAck(t *testing.T) {
	source := t.TempDir()
	bigData := bytes.Repeat([]byte("R"), 70<<10)
	if err := os.WriteFile(filepath.Join(source, "file.bin"), bigData, 0600); err != nil {
		t.Fatal(err)
	}
	tree, err := InspectDirectory(source)
	if err != nil {
		t.Fatal(err)
	}
	const task = "11112222333344445555666677778888"
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	sent := make(chan error, 1)
	go func() {
		defer server.Close()
		sent <- sendDirectory(context.Background(), server, task, tree, nil)
	}()

	if _, err := requireFolderFrame(client, 1, 684); err != nil {
		t.Fatal(err)
	}
	ok := newFolderFrame(2, 672)
	putFolderString(ok[folderTaskStart:folderTaskEnd], task, binary.BigEndian)
	if err := writeFolderFrame(client, ok); err != nil {
		t.Fatal(err)
	}
	if _, err := requireFolderFrame(client, 3, folderManifestHead+folderManifestItem); err != nil {
		t.Fatal(err)
	}
	if err := writeFolderFrame(client, acknowledgeFolderManifest(tree.items, 0, []int64{0})); err != nil {
		t.Fatal(err)
	}
	if _, err := requireFolderFrame(client, 5, folderBlockHeader+1); err != nil {
		t.Fatal(err)
	}
	if _, err := readFolderFrame(client, 5, folderBlockHeader+folderBlockSize, false); err != nil {
		t.Fatal(err)
	}
	// Send valid intermediate ACK at 32768, then regress to 1000.
	if err := writeFolderItemAck(client, 0, 32768, 0); err != nil {
		t.Fatal(err)
	}
	_ = writeFolderItemAck(client, 0, 1000, 0)
	// Drain remaining writes so sender can observe the error cleanly.
	go io.Copy(io.Discard, client)
	err = <-sent
	if err == nil || !strings.Contains(err.Error(), "内网通子文件确认编号或大小不匹配") {
		t.Fatalf("expected protocol ACK mismatch error, got %v", err)
	}
}

func TestFolderReceiveEmitsIntermediateProgressAcks(t *testing.T) {
	oldGap := folderProgressAckGap
	folderProgressAckGap = time.Nanosecond
	defer func() { folderProgressAckGap = oldGap }()

	source := t.TempDir()
	data := bytes.Repeat([]byte("P"), 100<<10) // 4 blocks
	if err := os.WriteFile(filepath.Join(source, "stream.bin"), data, 0600); err != nil {
		t.Fatal(err)
	}
	tree, err := InspectDirectory(source)
	if err != nil {
		t.Fatal(err)
	}

	const task = "aaaa1111bbbb2222cccc3333dddd4444"
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	var (
		mu         sync.Mutex
		ackOffsets []uint64
	)
	recvDone := make(chan error, 1)
	dest := filepath.Join(t.TempDir(), "dest")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}

	go func() {
		defer client.Close()
		init, err := requireFolderFrame(client, 1, 684)
		if err != nil {
			recvDone <- err
			return
		}
		recvDone <- receiveDirectory(context.Background(), client, init, tree.offer(task), directoryTarget{path: dest}, nil)
	}()

	// Mock stock sender that records every Frame 6 emitted by GoIM receiver.
	init := newFolderFrame(1, 684)
	putFolderString(init[folderTaskStart:folderTaskEnd], task, binary.BigEndian)
	binary.BigEndian.PutUint32(init[632:636], 1)
	binary.BigEndian.PutUint64(init[636:644], uint64(len(data)))
	if err := writeFolderFrame(server, init); err != nil {
		t.Fatal(err)
	}
	if _, err := requireFolderFrame(server, 2, 672); err != nil {
		t.Fatal(err)
	}
	if err := writeFolderFrame(server, makeFolderManifest(tree.items, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := requireFolderFrame(server, 4, folderManifestHead+folderManifestAck); err != nil {
		t.Fatal(err)
	}
	ackReader := make(chan error, 1)
	go func() {
		for {
			f, err := requireFolderFrame(server, 6, 58)
			if err != nil {
				ackReader <- err
				return
			}
			off := binary.BigEndian.Uint64(f[36:44])
			mu.Lock()
			ackOffsets = append(ackOffsets, off)
			mu.Unlock()
			if off == uint64(len(data)) {
				ackReader <- nil
				return
			}
		}
	}()
	root, err := os.OpenRoot(source)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := sendDirectoryItem(server, root, 0, tree.items[0], 0, func(int64) {
		time.Sleep(20 * time.Millisecond)
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-ackReader; err != nil {
		t.Fatal(err)
	}
	if err := writeFolderFrame(server, newFolderFrame(7, 72)); err != nil {
		t.Fatal(err)
	}
	if _, err := requireFolderFrame(server, 8, 72); err != nil {
		t.Fatal(err)
	}
	_ = server.Close()
	if err := <-recvDone; err != nil {
		t.Fatalf("receiveDirectory failed: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ackOffsets) < 2 || ackOffsets[len(ackOffsets)-1] != uint64(len(data)) {
		t.Fatalf("expected intermediate + final Frame 6 ACKs, got %v", ackOffsets)
	}
}

func TestFolderResumeMultiBatchPreservesEarlierBatches(t *testing.T) {
	oldItems := folderBatchMaxItems
	folderBatchMaxItems = 2
	defer func() { folderBatchMaxItems = oldItems }()

	source := t.TempDir()
	rev := time.Now().Add(-time.Minute).Truncate(time.Second)
	want := map[string][]byte{
		"01.bin": bytes.Repeat([]byte("1"), 40<<10),
		"02.bin": bytes.Repeat([]byte("2"), 40<<10),
		"03.bin": bytes.Repeat([]byte("3"), 80<<10),
	}
	for name, content := range want {
		p := filepath.Join(source, name)
		if err := os.WriteFile(p, content, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, rev, rev); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := InspectDirectory(source)
	if err != nil {
		t.Fatal(err)
	}

	stage := t.TempDir()
	target := directoryTarget{path: filepath.Join(stage, "files"), manifest: filepath.Join(stage, "manifest")}
	const task = "99998888777766665555444433332222"

	runOnce := func(ctx context.Context, progress func(int64)) (error, error) {
		client, server := net.Pipe()
		defer client.Close()
		defer server.Close()
		sent := make(chan error, 1)
		go func() {
			defer server.Close()
			sent <- sendDirectory(context.Background(), server, task, tree, nil)
		}()
		init, err := requireFolderFrame(client, 1, 684)
		if err != nil {
			t.Fatal(err)
		}
		recv := receiveDirectory(ctx, client, init, tree.offer(task), target, progress)
		_ = client.Close()
		return recv, <-sent
	}

	// Cancel mid-way through batch 2 (03.bin, after > 90 KiB transferred).
	firstCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	recvErr, sendErr := runOnce(firstCtx, func(done int64) {
		if done > 90<<10 {
			cancel()
		}
	})
	if !errors.Is(recvErr, context.Canceled) || sendErr == nil {
		t.Fatalf("expected cancellation in batch 2, got recv=%v send=%v", recvErr, sendErr)
	}

	// Resume: batch 1 files must survive and final tree must match completely.
	recvErr, sendErr = runOnce(context.Background(), nil)
	if err := errors.Join(recvErr, sendErr); err != nil {
		t.Fatalf("multi-batch resume failed: %v", err)
	}
	for name, expected := range want {
		got, err := os.ReadFile(filepath.Join(target.path, name))
		if err != nil || !bytes.Equal(got, expected) {
			t.Fatalf("file %s mismatch after multi-batch resume: err=%v len=%d want=%d", name, err, len(got), len(expected))
		}
		info, err := os.Stat(filepath.Join(target.path, name))
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Truncate(time.Second).Equal(rev) {
			t.Fatalf("file %s modtime = %v, want %v", name, info.ModTime(), rev)
		}
	}
}
