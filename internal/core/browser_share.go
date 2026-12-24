package core

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
	"goim/internal/brand"
	"goim/internal/domain"
	"goim/internal/fileicon"
	"goim/internal/shareclient"
)

type browserShare struct {
	Token           string
	Password        credential
	Modified        time.Time
	LastID          int
	Version         uint64
	MemberKey       string
	Unavailable     bool
	TopLevelEntries int                `json:",omitempty"`
	TopLevelSize    int64              `json:",omitempty"`
	HasSubdirs      bool               `json:",omitempty"`
	Entries         []shareFolderEntry `json:",omitempty"` // legacy pre-lazy DB only; migrated to share_index
	Downloads       uint64             `json:",omitempty"`
	EntryDownloads  map[int]uint64     `json:",omitempty"` // legacy pre-lazy DB only; migrated to share_index
}

type shareLink struct {
	URL        string
	QR         []byte
	version    uint64
	statistics bool
	downloads  uint64
	contents   *domain.ShareFolderContents
	size       int64
}

func publicSharedFile(p *persisted, f domain.File) bool {
	return f.Shared && !p.BrowserShares[f.ID].Unavailable && !f.ShareFolder && f.SenderID == p.State.Self.ID && !p.BrowserShares[f.ID].Password.set()
}

//go:embed share_page.html
var sharePageHTML string

//go:embed share_icons/*.svg
var shareIcons embed.FS

var shareLogo = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(brand.PNG("goim-64")))
var sharePage = template.Must(template.New("share").Funcs(template.FuncMap{
	"logo":        func() template.URL { return shareLogo },
	"uploadLimit": func() int { return webUploadLimit },
	"icon": func(name string) template.URL {
		raw, err := shareIcons.ReadFile("share_icons/" + name + ".svg")
		if err != nil {
			return ""
		}
		return template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(raw))
	},
}).Parse(sharePageHTML))

func randomToken() string {
	var data [24]byte
	rand.Read(data[:])
	return base64.RawURLEncoding.EncodeToString(data[:])
}

func (n *Node) shareFile(path, password string) error {
	var link browserShare
	if password != "" {
		next, err := newCredential(password)
		if err != nil {
			return err
		}
		link.Password = next
	}
	if err := n.startShareServer(); err != nil {
		return err
	}
	link.Token = randomToken()
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return n.shareFolder(path, link)
	}
	return n.sendFileWithLink("", path, true, "", link, nil)
}

func (n *Node) updateSharePassword(id, password string) error {
	var next credential
	if password != "" {
		var err error
		next, err = newCredential(password)
		if err != nil {
			return err
		}
	}
	if err := n.startShareServer(); err != nil {
		return err
	}
	token := randomToken()
	changed := false
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		i := fileIndex(s, id)
		if i < 0 || !s.Files[i].Shared || s.Files[i].SenderID != s.Self.ID {
			return nil
		}
		record := p.BrowserShares[id]
		if record.Token == "" {
			record.Token = token
		}
		record.Version++
		record.Password = next
		if p.BrowserShares == nil {
			p.BrowserShares = make(map[string]browserShare)
		}
		p.BrowserShares[id] = record
		changed = true
		if !next.set() {
			return nil
		}
		return n.revokeShareGrants(p, id, "分享已设置密码")
	})
	if err != nil {
		return err
	}
	if !changed {
		return errors.New("分享已失效")
	}
	n.broadcastCatalog()
	return nil
}

