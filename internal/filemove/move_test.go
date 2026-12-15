package filemove

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExclusiveMovesFileAndPreservesExisting(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "stage.tmp")
	dst := filepath.Join(dir, "final.txt")
	if err := os.WriteFile(src, []byte("payload"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Exclusive(src, dst); err != nil {
		t.Fatalf("Exclusive file move failed: %v", err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("stage still exists: %v", err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "payload" {
		t.Fatalf("published content = %q, %v", got, err)
	}

	other := filepath.Join(dir, "stage2.tmp")
	if err := os.WriteFile(other, []byte("overwrite"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Exclusive(other, dst); err == nil {
		t.Fatal("Exclusive overwrote an existing destination file")
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "payload" {
		t.Fatalf("existing destination changed: %q, %v", got, err)
	}
}

func TestExclusiveMovesDirectoryAndPreservesExisting(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "stage-dir")
	dst := filepath.Join(dir, "final-dir")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "a.txt"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Exclusive(src, dst); err != nil {
		t.Fatalf("Exclusive directory move failed: %v", err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("stage dir still exists: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dst, "nested", "a.txt")); err != nil || string(got) != "ok" {
		t.Fatalf("published dir content = %q, %v", got, err)
	}

	other := filepath.Join(dir, "stage-dir-2")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Exclusive(other, dst); err == nil {
		t.Fatal("Exclusive overwrote an existing destination directory")
	}
}
