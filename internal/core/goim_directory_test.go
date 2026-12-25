package core

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"goim/internal/domain"
)

func TestGoIMNativeDirectFolderTransferEndToEnd(t *testing.T) {
	a, b := testNode(t, "发送方"), testNode(t, "接收方")
	connectNodes(t, a, b)
	conv := direct(t, a, b)

	src := filepath.Join(t.TempDir(), "项目资料")
	if err := os.MkdirAll(filepath.Join(src, "文档", "子目录"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "空目录"), 0700); err != nil {
		t.Fatal(err)
	}
	fileA := []byte("hello GoIM native folder transfer!\n")
	fileB := bytes.Repeat([]byte{0x5A, 0xA5, 0x11, 0x22}, 16*1024)
	if err := os.WriteFile(filepath.Join(src, "readme.txt"), fileA, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "文档", "子目录", "data.bin"), fileB, 0600); err != nil {
		t.Fatal(err)
	}

	if err := a.sendFile(conv, src, false, ""); err != nil {
		t.Fatalf("sendFile(dir) failed: %v", err)
	}

	var recvTransfer domain.Transfer
	eventually(t, "B receives folder offer", func() bool {
		for _, tr := range b.Snapshot().Transfers {
			if tr.Direction == "receive" && tr.Name == "项目资料" && tr.Status == "offered" {
				recvTransfer = tr
				return true
			}
		}
		return false
	})
	if f := b.Snapshot().File(recvTransfer.FileID); !f.Folder {
		t.Fatalf("received file metadata is not marked Folder: %+v", f)
	}

	if err := b.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: recvTransfer.ID}); err != nil {
		t.Fatal(err)
	}

	var completed domain.Transfer
	eventually(t, "B completes folder download", func() bool {
		for _, tr := range b.Snapshot().Transfers {
			if tr.ID == recvTransfer.ID && tr.Status == "completed" {
				completed = tr
				return true
			}
		}
		return false
	})
	eventually(t, "A sees sender folder transfer completed", func() bool {
		for _, tr := range a.Snapshot().Transfers {
			if tr.Direction == "send" && tr.Name == "项目资料" && tr.Status == "completed" {
				return true
			}
		}
		return false
	})

	gotA, err := os.ReadFile(filepath.Join(completed.Path, "readme.txt"))
	if err != nil || !bytes.Equal(gotA, fileA) {
		t.Fatalf("readme.txt mismatch: err=%v len=%d", err, len(gotA))
	}
	gotB, err := os.ReadFile(filepath.Join(completed.Path, "文档", "子目录", "data.bin"))
	if err != nil || !bytes.Equal(gotB, fileB) {
		t.Fatalf("nested data.bin mismatch: err=%v len=%d", err, len(gotB))
	}
	if info, err := os.Stat(filepath.Join(completed.Path, "空目录")); err != nil || !info.IsDir() {
		t.Fatalf("empty subdirectory not preserved: err=%v", err)
	}
}

