package core

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

var (
	shareIndexBucket         = []byte("share_index")
	shareIndexMetaKey        = []byte("meta")
	shareIndexIDBucket       = []byte("id")
	shareIndexPathBucket     = []byte("path")
	shareIndexChildrenBucket = []byte("children")
	shareIndexDirBucket      = []byte("dir")
)

const (
	maxShareFolderDepth     = 64
	maxSweepIndexedEntries  = 512
	maxSweepSubdirPeekCount = 32
)

type shareIndexMeta struct {
	LastID int `json:"last_id"`
}

type shareIndexDirState struct {
	Modified time.Time `json:"modified"`
}

func shareIndexIDKey(id int) []byte {
	var key [8]byte
	binary.BigEndian.PutUint64(key[:], uint64(id))
	return key[:]
}

func shareIndexChildKey(parentID, childID int) []byte {
	var key [16]byte
	binary.BigEndian.PutUint64(key[0:8], uint64(parentID))
	binary.BigEndian.PutUint64(key[8:16], uint64(childID))
	return key[:]
}

func shareIndexParentPrefix(parentID int) []byte {
	var prefix [8]byte
	binary.BigEndian.PutUint64(prefix[:], uint64(parentID))
	return prefix[:]
}

func ensureShareProjectBuckets(tx *bolt.Tx, fileID string) (*bolt.Bucket, *bolt.Bucket, *bolt.Bucket, *bolt.Bucket, *bolt.Bucket, error) {
	root, err := tx.CreateBucketIfNotExists(shareIndexBucket)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	proj, err := root.CreateBucketIfNotExists([]byte(fileID))
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	idB, err := proj.CreateBucketIfNotExists(shareIndexIDBucket)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	pathB, err := proj.CreateBucketIfNotExists(shareIndexPathBucket)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	childB, err := proj.CreateBucketIfNotExists(shareIndexChildrenBucket)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	dirB, err := proj.CreateBucketIfNotExists(shareIndexDirBucket)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	return proj, idB, pathB, childB, dirB, nil
}

func readShareIndexMeta(proj *bolt.Bucket) shareIndexMeta {
	var meta shareIndexMeta
	if raw := proj.Get(shareIndexMetaKey); len(raw) > 0 {
		_ = json.Unmarshal(raw, &meta)
	}
	return meta
}

func writeShareIndexMeta(proj *bolt.Bucket, meta shareIndexMeta) error {
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return proj.Put(shareIndexMetaKey, raw)
}

func putShareIndexEntry(idB, pathB, childB *bolt.Bucket, entry shareFolderEntry) error {
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	idKey := shareIndexIDKey(entry.ID)
	if err := idB.Put(idKey, raw); err != nil {
		return err
	}
	if err := pathB.Put([]byte(entry.Path), idKey); err != nil {
		return err
	}
	return childB.Put(shareIndexChildKey(entry.Parent, entry.ID), idKey)
}

func deleteShareIndexSubtree(idB, pathB, childB, dirB *bolt.Bucket, entry shareFolderEntry) error {
	if entry.Folder {
		prefix := shareIndexParentPrefix(entry.ID)
		var kids []shareFolderEntry
		c := childB.Cursor()
		for k, v := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, v = c.Next() {
			if raw := idB.Get(v); len(raw) > 0 {
				var kid shareFolderEntry
				if json.Unmarshal(raw, &kid) == nil {
					kids = append(kids, kid)
				}
			}
		}
		for _, kid := range kids {
			if err := deleteShareIndexSubtree(idB, pathB, childB, dirB, kid); err != nil {
				return err
			}
		}
		if dirB != nil {
			_ = dirB.Delete([]byte(entry.Path))
		}
	}
	_ = childB.Delete(shareIndexChildKey(entry.Parent, entry.ID))
	_ = pathB.Delete([]byte(entry.Path))
	return idB.Delete(shareIndexIDKey(entry.ID))
}

func summarizeRootEntries(entries []shareFolderEntry) (count int, size int64, hasSubdirs bool) {
	count = len(entries)
	for _, e := range entries {
		if e.Folder {
			hasSubdirs = true
		} else {
			size += e.Size
		}
	}
	return count, size, hasSubdirs
}

