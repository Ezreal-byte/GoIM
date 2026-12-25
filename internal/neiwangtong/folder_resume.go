package neiwangtong

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type directoryTarget struct {
	path     string
	manifest string
}

// prepareBatch validates the staged directory against the incoming manifest
// batch. For the first batch (baseIndex == 0), a changed or unversioned
// manifest wipes the staging tree and any prior batch markers. For subsequent
// batches (baseIndex > 0), the already-received files from earlier batches are
// preserved and resume is enabled only when this batch's marker matches.
func (d directoryTarget) prepareBatch(header []byte, baseIndex int, manifest []byte, items []directoryItem) (bool, error) {
	if d.manifest == "" {
		return false, nil
	}
	versioned := true
	for _, item := range items {
		if item.size > 0 && item.modified.IsZero() {
			versioned = false
			break
		}
	}
	h := sha256.New()
	if baseIndex == 0 {
		h.Write(header)
	}
	h.Write(manifest[folderManifestHead:])
	revision := h.Sum(nil)
	marker := d.manifest
	if baseIndex > 0 {
		marker = d.manifest + ".batch." + strconv.Itoa(baseIndex)
	}
	saved, err := os.ReadFile(marker)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if versioned && bytes.Equal(revision, saved) {
		if err := os.MkdirAll(d.path, 0700); err != nil {
			return false, err
		}
		return true, nil
	}
	if baseIndex == 0 {
		// Invalidate the saved version and any prior batch markers before replacing the tree.
		if err := os.Remove(d.manifest); err != nil && !os.IsNotExist(err) {
			return false, err
		}
		if entries, err := os.ReadDir(filepath.Dir(d.manifest)); err == nil {
			prefix := filepath.Base(d.manifest) + ".batch."
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), prefix) {
					_ = os.Remove(filepath.Join(filepath.Dir(d.manifest), entry.Name()))
				}
			}
		}
		if err := os.RemoveAll(d.path); err != nil {
			return false, err
		}
		if err := os.MkdirAll(d.path, 0700); err != nil {
			return false, err
		}
	} else {
		if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
			return false, err
		}
	}
	if versioned {
		if err := os.WriteFile(marker, revision, 0600); err != nil {
			return false, err
		}
	}
	return false, nil
}

func (d directoryTarget) offsets(root *os.Root, items []directoryItem) ([]int64, error) {
	offsets := make([]int64, len(items))
	if d.manifest == "" {
		return offsets, nil
	}
	for i, item := range items {
		if item.size == 0 {
			continue
		}
		info, err := root.Lstat(filepath.FromSlash(item.relative))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("内网通文件夹暂存文件无效")
		}
		if info.Size() <= item.size {
			// The original closes the stream when asked for an offset at EOF.
			// Fetch the final byte again for an already staged file.
			offsets[i] = min(info.Size(), item.size-1)
		}
	}
	return offsets, nil
}
