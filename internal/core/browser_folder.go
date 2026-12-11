package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"goim/internal/domain"
)

// URLs contain stable entry IDs. ID zero refers to the shared root.
type shareFolderEntry struct {
	ID        int `json:",omitempty"`
	Path      string
	Parent    int
	Folder    bool
	Size      int64
	Modified  time.Time
	Downloads uint64 `json:",omitempty"`
}

// Entry IDs are stable across rescans. Older manifests used their slice
// position as the ID; the first rescan preserves all existing bookmarks.
func (r browserShare) entryID(i int) int {
	if id := r.Entries[i].ID; id != 0 {
		return id
	}
	return i + 1
}
func (r browserShare) entry(id int) (shareFolderEntry, bool) {
	for i, e := range r.Entries {
		if r.entryID(i) == id {
			return e, true
		}
	}
	return shareFolderEntry{}, false
}

func prepareFolder(ctx context.Context, source string, record browserShare) (domain.File, browserShare, error) {
	var file domain.File
	absolute, err := filepath.Abs(source)
	if err == nil {
		absolute, err = canonicalSharePath(absolute)
	}
	if err != nil {
		return file, record, err
	}
	if filepath.Dir(absolute) == absolute {
		return file, record, errors.New("请选择一个具体文件夹，不能共享整个磁盘")
	}
	root, err := openSharedRoot(absolute)
	if err != nil {
		return file, record, err
	}
	defer root.Close()
	if err := ctx.Err(); err != nil {
		return file, record, err
	}
	dirMod, rootChildren, err := readSingleSharedDir(root, ".", 0)
	if err != nil {
		return file, record, err
	}
	topCount, topSize, hasSubdirs := summarizeRootEntries(rootChildren)
	record.Modified = dirMod
	record.TopLevelEntries = topCount
	record.TopLevelSize = topSize
	record.HasSubdirs = hasSubdirs
	record.Entries = nil
	record.EntryDownloads = nil
	file = domain.File{ID: newID(), Name: filepath.Base(absolute), SourcePath: absolute, Shared: true, ShareFolder: true, CreatedAt: time.Now()}
	return file, record, nil
}

func (n *Node) shareFolder(source string, record browserShare) error {
	f, record, err := prepareFolder(n.ctx, source, record)
	if err != nil {
		return err
	}
	absolute := f.SourcePath
	root, err := openSharedRoot(absolute)
	if err != nil {
		return err
	}
	_, rootChildren, dirMod, _, lastID, err := n.syncShareDirectory(f.ID, root, 0)
	_ = root.Close()
	if err != nil {
		n.deleteShareIndex(f.ID)
		return err
	}
	topCount, topSize, hasSubdirs := summarizeRootEntries(rootChildren)
	record.Modified = dirMod
	record.LastID = lastID
	record.TopLevelEntries = topCount
	record.TopLevelSize = topSize
	record.HasSubdirs = hasSubdirs
	duplicate := false
	err = n.durable(func(p *persisted) []pending {
		s := &p.State
		for _, f := range s.Files {
			if f.Shared && f.SenderID == s.Self.ID &&
				(f.SourcePath == absolute || runtime.GOOS == "windows" && strings.EqualFold(f.SourcePath, absolute)) {
				duplicate = true
				return nil
			}
		}
		f.SenderID = s.Self.ID
		if p.BrowserShares == nil {
			p.BrowserShares = make(map[string]browserShare)
		}
		p.BrowserShares[f.ID] = record
		s.Files = append(s.Files, f)
		return nil
	})
	if err != nil || duplicate {
		n.deleteShareIndex(f.ID)
	}
	if err == nil && duplicate {
		err = errors.New("这个文件夹已在共享中，请从项目菜单管理链接或密码")
	}
	return err
}

func folderPageURL(base string, id int) string {
	if id == 0 {
		return base
	}
	return base + "?dir=" + strconv.Itoa(id)
}

func (n *Node) renderFolderShare(w http.ResponseWriter, r *http.Request, file domain.File, record browserShare, page sharePageData) {
	id := 0
	page.Current = "文件列表"
	page.Crumbs = []shareCrumb{{Name: file.Name, URL: page.Path}}
	if value := r.URL.Query().Get("dir"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 0 {
			page.Error = "这个文件夹不在分享范围内。"
			renderShare(w, r, http.StatusNotFound, page)
			return
		}
		id = parsed
		if id > 0 {
			entry, ok := n.lookupShareIndexEntry(file.ID, id)
			if !ok || !entry.Folder {
				page.Error = "这个文件夹不在分享范围内。"
				renderShare(w, r, http.StatusNotFound, page)
				return
			}
			page.Current = path.Base(entry.Path)
			page.ParentURL = folderPageURL(page.Path, entry.Parent)
			var ancestors []shareCrumb
			for parent := id; parent > 0; {
				a, ok := n.lookupShareIndexEntry(file.ID, parent)
				if !ok {
					http.NotFound(w, r)
					return
				}
				ancestors = append(ancestors, shareCrumb{path.Base(a.Path), folderPageURL(page.Path, a.ID)})
				parent = a.Parent
			}
			slices.Reverse(ancestors)
			page.Crumbs = append(page.Crumbs, ancestors...)
		}
	}
	page.Crumbs[len(page.Crumbs)-1].URL = ""
	root, err := openSharedRoot(file.SourcePath)
	if err != nil {
		page.Error = "分享的文件夹已移走，或暂时无法访问。"
		renderShare(w, r, http.StatusGone, page)
		return
	}
	defer root.Close()
	_, children, _, _, _, err := n.syncShareDirectory(file.ID, root, id)
	if err != nil {
		page.Error = "分享的文件夹已移走，或暂时无法访问。"
		renderShare(w, r, http.StatusGone, page)
		return
	}
	var folders, files int
	page.DirectoryID = id
	for _, entry := range children {
		name := path.Base(entry.Path)
		if entry.Folder {
			folders++
			page.Items = append(page.Items, sharePageItem{Name: name, Folder: true, Style: "folder", URL: folderPageURL(page.Path, entry.ID)})
		} else {
			files++
			url := page.Path + "/download?file=" + strconv.Itoa(entry.ID)
			page.Items = append(page.Items, webFileItem(name, "", entry.Size, entry.Modified, url))
		}
		page.Items[len(page.Items)-1].SelectID = strconv.Itoa(entry.ID)
	}
	switch {
	case folders == 0:
		page.Count = fmt.Sprintf("%d 个文件", files)
	case files == 0:
		page.Count = fmt.Sprintf("%d 个文件夹", folders)
	default:
		page.Count = fmt.Sprintf("%d 个文件夹 · %d 个文件", folders, files)
	}
	page.Ready = true
	renderShare(w, r, http.StatusOK, page)
}

