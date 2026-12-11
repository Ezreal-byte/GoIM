package core

import (
	"archive/zip"
	"bytes"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

func TestLazyLargeFolderShareBeyondLegacyLimit(t *testing.T) {
	nodeDir := t.TempDir()
	n := testNodeAt(t, "owner", nodeDir)

	// Build a multi-level folder containing 5,200 regular files (> old 4,000 hard limit).
	root := filepath.Join(t.TempDir(), "大型软件库")
	const topDirs = 26
	const filesPerDir = 200
	for d := 0; d < topDirs; d++ {
		dir := filepath.Join(root, fmt.Sprintf("cat-%02d", d))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for f := 0; f < filesPerDir; f++ {
			p := filepath.Join(dir, fmt.Sprintf("item-%03d.bin", f))
			if err := os.WriteFile(p, []byte("payload"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	start := time.Now()
	if err := n.shareFile(root, ""); err != nil {
		t.Fatalf("large folder share failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("lazy folder share took too long (%v); should only read root level", elapsed)
	}

	shared := n.Snapshot().Files[0]
	if !shared.ShareFolder || shared.ShareEntryCount != topDirs {
		t.Fatalf("unexpected root summary: folder=%v entryCount=%d want=%d", shared.ShareFolder, shared.ShareEntryCount, topDirs)
	}

	// Verify main BoltDB app/state JSON did NOT serialize the 5,200 nested files.
	var stateBytes int
	_ = n.db.View(func(tx *bolt.Tx) error {
		if b := tx.Bucket([]byte("app")); b != nil {
			stateBytes = len(b.Get([]byte("state")))
		}
		return nil
	})
	if stateBytes > 64<<10 {
		t.Fatalf("main state JSON bloated to %d bytes; lazy share_index should keep app/state tiny", stateBytes)
	}

	// Browse root, navigate into cat-00 lazily, download one file, and stream a subdirectory ZIP.
	client := &http.Client{Timeout: 10 * time.Second}
	get := func(u string, want int) string {
		t.Helper()
		resp, err := client.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("GET %s = %d, want %d (%v)", u, resp.StatusCode, want, err)
		}
		return string(body)
	}

	rootHTML := get(shared.ShareURL, 200)
	match := regexp.MustCompile(`href="([^"]+)" aria-label="打开文件夹：cat-00"`).FindStringSubmatch(html.UnescapeString(rootHTML))
	if len(match) < 2 {
		t.Fatal("root page missing cat-00 link")
	}
	baseURL, _ := url.Parse(shared.ShareURL)
	subURL, _ := baseURL.Parse(match[1])
	subHTML := get(subURL.String(), 200)
	if !strings.Contains(subHTML, "item-000.bin") || !strings.Contains(subHTML, "item-199.bin") {
		t.Fatal("lazy subdirectory page missing expected files")
	}

	dlMatch := regexp.MustCompile(`href="([^"]+)" aria-label="下载文件：item-000\.bin"`).FindStringSubmatch(html.UnescapeString(subHTML))
	if len(dlMatch) < 2 {
		t.Fatal("missing download link for item-000.bin")
	}
	dlURL, _ := baseURL.Parse(dlMatch[1])
	if got := get(dlURL.String(), 200); got != "payload" {
		t.Fatalf("downloaded bytes = %q, want payload", got)
	}

	// Local desktop OwnedShareBrowserBackend API lazily loads cat-01 on demand.
	rootEntries, err := n.ListOwnedShareDir(shared.ID, 0)
	if err != nil || len(rootEntries) != topDirs {
		t.Fatalf("ListOwnedShareDir root = %d, err=%v", len(rootEntries), err)
	}
	cat01ID := 0
	for _, e := range rootEntries {
		if e.Path == "cat-01" {
			cat01ID = e.ID
			break
		}
	}
	if cat01ID == 0 {
		t.Fatal("cat-01 missing from root entries")
	}
	cat01Entries, err := n.ListOwnedShareDir(shared.ID, cat01ID)
	if err != nil || len(cat01Entries) != filesPerDir {
		t.Fatalf("ListOwnedShareDir cat-01 = %d, want %d (err=%v)", len(cat01Entries), filesPerDir, err)
	}

	// Stream ZIP archive of cat-02 (not even individually browsed yet).
	cat02ID := 0
	for _, e := range rootEntries {
		if e.Path == "cat-02" {
			cat02ID = e.ID
			break
		}
	}
	resp, err := client.PostForm(shared.ShareURL+"/archive", url.Values{"dir": {"0"}, "item": {fmt.Sprint(cat02ID)}})
	if err != nil {
		t.Fatal(err)
	}
	zipBytes, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("archive cat-02 = %d, %v", resp.StatusCode, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil || len(zr.File) != filesPerDir+1 {
		t.Fatalf("archive cat-02 entries = %d, want %d (err=%v)", len(zr.File), filesPerDir+1, err)
	}

	// Restart node and verify bookmarked ?dir=<id> URL for cat-00 still works.
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	n = testNodeAt(t, "owner", nodeDir)
	restartedSubHTML := get(subURL.String(), 200)
	if !strings.Contains(restartedSubHTML, "item-000.bin") {
		t.Fatal("bookmarked lazy subdirectory URL stopped working after restart")
	}
}