// migrateLegacyShareIndexes moves pre-lazy full-tree BrowserShares.Entries out
// of the main persisted JSON blob into the dedicated share_index BoltDB bucket,
// preserving every existing numeric entry ID and download counter.
func migrateLegacyShareIndexes(db *bolt.DB, data *persisted) bool {
	if db == nil || len(data.BrowserShares) == 0 {
		return false
	}
	migrated := false
	_ = db.Update(func(tx *bolt.Tx) error {
		for fileID, rec := range data.BrowserShares {
			if len(rec.Entries) == 0 && len(rec.EntryDownloads) == 0 {
				continue
			}
			proj, idB, pathB, childB, dirB, err := ensureShareProjectBuckets(tx, fileID)
			if err != nil {
				return err
			}
			meta := readShareIndexMeta(proj)
			if rec.LastID > meta.LastID {
				meta.LastID = rec.LastID
			}
			var rootKids []shareFolderEntry
			for i, e := range rec.Entries {
				e.ID = rec.entryID(i)
				if e.ID > meta.LastID {
					meta.LastID = e.ID
				}
				if !e.Folder {
					if dl := rec.EntryDownloads[e.ID]; dl > 0 {
						e.Downloads = dl
					}
				}
				if err := putShareIndexEntry(idB, pathB, childB, e); err != nil {
					return err
				}
				if e.Parent == 0 {
					rootKids = append(rootKids, e)
				}
				if e.Folder {
					if raw, err := json.Marshal(shareIndexDirState{Modified: e.Modified}); err == nil {
						_ = dirB.Put([]byte(e.Path), raw)
					}
				}
			}
			if raw, err := json.Marshal(shareIndexDirState{Modified: rec.Modified}); err == nil {
				_ = dirB.Put([]byte("."), raw)
			}
			if err := writeShareIndexMeta(proj, meta); err != nil {
				return err
			}
			topCount, topSize, hasSubdirs := summarizeRootEntries(rootKids)
			rec.LastID = meta.LastID
			rec.TopLevelEntries = topCount
			rec.TopLevelSize = topSize
			rec.HasSubdirs = hasSubdirs
			rec.Entries = nil
			rec.EntryDownloads = nil
			data.BrowserShares[fileID] = rec
			migrated = true
		}
		return nil
	})
	return migrated
}

func (n *Node) deleteShareIndex(fileID string) {
	if n.db == nil || fileID == "" {
		return
	}
	_ = n.db.Update(func(tx *bolt.Tx) error {
		root := tx.Bucket(shareIndexBucket)
		if root == nil {
			return nil
		}
		return root.DeleteBucket([]byte(fileID))
	})
}

func (n *Node) initShareIndexLastID(fileID string, lastID int) {
	if n.db == nil || fileID == "" || lastID <= 0 {
		return
	}
	_ = n.db.Update(func(tx *bolt.Tx) error {
		proj, _, _, _, _, err := ensureShareProjectBuckets(tx, fileID)
		if err != nil {
			return err
		}
		meta := readShareIndexMeta(proj)
		if lastID > meta.LastID {
			meta.LastID = lastID
			return writeShareIndexMeta(proj, meta)
		}
		return nil
	})
}

func (n *Node) lookupShareIndexEntry(fileID string, entryID int) (shareFolderEntry, bool) {
	if n.db == nil || fileID == "" || entryID <= 0 {
		return shareFolderEntry{}, false
	}
	var entry shareFolderEntry
	var found bool
	_ = n.db.View(func(tx *bolt.Tx) error {
		root := tx.Bucket(shareIndexBucket)
		if root == nil {
			return nil
		}
		proj := root.Bucket([]byte(fileID))
		if proj == nil {
			return nil
		}
		idB := proj.Bucket(shareIndexIDBucket)
		if idB == nil {
			return nil
		}
		raw := idB.Get(shareIndexIDKey(entryID))
		if len(raw) == 0 {
			return nil
		}
		if json.Unmarshal(raw, &entry) == nil {
			found = true
		}
		return nil
	})
	return entry, found
}

func (n *Node) listShareIndexDir(fileID string, dirID int) []shareFolderEntry {
	if n.db == nil || fileID == "" || dirID < 0 {
		return nil
	}
	var out []shareFolderEntry
	_ = n.db.View(func(tx *bolt.Tx) error {
		root := tx.Bucket(shareIndexBucket)
		if root == nil {
			return nil
		}
		proj := root.Bucket([]byte(fileID))
		if proj == nil {
			return nil
		}
		idB := proj.Bucket(shareIndexIDBucket)
		childB := proj.Bucket(shareIndexChildrenBucket)
		if idB == nil || childB == nil {
			return nil
		}
		prefix := shareIndexParentPrefix(dirID)
		c := childB.Cursor()
		for k, v := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, v = c.Next() {
			if raw := idB.Get(v); len(raw) > 0 {
				var e shareFolderEntry
				if json.Unmarshal(raw, &e) == nil {
					out = append(out, e)
				}
			}
		}
		return nil
	})
	sortShareFolderEntries(out)
	return out
}

