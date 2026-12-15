//go:build linux || darwin

package filemove

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestExclusiveFallbackWhenNoReplaceUnsupported(t *testing.T) {
	origRename, origLink := renameNoReplace, linkFile
	t.Cleanup(func() {
		renameNoReplace, linkFile = origRename, origLink
	})

	for _, tc := range []struct {
		name    string
		renameE error
		linkE   error
	}{
		{name: "EINVAL falls back to linkat", renameE: unix.EINVAL},
		{name: "ENOSYS falls back to linkat", renameE: unix.ENOSYS},
		{name: "EINVAL and EPERM falls back to lstat+rename", renameE: unix.EINVAL, linkE: unix.EPERM},
		{name: "EINVAL and EOPNOTSUPP falls back to lstat+rename", renameE: unix.EINVAL, linkE: unix.EOPNOTSUPP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			renameNoReplace = func(string, string) error { return tc.renameE }
			if tc.linkE != nil {
				linkFile = func(string, string) error { return tc.linkE }
			} else {
				linkFile = origLink
			}

			dir := t.TempDir()
			src := filepath.Join(dir, ".goim-receive-part")
			dst := filepath.Join(dir, "报告.pdf")
			if err := os.WriteFile(src, []byte("file bytes"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := Exclusive(src, dst); err != nil {
				t.Fatalf("fallback move failed: %v", err)
			}
			if _, err := os.Lstat(src); !os.IsNotExist(err) {
				t.Fatalf("source remained after fallback: %v", err)
			}
			if got, err := os.ReadFile(dst); err != nil || string(got) != "file bytes" {
				t.Fatalf("destination content = %q, %v", got, err)
			}

			// Existing destination must not be replaced.
			src2 := filepath.Join(dir, ".goim-receive-part-2")
			if err := os.WriteFile(src2, []byte("other"), 0600); err != nil {
				t.Fatal(err)
			}
			err := Exclusive(src2, dst)
			if !errors.Is(err, unix.EEXIST) {
				t.Fatalf("expected EEXIST on collision, got %v", err)
			}
			if got, err := os.ReadFile(dst); err != nil || string(got) != "file bytes" {
				t.Fatalf("existing destination overwritten: %q, %v", got, err)
			}

			// Directory fallback must work and also refuse collision.
			srcDir := filepath.Join(dir, ".goim-directory-1")
			dstDir := filepath.Join(dir, "项目资料")
			if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(srcDir, "sub", "note.txt"), []byte("dir-ok"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := Exclusive(srcDir, dstDir); err != nil {
				t.Fatalf("directory fallback move failed: %v", err)
			}
			if got, err := os.ReadFile(filepath.Join(dstDir, "sub", "note.txt")); err != nil || string(got) != "dir-ok" {
				t.Fatalf("published directory content = %q, %v", got, err)
			}
			srcDir2 := filepath.Join(dir, ".goim-directory-2")
			if err := os.Mkdir(srcDir2, 0700); err != nil {
				t.Fatal(err)
			}
			if err := Exclusive(srcDir2, dstDir); !errors.Is(err, unix.EEXIST) {
				t.Fatalf("expected EEXIST on directory collision, got %v", err)
			}
		})
	}
}