// attachShareLinks runs under n.mu. The bearer URLs never enter persisted
// public state or peer envelopes. QR images are generated once per active URL.
func (n *Node) attachShareLinks(s *domain.State, urls bool) {
	if urls {
		n.attachDeviceShare(s)
	}
	if len(n.data.BrowserShares) == 0 {
		clear(n.webLinks)
		return
	}
	if n.webLinks == nil {
		n.webLinks = make(map[string]shareLink)
	}
	for id := range n.webLinks {
		if _, exists := n.data.BrowserShares[id]; !exists {
			delete(n.webLinks, id)
		}
	}
	for i := range s.Files {
		f := &s.Files[i]
		record, ok := n.data.BrowserShares[f.ID]
		if !ok || !f.Shared || f.SenderID != s.Self.ID {
			continue
		}
		f.ShareUnavailable = record.Unavailable
		f.ShareProtected = record.Password.set()
		if !urls {
			continue
		}
		stats := s.Settings.ShareDownloadStats
		if stats {
			f.ShareDownloadCount = record.Downloads
		}
		if record.Unavailable {
			delete(n.webLinks, f.ID)
			continue
		}
		link := n.webLinks[f.ID]
		if f.ShareFolder {
			link.updateContents(n, f.ID, record, stats)
			f.ShareContents = link.contents
			f.ShareEntryCount, f.Size = record.TopLevelEntries, record.TopLevelSize
		}
		if n.webAddress != "" && record.Token != "" {
			url := "http://" + n.webAddress + "/s/" + record.Token
			if link.URL != url {
				link.URL = url
				link.QR, _ = qrcode.Encode(url, qrcode.Medium, 224)
			}
			f.ShareURL, f.ShareQR = url, append([]byte(nil), link.QR...)
		}
		n.webLinks[f.ID] = link
	}
}

func (link *shareLink) updateContents(n *Node, fileID string, record browserShare, statistics bool) {
	if link.contents != nil && link.version == record.Version &&
		link.statistics == statistics && (!statistics || link.downloads == record.Downloads) {
		return
	}
	entries := n.listShareIndexBounded(fileID, maxSweepIndexedEntries)
	rows := make([]domain.ShareFolderEntry, 0, len(entries))
	for _, entry := range entries {
		row := domain.ShareFolderEntry{
			ID: entry.ID, Parent: entry.Parent, Path: entry.Path, Folder: entry.Folder, Size: entry.Size,
		}
		if statistics && !row.Folder {
			row.Downloads = entry.Downloads
		}
		rows = append(rows, row)
	}
	link.contents = domain.NewShareFolderContents(rows)
	link.version, link.statistics, link.downloads, link.size = record.Version, statistics, record.Downloads, record.TopLevelSize
}

// revokeShareGrants runs inside the same durable mutation as access changes.
func (n *Node) revokeShareGrants(p *persisted, id, reason string) []pending {
	var out []pending
	for i := range p.State.Transfers {
		t := &p.State.Transfers[i]
		if t.FileID != id || !t.FromShare || t.Direction != "send" || terminalTransfer(t.Status) {
			continue
		}
		t.Revoked, t.Status, t.Speed, t.Error = true, "cancelled", 0, reason
		if cancel := n.transfers[t.ID]; cancel != nil {
			cancel()
		}
		p.TransferTombstones[t.PeerID+":"+t.ID] = "cancelled"
		for key, d := range p.Outbox {
			if d.Envelope.Type == "file_offer" && d.Envelope.TransferID == t.ID {
				delete(p.Outbox, key)
			}
		}
		out = append(out, pending{PeerID: t.PeerID, Envelope: envelope{Type: "file_status", TransferID: t.ID, Status: "cancelled"}})
	}
	return out
}

func browserIP(bound *net.TCPAddr, preferred string) net.IP {
	if !bound.IP.IsUnspecified() {
		return bound.IP
	}
	ifaces, _ := net.Interfaces()
	var candidate net.IP
	var routed net.IP
	// A UDP connect selects the OS route and local address without transmitting.
	if route, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 9}); err == nil {
		routed = route.LocalAddr().(*net.UDPAddr).IP
		_ = route.Close()
	}
	var defaultRoute net.IP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			v, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := v.IP.To4()
			if ip == nil || !ip.IsGlobalUnicast() || ip.IsLinkLocalUnicast() {
				continue
			}
			if iface.Name == preferred {
				return ip
			}
			if ip.Equal(routed) {
				defaultRoute = ip
			}
			if candidate == nil || !candidate.IsPrivate() && ip.IsPrivate() {
				candidate = ip
			}
		}
	}
	if defaultRoute != nil {
		return defaultRoute
	}
	if candidate != nil {
		return candidate
	}
	return net.IPv4(127, 0, 0, 1)
}