// listShareIndexBounded returns up to limit already-indexed entries from
// share_index so local "My Shares" views and download-count summaries stay
// responsive without ever walking or loading tens of thousands of unvisited files.
func (n *Node) listShareIndexBounded(fileID string, limit int) []shareFolderEntry {
	if n.db == nil || fileID == "" || limit <= 0 {
		return nil
	}
	var out []shareFolderEntry
	_ = n.db.View(func(tx *bolt.Tx) error {
		root := tx.Bucket(shareIndexBucket)
		if root == nil {
			return nil
		}
		proj := root.Bucket([]byte(fileID))
		if proj == nil {
			return nil
		}
		idB := proj.Bucket(shareIndexIDBucket)
		if idB == nil {
			return nil
		}
		c := idB.Cursor()
		for k, v := c.First(); k != nil && len(out) < limit; k, v = c.Next() {
			var e shareFolderEntry
			if json.Unmarshal(v, &e) == nil {
				out = append(out, e)
			}
		}
		return nil
	})
	sortShareFolderEntries(out)
	return out
}

func sortShareFolderEntries(entries []shareFolderEntry) {
	slices.SortStableFunc(entries, func(a, b shareFolderEntry) int {
		if a.Folder != b.Folder {
			if a.Folder {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(path.Base(a.Path)), strings.ToLower(path.Base(b.Path)))
	})
}

func validateSharedDirAncestors(root *os.Root, relPath string) error {
	if relPath == "." || relPath == "" {
		return nil
	}
	if strings.Count(relPath, "/") >= maxShareFolderDepth {
		return fs.ErrNotExist
	}
	for p := relPath; p != "." && p != ""; p = path.Dir(p) {
		fi, err := root.Lstat(filepath.FromSlash(p))
		if err != nil || !fi.IsDir() {
			return fs.ErrNotExist
		}
	}
	return nil
}

func readSingleSharedDir(root *os.Root, relPath string, parentID int) (time.Time, []shareFolderEntry, error) {
	if err := validateSharedDirAncestors(root, relPath); err != nil {
		return time.Time{}, nil, err
	}
	osRel := filepath.FromSlash(relPath)
	stat, err := root.Lstat(osRel)
	if err != nil || !stat.IsDir() {
		return time.Time{}, nil, fs.ErrNotExist
	}
	dirFile, err := root.Open(osRel)
	if err != nil {
		return time.Time{}, nil, err
	}
	raw, err := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if err != nil {
		return time.Time{}, nil, err
	}
	children := make([]shareFolderEntry, 0, len(raw))
	for _, de := range raw {
		name := de.Name()
		if name == "" || strings.HasPrefix(name, ".") {
			continue
		}
		if !de.IsDir() && !de.Type().IsRegular() {
			continue
		}
		childPath := name
		if relPath != "." && relPath != "" {
			childPath = relPath + "/" + name
		}
		if strings.Count(childPath, "/") >= maxShareFolderDepth {
			continue
		}
		fi, err := root.Lstat(filepath.FromSlash(childPath))
		if err != nil {
			continue
		}
		isDir := fi.IsDir()
		if !isDir && !fi.Mode().IsRegular() {
			continue
		}
		e := shareFolderEntry{
			Path:     childPath,
			Parent:   parentID,
			Folder:   isDir,
			Modified: fi.ModTime(),
		}
		if !isDir {
			e.Size = fi.Size()
		}
		children = append(children, e)
	}
	return stat.ModTime(), children, nil
}

// syncShareDirectory performs a single-level ReadDir on dirID inside root and
// incrementally reconciles only that directory's entries in BoltDB share_index.
func (n *Node) syncShareDirectory(fileID string, root *os.Root, dirID int) (dirEntry shareFolderEntry, children []shareFolderEntry, dirMod time.Time, changed bool, lastID int, err error) {
	if n.db == nil || fileID == "" || dirID < 0 {
		return shareFolderEntry{}, nil, time.Time{}, false, 0, fs.ErrNotExist
	}
	relPath := "."
	if dirID > 0 {
		var ok bool
		dirEntry, ok = n.lookupShareIndexEntry(fileID, dirID)
		if !ok || !dirEntry.Folder {
			return shareFolderEntry{}, nil, time.Time{}, false, 0, fs.ErrNotExist
		}
		relPath = dirEntry.Path
	}
	dirMod, liveChildren, err := readSingleSharedDir(root, relPath, dirID)
	if err != nil {
		return shareFolderEntry{}, nil, time.Time{}, false, 0, err
	}

	err = n.db.Update(func(tx *bolt.Tx) error {
		proj, idB, pathB, childB, dirB, err := ensureShareProjectBuckets(tx, fileID)
		if err != nil {
			return err
		}
		meta := readShareIndexMeta(proj)
		wasLoaded := len(dirB.Get([]byte(relPath))) > 0
		prefix := shareIndexParentPrefix(dirID)
		existing := make(map[string]shareFolderEntry)
		c := childB.Cursor()
		for k, v := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, v = c.Next() {
			if raw := idB.Get(v); len(raw) > 0 {
				var e shareFolderEntry
				if json.Unmarshal(raw, &e) == nil {
					existing[e.Path] = e
				}
			}
		}

		seen := make(map[string]bool, len(liveChildren))
		result := make([]shareFolderEntry, 0, len(liveChildren))
		mutated := false
		for _, live := range liveChildren {
			seen[live.Path] = true
			if old, ok := existing[live.Path]; ok {
				same := old.Folder == live.Folder && (live.Folder || old.Size == live.Size && old.Modified.Equal(live.Modified))
				if same {
					if live.Folder && !old.Modified.Equal(live.Modified) {
						old.Modified = live.Modified
						if err := putShareIndexEntry(idB, pathB, childB, old); err != nil {
							return err
						}
					}
					result = append(result, old)
					continue
				}
				if err := deleteShareIndexSubtree(idB, pathB, childB, dirB, old); err != nil {
					return err
				}
				mutated = true
			} else {
				mutated = true
			}
			meta.LastID++
			live.ID = meta.LastID
			if err := putShareIndexEntry(idB, pathB, childB, live); err != nil {
				return err
			}
			result = append(result, live)
		}

		for p, old := range existing {
			if !seen[p] {
				if err := deleteShareIndexSubtree(idB, pathB, childB, dirB, old); err != nil {
					return err
				}
				mutated = true
			}
		}
		if wasLoaded && mutated {
			changed = true
		}

		if raw, err := json.Marshal(shareIndexDirState{Modified: dirMod}); err == nil {
			_ = dirB.Put([]byte(relPath), raw)
		}
		if err := writeShareIndexMeta(proj, meta); err != nil {
			return err
		}
		lastID = meta.LastID
		sortShareFolderEntries(result)
		children = result
		return nil
	})
	return dirEntry, children, dirMod, changed, lastID, err
}

// ensureShareIndexPath guarantees that relPath (and its parent dirs) have
// stable positive IDs in share_index, used when ZIP archiving streams through
// directories not previously visited individually.
func (n *Node) ensureShareIndexPath(fileID, relPath string, folder bool, size int64, mod time.Time) (int, error) {
	if n.db == nil || fileID == "" || relPath == "" || relPath == "." {
		return 0, errors.New("invalid share path")
	}
	var entryID int
	err := n.db.Update(func(tx *bolt.Tx) error {
		proj, idB, pathB, childB, _, err := ensureShareProjectBuckets(tx, fileID)
		if err != nil {
			return err
		}
		meta := readShareIndexMeta(proj)
		parts := strings.Split(relPath, "/")
		parentID := 0
		curPath := ""
		for i, seg := range parts {
			if curPath == "" {
				curPath = seg
			} else {
				curPath += "/" + seg
			}
			isLast := i == len(parts)-1
			isDir := !isLast || folder
			if rawID := pathB.Get([]byte(curPath)); len(rawID) == 8 {
				id := int(binary.BigEndian.Uint64(rawID))
				if raw := idB.Get(rawID); len(raw) > 0 {
					var existing shareFolderEntry
					if json.Unmarshal(raw, &existing) == nil && existing.Folder == isDir {
						parentID = existing.ID
						if isLast {
							entryID = existing.ID
						}
						continue
					}
				}
				_ = id
			}
			meta.LastID++
			e := shareFolderEntry{
				ID:     meta.LastID,
				Parent: parentID,
				Path:   curPath,
				Folder: isDir,
			}
			if isLast {
				e.Size = size
				e.Modified = mod
				entryID = e.ID
			}
			if err := putShareIndexEntry(idB, pathB, childB, e); err != nil {
				return err
			}
			parentID = e.ID
		}
		return writeShareIndexMeta(proj, meta)
	})
	return entryID, err
}

func (n *Node) recordShareIndexDownloads(fileID string, entryIDs []int) uint64 {
	if n.db == nil || fileID == "" || len(entryIDs) == 0 {
		return 0
	}
	unique := make(map[int]struct{}, len(entryIDs))
	for _, id := range entryIDs {
		if id > 0 {
			unique[id] = struct{}{}
		}
	}
	if len(unique) == 0 {
		return 0
	}
	var added uint64
	_ = n.db.Update(func(tx *bolt.Tx) error {
		root := tx.Bucket(shareIndexBucket)
		if root == nil {
			return nil
		}
		proj := root.Bucket([]byte(fileID))
		if proj == nil {
			return nil
		}
		idB := proj.Bucket(shareIndexIDBucket)
		if idB == nil {
			return nil
		}
		for id := range unique {
			key := shareIndexIDKey(id)
			raw := idB.Get(key)
			if len(raw) == 0 {
				continue
			}
			var e shareFolderEntry
			if json.Unmarshal(raw, &e) != nil || e.Folder {
				continue
			}
			e.Downloads++
			if updated, err := json.Marshal(e); err == nil && idB.Put(key, updated) == nil {
				added++
			}
		}
		return nil
	})
	return added
}

// sweepIndexedShareEntries performs a bounded liveness & change check across
// root and already-indexed directories/entries (never walking tens of thousands
// of unvisited files), so small shares detect nested renames/edits promptly
// while giant folders complete in milliseconds.
func (n *Node) sweepIndexedShareEntries(fileID string, root *os.Root) (changed bool, rootChildren []shareFolderEntry, rootMod time.Time, lastID int, err error) {
	_, rootChildren, rootMod, changed, lastID, err = n.syncShareDirectory(fileID, root, 0)
	if err != nil {
		return false, nil, time.Time{}, 0, err
	}
	// Collect indexed subdirectories and a bounded set of indexed files to check.
	var indexedDirIDs []int
	var indexedFiles []shareFolderEntry
	_ = n.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(shareIndexBucket)
		if b == nil {
			return nil
		}
		proj := b.Bucket([]byte(fileID))
		if proj == nil {
			return nil
		}
		idB := proj.Bucket(shareIndexIDBucket)
		if idB == nil {
			return nil
		}
		c := idB.Cursor()
		for k, v := c.First(); k != nil && len(indexedDirIDs)+len(indexedFiles) < maxSweepIndexedEntries; k, v = c.Next() {
			var e shareFolderEntry
			if json.Unmarshal(v, &e) != nil {
				continue
			}
			if e.Folder {
				indexedDirIDs = append(indexedDirIDs, e.ID)
			} else if e.Parent != 0 {
				indexedFiles = append(indexedFiles, e)
			}
		}
		return nil
	})

	// Re-sync indexed subdirectories (up to bounded limit) so nested renames/adds
	// inside visited or top-level subdirectories bump catalog Version promptly.
	checkedDirs := make(map[int]bool, len(indexedDirIDs))
	synced := 0
	for _, id := range indexedDirIDs {
		if synced >= maxSweepSubdirPeekCount {
			break
		}
		checkedDirs[id] = true
		synced++
		_, _, _, subChanged, subLast, subErr := n.syncShareDirectory(fileID, root, id)
		if subErr != nil {
			changed = true
			continue
		}
		if subChanged {
			changed = true
		}
		if subLast > lastID {
			lastID = subLast
		}
	}

	// Check remaining indexed files for in-place edits whose parent directory
	// timestamp did not change.
	dirtyParents := make(map[int]bool)
	for _, f := range indexedFiles {
		if checkedDirs[f.Parent] {
			continue
		}
		fi, statErr := root.Lstat(filepath.FromSlash(f.Path))
		if statErr != nil || !fi.Mode().IsRegular() || fi.Size() != f.Size || !fi.ModTime().Equal(f.Modified) {
			dirtyParents[f.Parent] = true
		}
	}
	for parentID := range dirtyParents {
		_, _, _, subChanged, subLast, subErr := n.syncShareDirectory(fileID, root, parentID)
		if subErr != nil || subChanged {
			changed = true
		}
		if subLast > lastID {
			lastID = subLast
		}
	}
	return changed, rootChildren, rootMod, lastID, nil
}