func TestGoIMNativeFolderRejectsOldPeerAndInvalidRelPaths(t *testing.T) {
	a, b := testNode(t, "A"), testNode(t, "B")
	connectNodes(t, a, b)
	conv := direct(t, a, b)

	// Simulate an older GoIM peer (< 0.3.7) without FolderSupported.
	a.mu.Lock()
	for i := range a.data.State.Peers {
		if a.data.State.Peers[i].ID == b.Snapshot().Self.ID {
			a.data.State.Peers[i].FolderSupported = false
		}
	}
	a.mu.Unlock()

	src := filepath.Join(t.TempDir(), "test-folder")
	if err := os.MkdirAll(src, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	err := a.sendFile(conv, src, false, "")
	if err == nil || !strings.Contains(err.Error(), "0.3.7") {
		t.Fatalf("expected upgrade hint for legacy GoIM peer, got %v", err)
	}

	for _, bad := range []string{"", "../escape", "/abs", "a\\b", "a/../b", "CON/x.txt", "sub/."} {
		if err := validateGoIMRelPath(bad); err == nil {
			t.Fatalf("validateGoIMRelPath accepted invalid path %q", bad)
		}
	}
}

func TestGoIMFolderQuotaAndDiskSpacePrecheck(t *testing.T) {
	// H1: Reject oversized folder offers in validTransferFile.
	oversized := domain.File{
		ID:     strings.Repeat("a", 32),
		Hash:   strings.Repeat("b", 64),
		Name:   "huge",
		Folder: true,
		Size:   maxGoIMFolderTotalBytes + 1,
	}
	if validTransferFile(oversized) {
		t.Fatal("validTransferFile accepted folder offer exceeding total byte quota")
	}
	oversized.Size = 1<<63 - 1
	if validTransferFile(oversized) {
		t.Fatal("validTransferFile accepted math.MaxInt64 folder offer")
	}

	// H1: Insufficient disk space fails before writing and leaves no staging dir behind.
	a, b := testNode(t, "发送方"), testNode(t, "接收方")
	connectNodes(t, a, b)
	conv := direct(t, a, b)

	src := filepath.Join(t.TempDir(), "disk-check-dir")
	if err := os.MkdirAll(src, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "payload.bin"), bytes.Repeat([]byte("A"), 4096), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.sendFile(conv, src, false, ""); err != nil {
		t.Fatal(err)
	}
	var recv domain.Transfer
	eventually(t, "B receives folder offer", func() bool {
		for _, tr := range b.Snapshot().Transfers {
			if tr.Direction == "receive" && tr.Name == "disk-check-dir" && tr.Status == "offered" {
				recv = tr
				return true
			}
		}
		return false
	})

	origAvail := goimDirAvailableBytes
	goimDirAvailableBytes = func(string) (uint64, error) { return 1024, nil }
	defer func() { goimDirAvailableBytes = origAvail }()

	if err := b.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: recv.ID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "B fails folder download on insufficient disk space", func() bool {
		for _, tr := range b.Snapshot().Transfers {
			if tr.ID == recv.ID && tr.Status == "failed" && strings.Contains(tr.Error, "空间不足") {
				return true
			}
		}
		return false
	})
}

func TestGoIMFolderDetectsSameSizeMidTransferModification(t *testing.T) {
	// M3: Modifying a file with the same size mid-transfer must fail both sides and never complete.
	a, b := testNode(t, "发送方"), testNode(t, "接收方")
	connectNodes(t, a, b)
	conv := direct(t, a, b)

	src := filepath.Join(t.TempDir(), "toctou-dir")
	if err := os.MkdirAll(src, 0700); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(src, "big.bin")
	origData := bytes.Repeat([]byte{0x11}, 512<<10) // 512 KiB (> 256 KiB read chunk)
	if err := os.WriteFile(targetFile, origData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.sendFile(conv, src, false, ""); err != nil {
		t.Fatal(err)
	}
	var recv domain.Transfer
	eventually(t, "B receives toctou offer", func() bool {
		for _, tr := range b.Snapshot().Transfers {
			if tr.Direction == "receive" && tr.Name == "toctou-dir" && tr.Status == "offered" {
				recv = tr
				return true
			}
		}
		return false
	})

	origHook := goimDirBeforeReadHook
	goimDirBeforeReadHook = func(rel string) {
		if rel == "big.bin" {
			mutated := bytes.Repeat([]byte{0x22}, len(origData))
			_ = os.WriteFile(targetFile, mutated, 0600)
			future := os.FileMode(0)
			_ = future
			// Ensure mtime visibly advances even on coarse filesystem timestamps.
			if info, err := os.Stat(targetFile); err == nil {
				next := info.ModTime().Add(5 * 1e9)
				_ = os.Chtimes(targetFile, next, next)
			}
		}
	}
	defer func() { goimDirBeforeReadHook = origHook }()

	if err := b.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: recv.ID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "receiver fails on mid-transfer file mutation", func() bool {
		for _, tr := range b.Snapshot().Transfers {
			if tr.ID == recv.ID && tr.Status == "failed" {
				return true
			}
		}
		return false
	})
	eventually(t, "sender fails on mid-transfer file mutation", func() bool {
		for _, tr := range a.Snapshot().Transfers {
			if tr.Direction == "send" && tr.Name == "toctou-dir" && tr.Status == "failed" {
				return true
			}
		}
		return false
	})
}