func (n *Node) startShareServer() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closing {
		return errors.New("应用正在关闭")
	}
	if n.webServer != nil {
		return nil
	}
	bound := n.listener.Addr().(*net.TCPAddr)
	ip := browserIP(bound, n.data.State.Settings.Network)
	port := n.data.BrowserPort
	if port == "" {
		port = "0"
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(ip.String(), port))
	if err != nil && port != "0" {
		listener, err = net.Listen("tcp", net.JoinHostPort(ip.String(), "0"))
	}
	if err != nil {
		return fmt.Errorf("无法启动局域网分享: %w", err)
	}
	n.webAddress = listener.Addr().String()
	_, n.data.BrowserPort, _ = net.SplitHostPort(n.webAddress)
	// A browser left open across restarts must re-read the device catalog.
	n.webCatalogVersion = uint64(time.Now().UnixNano())
	rand.Read(n.webKey[:])
	n.webSlots = make(chan struct{}, 8)
	n.webUploads = make(chan struct{}, 2)
	n.webServer = n.serveShareListener(listener, ip, false)
	return nil
}

// Caller holds n.mu and checks n.closing before starting a listener.
func (n *Node) serveShareListener(listener net.Listener, ip net.IP, membersOnly bool) *http.Server {
	address := listener.Addr().String()
	server := &http.Server{
		Addr:              address,
		Handler:           n.shareHandler(ip, address, membersOnly),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second,
		IdleTimeout: 20 * time.Second, MaxHeaderBytes: 12 << 10,
	}
	n.wg.Add(1)
	go func() { defer n.wg.Done(); _ = server.Serve(listener) }()
	return server
}

func (n *Node) shareHandler(local net.IP, address string, membersOnly bool) http.Handler {
	var networks []*net.IPNet
	if addresses, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addresses {
			if network, ok := a.(*net.IPNet); ok && network.IP.Equal(local) {
				networks = append(networks, network)
			}
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || r.Host != address {
			http.NotFound(w, r)
			return
		}
		ip := net.ParseIP(host)
		allowed := local.IsLoopback() && ip.IsLoopback() || !local.IsLoopback() && ip.IsPrivate()
		for _, subnet := range networks {
			allowed = allowed || subnet.Contains(ip)
		}
		if !allowed {
			http.NotFound(w, r)
			return
		}
		if membersOnly && (!(strings.HasPrefix(r.URL.Path, "/m/") || strings.HasPrefix(r.URL.Path, "/s/") || r.URL.Path == "/u" || strings.HasPrefix(r.URL.Path, "/u/") || r.URL.Path == "/assets/share-live.js" || r.URL.Path == "/assets/share-select.js") || !n.hasMemberOnInterface(local, host)) {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/u" || strings.HasPrefix(r.URL.Path, "/u/") {
			n.handleUpdateMirrorHTTP(w, r)
			return
		}
		n.handleShare(w, r)
	})
}

func (n *Node) lookupShare(token string) (domain.File, browserShare, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.lookupShareLocked(token)
}

func (n *Node) lookupShareLocked(token string) (domain.File, browserShare, bool) {
	for id, record := range n.data.BrowserShares {
		if record.Token != token {
			continue
		}
		s := &n.data.State
		i := fileIndex(s, id)
		if i >= 0 && s.Files[i].Shared && s.Files[i].SenderID == s.Self.ID {
			return s.Files[i], record, true
		}
		break
	}
	return domain.File{}, browserShare{}, false
}

func (n *Node) authDigest(record browserShare, expiry string) string {
	mac := hmac.New(sha256.New, n.webKey[:])
	fmt.Fprintf(mac, "%s:%s:", record.Token, expiry)
	mac.Write(record.Password.Hash)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (n *Node) hasShareSession(r *http.Request, record browserShare) bool {
	c, err := r.Cookie("goim_share")
	if err != nil {
		return false
	}
	expiry, digest, ok := strings.Cut(c.Value, ".")
	ts, err := strconv.ParseInt(expiry, 10, 64)
	return ok && err == nil && time.Now().Unix() < ts &&
		hmac.Equal([]byte(digest), []byte(n.authDigest(record, expiry)))
}

type sharePageData struct {
	Title, Path, ReturnURL, Error, Sender, Date string
	Current, ParentURL, Count, LiveVersion      string
	Folder, Locked, Ready                       bool
	Crumbs                                      []shareCrumb
	Items                                       []sharePageItem
	Home, Device                                string
	Catalog                                     []deviceShareEntry
	OpenUpload, Uploaded                        bool
	UploadError                                 string
	DirectoryID                                 int
}

type shareCrumb struct{ Name, URL string }

type sharePageItem struct {
	Name, Size, Kind, Date, URL, Style string
	SelectID                           string
	Bytes                              int64
	Folder                             bool
}

// FileIcons embeds each type visible on this page once, including in large directories.
func (page sharePageData) FileIcons() map[string]template.URL {
	icons := make(map[string]template.URL)
	add := func(kind string) {
		if _, ok := icons[kind]; ok || kind == "" {
			return
		}
		if raw := fileicon.SVG(kind); len(raw) > 0 {
			icons[kind] = template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(raw))
		}
	}
	for _, item := range page.Items {
		add(item.Style)
	}
	for _, item := range page.Catalog {
		add(item.Style)
	}
	return icons
}