func (n *Node) downloadFolderFile(w http.ResponseWriter, r *http.Request, file domain.File, record browserShare, base string) {
	id, err := strconv.Atoi(r.URL.Query().Get("file"))
	if err != nil || id <= 0 {
		renderShare(w, r, http.StatusNotFound, sharePageData{Path: base, Error: "这个文件不在分享范围内。"})
		return
	}
	entry, ok := n.lookupShareIndexEntry(file.ID, id)
	if !ok || entry.Folder {
		renderShare(w, r, http.StatusNotFound, sharePageData{Path: base, Error: "这个文件不在分享范围内。"})
		return
	}
	root, err := openSharedRoot(file.SourcePath)
	if err == nil {
		defer root.Close()
		var input *os.File
		input, err = openSharedFolderEntry(root, entry)
		if err == nil {
			defer input.Close()
			source, current, active := n.lookupShare(record.Token)
			if !active || source.ID != file.ID || current.Unavailable || current.Password.set() && !n.hasShareSession(r, current) {
				http.NotFound(w, r)
				return
			}
			name := path.Base(entry.Path)
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
			n.serveShareDownload(w, r, file.ID, id, name, entry.Modified, entry.Size, input)
			return
		}
	}
	renderShare(w, r, http.StatusGone, sharePageData{Path: base, Error: "文件已移动或修改，请返回共享目录查看最新内容。"})
}

// ListOwnedShareDir lazily syncs and returns one directory level of a locally
// shared folder for the desktop "My Shares" folder browser.
func (n *Node) ListOwnedShareDir(fileID string, dirID int) ([]domain.ShareFolderEntry, error) {
	n.mu.Lock()
	f := n.data.State.File(fileID)
	rec := n.data.BrowserShares[fileID]
	stats := n.data.State.Settings.ShareDownloadStats
	own := f.Shared && f.ShareFolder && f.SenderID == n.data.State.Self.ID && !rec.Unavailable
	n.mu.Unlock()
	if !own {
		return nil, errors.New("分享已失效或不可用")
	}
	root, err := openSharedRoot(f.SourcePath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	_, entries, _, _, _, err := n.syncShareDirectory(fileID, root, dirID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ShareFolderEntry, 0, len(entries))
	for _, e := range entries {
		row := domain.ShareFolderEntry{
			ID:     e.ID,
			Parent: e.Parent,
			Path:   e.Path,
			Folder: e.Folder,
			Size:   e.Size,
		}
		if stats && !row.Folder {
			row.Downloads = e.Downloads
		}
		out = append(out, row)
	}
	return out, nil
}

func openSharedFolderEntry(root *os.Root, entry shareFolderEntry) (*os.File, error) {
	for parent := path.Dir(entry.Path); parent != "."; parent = path.Dir(parent) {
		dir, err := root.Lstat(filepath.FromSlash(parent))
		if err != nil || !dir.IsDir() {
			return nil, fs.ErrNotExist
		}
	}
	name := filepath.FromSlash(entry.Path)
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}
	input, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	after, err := input.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) ||
		after.Size() != entry.Size || !after.ModTime().Equal(entry.Modified) {
		input.Close()
		return nil, fs.ErrNotExist
	}
	return input, nil
}

func openSharedRoot(source string) (*os.Root, error) {
	// Sources are canonicalized when chosen. Reject a subsequently redirected
	// ancestor as well as a link in place of the shared directory itself.
	canonical, err := canonicalSharePath(source)
	if err != nil || canonical != source && !(runtime.GOOS == "windows" && strings.EqualFold(canonical, source)) {
		return nil, fs.ErrNotExist
	}
	return openRealDirectory(source)
}

// The final component must be a real directory and match the opened handle.
func openRealDirectory(source string) (*os.Root, error) {
	before, err := os.Lstat(source)
	if err != nil || !before.IsDir() {
		return nil, fs.ErrNotExist
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		root.Close()
		return nil, fs.ErrNotExist
	}
	return root, nil
}
