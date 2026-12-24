package core

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"goim/internal/domain"
	"goim/internal/updatemirror"
)

func (n *Node) ensureUpdateMirror() (*updatemirror.Store, error) {
	n.mu.Lock()
	cfg := n.data.State.Settings.UpdateMirror
	n.mu.Unlock()
	return n.ensureUpdateMirrorFor(cfg)
}

func (n *Node) ensureUpdateMirrorFor(cfg domain.UpdateMirrorConfig) (*updatemirror.Store, error) {
	n.mu.Lock()
	key := n.updateMirrorKey
	existing := n.updateMirror
	n.mu.Unlock()

	desiredDir := strings.TrimSpace(cfg.StorageDir)
	if desiredDir == "" {
		def, err := updatemirror.DefaultDir()
		if err != nil {
			return nil, err
		}
		desiredDir = def
	}
	if existing != nil && existing.Dir() == desiredDir {
		existing.SetMaxConcurrent(cfg.EffectiveMaxConcurrent())
		return existing, nil
	}
	store, err := updatemirror.Open(desiredDir, key, cfg.EffectiveMaxConcurrent(), func() {
		n.signal()
	})
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	prev := n.updateMirror
	n.updateMirror = store
	n.mu.Unlock()
	if prev != nil && prev != store {
		prev.CancelPull()
	}
	return store, nil
}

func (n *Node) handleUpdateMirrorHTTP(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	enabled := n.data.State.Settings.UpdateMirror.Enabled
	store := n.updateMirror
	n.mu.Unlock()
	if !enabled || store == nil {
		http.NotFound(w, r)
		return
	}
	store.Handler().ServeHTTP(w, r)
}

func (n *Node) executeUpdateMirror(c domain.Command) error {
	switch c.Kind {
	case domain.SetUpdateSource:
		return n.setUpdateSource(c.UpdateSource)
	case domain.SetUpdateMirrorConfig:
		return n.setUpdateMirrorConfig(c.UpdateMirrorConfig)
	case domain.FetchUpdateMirrorCatalog:
		store, err := n.ensureUpdateMirror()
		if err != nil {
			return err
		}
		n.async(func() {
			_ = store.FetchGitHubCatalog(n.ctx, nil)
		})
		return nil
	case domain.PullUpdateMirrorVersion:
		store, err := n.ensureUpdateMirror()
		if err != nil {
			return err
		}
		req := c.UpdateMirrorPull
		n.async(func() {
			if err := store.PullFromGitHub(n.ctx, nil, req); err != nil {
				n.report(err)
				return
			}
			n.broadcastUpdateMirror()
		})
		return nil
	case domain.CancelUpdateMirrorPull:
		n.mu.Lock()
		store := n.updateMirror
		n.mu.Unlock()
		if store != nil {
			store.CancelPull()
		}
		return nil
	case domain.ImportUpdateMirrorLocal:
		store, err := n.ensureUpdateMirror()
		if err != nil {
			return err
		}
		ver, imported, err := store.ImportLocal(c.Paths)
		if err != nil {
			return err
		}
		n.notice(fmt.Sprintf("已导入 GoIM %s（%d 个安装包通过官方签名与 SHA-256 校验）", ver, len(imported)))
		n.broadcastUpdateMirror()
		return nil
	case domain.SetUpdateMirrorLatest:
		store, err := n.ensureUpdateMirror()
		if err != nil {
			return err
		}
		if err := store.SetLatest(strings.TrimSpace(c.Value)); err != nil {
			return err
		}
		n.broadcastUpdateMirror()
		return nil
	case domain.DeleteUpdateMirrorVersion:
		store, err := n.ensureUpdateMirror()
		if err != nil {
			return err
		}
		if err := store.DeleteVersion(strings.TrimSpace(c.Value)); err != nil {
			return err
		}
		n.broadcastUpdateMirror()
		return nil
	default:
		return nil
	}
}

func (n *Node) setUpdateSource(cfg domain.UpdateSourceConfig) error {
	cfg.PeerID = strings.TrimSpace(cfg.PeerID)
	cfg.PeerName = strings.TrimSpace(cfg.PeerName)
	cfg.ManualURL = strings.TrimSpace(cfg.ManualURL)
	switch cfg.Mode {
	case domain.UpdateSourceGitHub:
		cfg.PeerID, cfg.PeerName, cfg.ManualURL = "", "", ""
	case domain.UpdateSourceLANPeer:
		if cfg.PeerID == "" {
			return errors.New("请选择一个局域网更新源节点")
		}
	case domain.UpdateSourceLANManual:
		normalized, err := normalizeManualUpdateMirrorURL(cfg.ManualURL)
		if err != nil {
			return err
		}
		cfg.ManualURL = normalized
	default:
		return errors.New("不支持的更新源类型")
	}
	return n.change(func(s *domain.State) {
		if cfg.Mode == domain.UpdateSourceLANPeer && cfg.PeerName == "" {
			if p, ok := s.LookupPeer(cfg.PeerID); ok {
				cfg.PeerName = p.DisplayName()
			}
		}
		s.Settings.UpdateSource = cfg
	})
}

func normalizeManualUpdateMirrorURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("请输入内网更新源地址（例如 http://192.168.10.12:54321）")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errors.New("更新源地址格式无效，请输入类似 http://192.168.10.12:54321 的内网地址")
	}
	host := u.Hostname()
	if !updatemirror.IsLANAddress(host) {
		return "", errors.New("手动更新源仅允许填写局域网私网或本机地址")
	}
	u.Path, u.RawQuery, u.Fragment = "", "", ""
	return strings.TrimRight(u.String(), "/"), nil
}

func (n *Node) setUpdateMirrorConfig(cfg domain.UpdateMirrorConfig) error {
	cfg.StorageDir = strings.TrimSpace(cfg.StorageDir)
	if cfg.Port < 0 || cfg.Port > 65535 {
		return errors.New("更新源端口须在 1 到 65535 之间（留空或填 0 表示自动端口）")
	}
	if cfg.MaxConcurrent < 0 || cfg.MaxConcurrent > domain.MaxUpdateMirrorMaxConcurrent {
		cfg.MaxConcurrent = cfg.EffectiveMaxConcurrent()
	}
	if cfg.Enabled {
		if _, err := n.ensureUpdateMirrorFor(cfg); err != nil {
			return err
		}
		if err := n.ensureUpdateMirrorServer(cfg); err != nil {
			return err
		}
	} else {
		n.stopUpdateMirrorServer()
	}
	if err := n.change(func(s *domain.State) {
		s.Settings.UpdateMirror = cfg
	}); err != nil {
		return err
	}
	n.broadcastUpdateMirror()
	n.signal()
	return nil
}

func (n *Node) ensureUpdateMirrorServer(cfg domain.UpdateMirrorConfig) error {
	if !cfg.Enabled {
		n.stopUpdateMirrorServer()
		return nil
	}
	if cfg.Port == 0 {
		n.stopUpdateMirrorServer()
		return n.startShareServer()
	}
	n.mu.Lock()
	if n.closing {
		n.mu.Unlock()
		return errors.New("应用正在关闭")
	}
	bound := n.listener.Addr().(*net.TCPAddr)
	ip := browserIP(bound, n.data.State.Settings.Network)
	desiredAddr := net.JoinHostPort(ip.String(), strconv.Itoa(cfg.Port))
	if n.updateMirrorServer != nil && n.updateMirrorAddr == desiredAddr && int(n.updateMirrorPort) == cfg.Port {
		n.mu.Unlock()
		return nil
	}
	prevServer := n.updateMirrorServer
	n.mu.Unlock()

	listener, err := net.Listen("tcp", desiredAddr)
	if err != nil {
		return fmt.Errorf("无法绑定更新源固定端口 %d（可能已被其他程序占用）: %w", cfg.Port, err)
	}
	actualAddr := listener.Addr().String()
	server := &http.Server{
		Addr:              actualAddr,
		Handler:           n.dedicatedUpdateMirrorHandler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    12 << 10,
	}
	n.mu.Lock()
	if n.closing {
		n.mu.Unlock()
		_ = listener.Close()
		return errors.New("应用正在关闭")
	}
	prevServer = n.updateMirrorServer
	n.updateMirrorServer = server
	n.updateMirrorAddr = actualAddr
	n.updateMirrorPort = uint16(cfg.Port)
	n.wg.Add(1)
	go func() {
		defer n.wg.Done()
		_ = server.Serve(listener)
	}()
	n.mu.Unlock()
	if prevServer != nil {
		_ = prevServer.Close()
	}
	return nil
}

func (n *Node) stopUpdateMirrorServer() {
	n.mu.Lock()
	server := n.updateMirrorServer
	n.updateMirrorServer = nil
	n.updateMirrorAddr = ""
	n.updateMirrorPort = 0
	n.mu.Unlock()
	if server != nil {
		_ = server.Close()
	}
}

func (n *Node) dedicatedUpdateMirrorHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || !updatemirror.IsLANAddress(host) {
			http.NotFound(w, r)
			return
		}
		n.mu.Lock()
		boundAddr := n.updateMirrorAddr
		boundPort := n.updateMirrorPort
		n.mu.Unlock()
		reqHost, reqPort, splitErr := net.SplitHostPort(r.Host)
		if splitErr != nil || reqPort != strconv.Itoa(int(boundPort)) || (r.Host != boundAddr && !updatemirror.IsLANAddress(reqHost)) {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/u/", http.StatusFound)
			return
		}
		if r.URL.Path != "/u" && !strings.HasPrefix(r.URL.Path, "/u/") {
			http.NotFound(w, r)
			return
		}
		n.handleUpdateMirrorHTTP(w, r)
	})
}

func (n *Node) sendUpdateMirror(peerID string) {
	n.mu.Lock()
	enabled := n.data.State.Settings.UpdateMirror.Enabled
	store := n.updateMirror
	pc := n.connections[peerID]
	var port uint16
	if enabled && store != nil && pc != nil {
		if n.updateMirrorServer != nil && n.updateMirrorPort > 0 {
			port = n.updateMirrorPort
		} else if n.webAddress != "" {
			if local, ok := pc.conn.LocalAddr().(*net.TCPAddr); ok {
				port = n.memberSharePort(local)
			}
		}
	}
	n.mu.Unlock()
	if pc == nil || !pc.peer.UpdateMirrorSupported {
		return
	}
	var ann *domain.PeerUpdateMirror
	if enabled && store != nil && port > 0 {
		ann = store.Announcement(true, port)
	} else {
		ann = &domain.PeerUpdateMirror{Enabled: false}
	}
	_ = n.send(peerID, envelope{Type: "update_mirror", UpdateMirror: ann})
}

func (n *Node) broadcastUpdateMirror() {
	n.mu.Lock()
	ids := make([]string, 0, len(n.connections))
	for id := range n.connections {
		ids = append(ids, id)
	}
	n.mu.Unlock()
	for _, id := range ids {
		n.sendUpdateMirror(id)
	}
}

func (n *Node) receiveUpdateMirror(peerID string, incoming *domain.PeerUpdateMirror) {
	if peerID == "" {
		return
	}
	n.mu.Lock()
	if n.peerUpdateMirrors == nil {
		n.peerUpdateMirrors = make(map[string]domain.PeerUpdateMirror)
	}
	if incoming == nil || !incoming.Enabled || incoming.Port == 0 {
		delete(n.peerUpdateMirrors, peerID)
		n.mu.Unlock()
		n.signal()
		return
	}
	clean := domain.PeerUpdateMirror{
		Enabled:   true,
		Port:      incoming.Port,
		UpdatedAt: incoming.UpdatedAt,
	}
	if ver, ok := updatemirror.StableVersion(incoming.LatestVersion); ok {
		clean.LatestVersion = ver
	}
	for _, name := range incoming.Assets {
		name = strings.TrimSpace(name)
		if name != "" && !strings.ContainsAny(name, `/\`) && len(clean.Assets) < 32 {
			clean.Assets = append(clean.Assets, name)
		}
	}
	n.peerUpdateMirrors[peerID] = clean
	n.mu.Unlock()
	n.signal()
}

// Caller holds n.mu.
func (n *Node) attachUpdateMirrors(s *domain.State) {
	enabled := n.data.State.Settings.UpdateMirror.Enabled
	endpoint := ""
	if enabled {
		if n.updateMirrorServer != nil && n.updateMirrorAddr != "" {
			endpoint = "http://" + n.updateMirrorAddr
		} else if n.webAddress != "" {
			endpoint = "http://" + n.webAddress
		}
	}
	if n.updateMirror != nil {
		s.UpdateMirror = n.updateMirror.Snapshot(enabled && endpoint != "", endpoint)
	} else {
		s.UpdateMirror = domain.UpdateMirrorState{
			Running:       false,
			Endpoint:      endpoint,
			StorageDir:    n.data.State.Settings.UpdateMirror.StorageDir,
			MaxConcurrent: n.data.State.Settings.UpdateMirror.EffectiveMaxConcurrent(),
		}
	}

	for i := range s.Peers {
		p := &s.Peers[i]
		ann, ok := n.peerUpdateMirrors[p.ID]
		if !ok || !ann.Enabled {
			continue
		}
		copyAnn := ann
		copyAnn.Assets = append([]string(nil), ann.Assets...)
		if pc := n.connections[p.ID]; pc != nil && p.Online {
			if host, _, err := net.SplitHostPort(pc.peer.Address); err == nil && updatemirror.IsLANAddress(host) {
				copyAnn.Endpoint = (&url.URL{
					Scheme: "http",
					Host:   net.JoinHostPort(host, strconv.Itoa(int(ann.Port))),
				}).String()
			}
		}
		p.UpdateMirror = &copyAnn
	}
}