func shareFileSize(size int64) string {
	for _, unit := range []struct {
		bytes int64
		label string
	}{{1 << 30, "GB"}, {1 << 20, "MB"}, {1 << 10, "KB"}} {
		if size >= unit.bytes {
			return fmt.Sprintf("%.1f %s", float64(size)/float64(unit.bytes), unit.label)
		}
	}
	return fmt.Sprintf("%d 字节", size)
}

func renderShare(w http.ResponseWriter, r *http.Request, status int, data sharePageData) {
	if strings.HasPrefix(r.URL.Path, "/s/") && r.Header.Get("Accept") == shareclient.MediaType {
		p := shareclient.Page{Locked: data.Locked}
		if data.Ready {
			p.Title, p.Current, p.ParentURL = data.Title, data.Current, data.ParentURL
			for _, e := range data.Items {
				p.Items = append(p.Items, shareclient.Entry{Name: e.Name, URL: e.URL, Folder: e.Folder, Size: e.Size, Bytes: &e.Bytes})
			}
		}
		w.Header().Set("Content-Type", shareclient.MediaType)
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(p)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = sharePage.Execute(w, data)
}

func (n *Node) handleShare(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'; script-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	// Keep cross-origin requests free of the bearer URL without making a
	// browser's same-origin form POST serialize its Origin as "null".
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch {
	case strings.HasPrefix(r.URL.Path, "/m/"):
		n.openMemberProject(w, r)
		return
	case r.URL.Path == "/assets/share-live.js":
		serveShareScript(w, r, shareLiveScript)
		return
	case r.URL.Path == "/assets/share-select.js":
		serveShareScript(w, r, shareSelectScript)
		return
	case r.URL.Path == "/assets/share-upload.js":
		serveShareScript(w, r, shareUploadScript)
		return
	case strings.HasPrefix(r.URL.Path, "/d/"):
		n.handleDeviceShare(w, r)
		return
	case !strings.HasPrefix(r.URL.Path, "/s/"):
		http.NotFound(w, r)
		return
	}
	token, tail, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/s/"), "/")
	if len(token) == 32 && tail == "archive" {
		n.downloadShareArchive(w, r, token, false)
		return
	}
	if len(token) == 32 && tail == "events" {
		n.watchShare(w, r, token, false)
		return
	}
	if len(token) != 32 || (tail != "" && tail != "download") {
		http.NotFound(w, r)
		return
	}
	f, record, ok := n.lookupShare(token)
	if ok {
		view := checkShareRoot
		if f.ShareFolder && tail == "" && (!record.Password.set() || n.hasShareSession(r, record)) {
			dir, _ := strconv.Atoi(r.URL.Query().Get("dir"))
			if dir >= 0 {
				view = dir
			}
		}
		n.refreshShareSources([]string{f.ID}, view)
		f, record, ok = n.lookupShare(token)
	}
	if ok && record.Unavailable {
		renderShare(w, r, http.StatusGone, sharePageData{Error: "分享不可用"})
		return
	}
	if !ok || !f.ShareFolder && (r.URL.Query().Has("file") || r.URL.Query().Has("dir")) {
		renderShare(w, r, http.StatusNotFound, sharePageData{Error: "此分享已撤回或链接无效。"})
		return
	}
	page := sharePageData{Path: "/s/" + token, Locked: record.Password.set()}
	page.ReturnURL = page.Path
	if tail == "" {
		if id, err := strconv.Atoi(r.URL.Query().Get("dir")); err == nil && id > 0 {
			page.ReturnURL = folderPageURL(page.Path, id)
		}
	}
	if r.Method == http.MethodPost && tail == "" && page.Locked {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			http.Error(w, "来源无效", http.StatusForbidden)
			return
		}
		select {
		case n.webSlots <- struct{}{}:
			defer func() { <-n.webSlots }()
		default:
			http.Error(w, "请稍后重试", http.StatusTooManyRequests)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		if r.ParseForm() != nil || !record.Password.matches(r.PostForm.Get("password")) {
			page.Error = "密码不正确，请重试。"
			renderShare(w, r, http.StatusUnauthorized, page)
			return
		}
		exp := time.Now().Add(30 * time.Minute)
		expiry := strconv.FormatInt(exp.Unix(), 10)
		http.SetCookie(w, &http.Cookie{Name: "goim_share", Value: expiry + "." + n.authDigest(record, expiry),
			Path: page.Path, Expires: exp, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, page.ReturnURL, http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "此操作不可用", http.StatusMethodNotAllowed)
		return
	}
	if page.Locked && !n.hasShareSession(r, record) {
		status := http.StatusOK
		if tail == "download" {
			status = http.StatusUnauthorized
		}
		renderShare(w, r, status, page)
		return
	}
	page.Locked, page.Title, page.Folder = false, f.Name, f.ShareFolder
	page.LiveVersion = projectVersion(f.ID, record)
	if !f.CreatedAt.IsZero() {
		page.Date = f.CreatedAt.Local().Format("2006-01-02")
	}
	if tail == "" {
		page.Home = n.deviceHomePath(r)
		n.mu.Lock()
		page.Sender = n.data.State.Self.Name
		n.mu.Unlock()
		if f.ShareFolder {
			n.renderFolderShare(w, r, f, record, page)
		} else {
			page.Ready, page.Current, page.Count = true, "分享内容", "1 个文件"
			page.Items = []sharePageItem{webFileItem(f.Name, f.MIME, f.Size, f.CreatedAt, page.Path+"/download")}
			renderShare(w, r, http.StatusOK, page)
		}
		return
	}
	if f.ShareFolder {
		n.downloadFolderFile(w, r, f, record, page.Path)
		return
	}
	select {
	case n.webSlots <- struct{}{}:
		defer func() { <-n.webSlots }()
	default:
		http.Error(w, "下载繁忙，请稍后重试", http.StatusTooManyRequests)
		return
	}
	source, err := os.Open(f.SourcePath)
	if err != nil {
		renderShare(w, r, http.StatusGone, sharePageData{Error: "分享的源文件已移走。"})
		return
	}
	defer source.Close()
	stat, err := source.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() != f.Size || !verifyWebFile(r, source, f) {
		renderShare(w, r, http.StatusGone, sharePageData{Error: "源文件已变化，分享者可以在「我的分享」中修改共享源。"})
		return
	}
	activeFile, current, ok := n.lookupShare(token)
	if !ok || activeFile.ID != f.ID || current.Unavailable || current.Password.set() && !n.hasShareSession(r, current) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	w.Header().Set("ETag", `"`+f.Hash+`"`)
	n.serveShareDownload(w, r, f.ID, 0, f.Name, stat.ModTime(), f.Size, source)
}

func webFileItem(name, mediaType string, size int64, date time.Time, url string) sharePageItem {
	kind := strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), "."))
	style := fileicon.Kind(name, mediaType, false)
	if len(kind) == 0 || len(kind) > 6 {
		kind = "文件"
	}
	item := sharePageItem{Name: name, Bytes: size, Size: shareFileSize(size), Kind: kind, URL: url, Style: style}
	if !date.IsZero() {
		item.Date = date.Local().Format("2006-01-02")
	}
	return item
}

func verifyWebFile(r *http.Request, source *os.File, f domain.File) bool {
	hash := sha256.New()
	var buf [64 << 10]byte
	for {
		if r.Context().Err() != nil {
			return false
		}
		count, err := source.Read(buf[:])
		hash.Write(buf[:count])
		if err == io.EOF {
			break
		}
		if err != nil {
			return false
		}
	}
	_, err := source.Seek(0, io.SeekStart)
	return err == nil && hex.EncodeToString(hash.Sum(nil)) == f.Hash
}
