package neiwangtong

import (
	"context"
	"crypto/md5" // native avatar version tag, not an authentication check
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"goim/internal/netdiag"
)

type Peer struct {
	ID, Name, Group, Sign, Address, Version           string
	Gender, Company, Department, Phone, Mobile, Email string
	Status                                            uint32
	Online, GoIM, NudgeSupported                      bool
	DirectReceive                                     bool
}

type Callbacks struct {
	Peer func(Peer)
	Text func(peerID string, packetID uint64, text string)
	// Message commits received chat content before the application receipt.
	Message          func(peerID string, message DirectMessage) error
	MessageReceipt   func(peerID string, packetID uint64)
	FlashScreen      func(peerID string, flashType uint32)
	GroupInvite      func(peerID string, info GroupInviteInfo)
	GroupInviteReply func(peerID string, reply GroupInviteReply)
	GroupQuery       func(peerID string, kind uint32, groupID string)
	GroupQueryReply  func(peerID string, reply GroupQueryReply)
	GroupRoster      func(peerID string, roster GroupRoster)
	GroupInfo        func(peerID string, info GroupInviteInfo)
	GroupPhoto       func(peerID, groupID, photoMD5 string, version uint64)
	// GroupAvatar returns the current PNG only for a member of a group that
	// the local owner is announcing with this exact digest.
	GroupAvatar    func(peerID, photoMD5 string) []byte
	GroupDeparture func(peerID, groupID string, kind uint32)
	GroupText      func(peerID string, message GroupMessage) error
	// TextAcknowledged reports the application's receipt from an established peer.
	// An ENet acknowledgement alone only confirms transport delivery.
	TextAcknowledged func(peerID string, packetID uint64)
	Files            func(peerID string, offer XMLSendFile)
	FileCancelled    func(peerID string, taskID uint64) // the sender withdrew an incoming offer
	FileDirect       func(peerID string, taskID uint64) // the sender asked to save a pending offer automatically
	FileProgress     func(peerID string, taskID uint64, done, total int64, complete bool, err error)
	Folders          func(peerID string, offer FolderOffer)
	FolderCancelled  func(peerID, taskID string)
	FolderProgress   func(peerID, taskID string, done, total int64, complete bool, err error)
	AvatarUpdated    func(peerID string, revision uint64, png []byte)
}

type receiptKey struct {
	peer   string
	packet uint64
}

type Config struct {
	Diagnostics       *netdiag.Recorder
	ID                [16]byte
	Name              string
	Group             string
	Sign              string
	Profile           Peer
	GoIM              bool
	DiscoveryPort     int
	ControlPort       int
	RemoteControlPort int
	TransferPort      int
	EnableFolders     bool
	BindIP            netip.Addr
	AvatarPNG         []byte
	DisableBroadcast  bool
	AllowRemote       func(netip.AddrPort) bool
	CanServeGroupFile func(peerID, groupID string) bool
	Interface         func() string
	Trace             func(string) // optional developer diagnostics, no message bodies
	TraceEvent        func(kind uint32, payload []byte)
	Callbacks         Callbacks
}

type nativePeer struct {
	peer           Peer
	control        netip.AddrPort
	discovery      netip.AddrPort
	tcp            netip.AddrPort
	reverseTCP     netip.AddrPort
	folderTCP      netip.AddrPort
	reverse        map[uint64]*reverseChannel
	ready          chan struct{}
	avatar         wireAvatar
	avatarRevision uint64
	avatarCached   uint64
	avatarFetching bool
	lastDiscovery  time.Time
	instanceTag    [16]byte
	// enetSource is the ENet source port the stock client advertises in the
	// discovery trailer. It opens its own outbound session from that port.
	enetSource netip.AddrPort
}

type Service struct {
	broadcastMu        sync.Mutex
	broadcasts         broadcastCache
	receipts           map[receiptKey]chan struct{} // protected by mu
	groupFiles         map[groupFileKey]groupFileOffer
	groupFileReplies   map[receiptKey]chan groupFileResponse
	groupFolderReplies map[receiptKey]chan groupFolderResponse
	groupFolders       map[groupFileKey]groupFolderOffer
	groupFileWorkers   chan struct{}
	handshakeSem       chan struct{}
	avatarSem          chan struct{}
	cfg                Config
	ctx                context.Context
	cancel             context.CancelFunc
	enet               *ENetTransport
	transfer           *TransferServer
	directories        *directoryTransport
	selfID             string
	messageSeq         atomic.Uint32

	discMu            sync.Mutex
	discConn          *net.UDPConn
	discProbes        map[netip.AddrPort][]chan Discovery
	closeOnce         sync.Once
	reverseMediaMu    sync.Mutex
	reverseMediaLocks map[netip.Addr]*sync.Mutex

	mu           sync.Mutex
	broadcast    bool
	local        wireProfile
	selfDisc     Discovery
	peers        map[string]*nativePeer
	byControl    map[netip.AddrPort]string
	verified     map[netip.AddrPort]string
	handshakes   map[netip.AddrPort]bool
	heartbeating map[netip.AddrPort]bool
	profileSent  map[netip.AddrPort]*enetSession
	sessionTags  map[*enetSession][16]byte
	// cardSources maps a non-control ENet session to the identity named by
	// the type-4 card it carried.
	cardSources    map[netip.AddrPort]string
	reverseProbeAt map[netip.Addr]time.Time
	files          map[uint64]fileOffer
}

type reverseChannel struct{ cancel context.CancelFunc }

type fileOffer struct {
	peerID   string
	fileID   uint64
	size     int64
	accepted bool
}

func Start(cfg Config) (*Service, error) {
	if cfg.DiscoveryPort == 0 {
		cfg.DiscoveryPort = int(DiscoveryPort)
	}
	if cfg.ControlPort == 0 {
		cfg.ControlPort = int(ControlPort)
	}
	if cfg.RemoteControlPort == 0 {
		cfg.RemoteControlPort = cfg.ControlPort
	}
	if cfg.TransferPort == 0 {
		cfg.TransferPort = int(AvatarPort)
	}
	for _, port := range []int{cfg.DiscoveryPort, cfg.ControlPort, cfg.RemoteControlPort, cfg.TransferPort} {
		if port < 1 || port > 65535 {
			return nil, errors.New("invalid native service port")
		}
	}
	if cfg.BindIP.IsValid() && !cfg.BindIP.Is4() {
		return nil, errors.New("native service requires IPv4")
	}
	if cfg.ID == [16]byte{} {
		_, _ = rand.Read(cfg.ID[:])
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{cfg: cfg, ctx: ctx, cancel: cancel, selfID: keyForDiscovery(cfg.ID),
		peers: make(map[string]*nativePeer), byControl: make(map[netip.AddrPort]string),
		verified:     make(map[netip.AddrPort]string),
		handshakes:   make(map[netip.AddrPort]bool),
		heartbeating: make(map[netip.AddrPort]bool),
		profileSent:  make(map[netip.AddrPort]*enetSession),
		sessionTags:  make(map[*enetSession][16]byte), cardSources: make(map[netip.AddrPort]string),
		reverseProbeAt: make(map[netip.Addr]time.Time),
		files:          make(map[uint64]fileOffer),
		groupFiles:     make(map[groupFileKey]groupFileOffer), groupFileReplies: make(map[receiptKey]chan groupFileResponse),
		groupFolderReplies: make(map[receiptKey]chan groupFolderResponse),
		groupFolders:       make(map[groupFileKey]groupFolderOffer),
		groupFileWorkers:   make(chan struct{}, 16),
		handshakeSem:       make(chan struct{}, 32),
		avatarSem:          make(chan struct{}, 8),
		discProbes:         make(map[netip.AddrPort][]chan Discovery),
		reverseMediaLocks:  make(map[netip.Addr]*sync.Mutex),
		broadcast:          !cfg.DisableBroadcast}
	s.selfDisc = Discovery{Kind: Announce, ID: cfg.ID, Broadcast: netip.AddrFrom4([4]byte{255, 255, 255, 255}), Trailer: uint16(cfg.ControlPort)}
	if targets := s.broadcastRoutes().targets; len(targets) > 0 {
		s.selfDisc.Broadcast = targets[0]
	}
	_, _ = rand.Read(s.selfDisc.ProfileTag[:])
	profile := cfg.Profile
	if profile.Name == "" {
		profile.Name, profile.Group, profile.Sign = cfg.Name, cfg.Group, cfg.Sign
	}
	s.local = localWireProfile(profile, cfg.AvatarPNG)
	var err error
	s.transfer, err = startTransferServer(cfg.BindIP, cfg.TransferPort, s.onFileStream, s.avatarAllowed, s.groupAvatarForPeer)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("内网通 TCP 文件端口: %w", err)
	}
	s.transfer.SetAvatar(cfg.AvatarPNG)
	if cfg.EnableFolders {
		s.directories, err = startDirectories(cfg.BindIP)
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("内网通 TCP 文件夹端口: %w", err)
		}
	}
	s.enet, err = newENetTransport(cfg.BindIP, cfg.ControlPort, s.onENetCommand, s.onLost)
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("内网通 UDP 控制端口: %w", err)
	}
	s.enet.diag = cfg.Diagnostics
	s.enet.allow = s.allows
	s.enet.onConnected = s.onENetConnected
	s.enet.trace = cfg.Trace
	// Advertise the fixed discovery/control ports rather than an ephemeral UDP
	// port so strict local-port firewall whitelists (9011/9012/9013) allow
	// discovery and direct control handshakes without extra random ports.
	s.selfDisc.DiscoveryPort = uint16(cfg.DiscoveryPort)
	s.selfDisc.ControlPort = uint16(s.enet.localAddr.Port)
	s.selfDisc.Trailer = uint16(s.enet.localAddr.Port)
	s.discConn, err = s.PrepareDiscovery(cfg.DiscoveryPort)
	if err != nil {
		s.Close()
		return nil, err
	}
	go s.enet.readLoop()
	go s.readDiscovery(s.discConn)
	go s.maintain()
	return s, nil
}

func keyForDiscovery(id [16]byte) string { return hex.EncodeToString(id[:]) }

func (s *Service) Close() error {
	s.closeOnce.Do(func() {
		s.cancel()
		s.discMu.Lock()
		if s.discConn != nil {
			_ = s.discConn.Close()
			s.discConn = nil
		}
		s.discMu.Unlock()
		if s.enet != nil {
			_ = s.enet.Close()
		}
		if s.transfer != nil {
			_ = s.transfer.Close()
		}
		if s.directories != nil {
			_ = s.directories.listener.Close()
		}
	})
	return nil
}

// PrepareDiscovery/AdoptDiscovery let the owner save the new port before it
// swaps discovery sockets. Existing ENet sessions and TCP transfers stay live.
func (s *Service) PrepareDiscovery(port int) (*net.UDPConn, error) {
	if port < 1 || port > 65535 {
		return nil, errors.New("invalid native discovery port")
	}
	bind := s.cfg.BindIP
	if !bind.IsValid() {
		bind = netip.IPv4Unspecified()
	}
	conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(bind, uint16(port))))
	if err != nil {
		return nil, fmt.Errorf("内网通 UDP 发现端口 %d: %w", port, err)
	}
	_ = conn.SetReadBuffer(2 << 20)
	return conn, nil
}

func (s *Service) AdoptDiscovery(conn *net.UDPConn) {
	s.discMu.Lock()
	old := s.discConn
	if s.ctx.Err() != nil {
		s.discMu.Unlock()
		_ = conn.Close()
		return
	}
	s.discConn = conn
	s.discMu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	go s.readDiscovery(conn)
	go s.broadcastAnnounce()
}

func (s *Service) SetBroadcastEnabled(enabled bool) {
	s.mu.Lock()
	was := s.broadcast
	s.broadcast = enabled
	s.mu.Unlock()
	if enabled && !was {
		s.broadcastAnnounce()
	}
}

func (s *Service) allows(remote netip.AddrPort) bool {
	return validUnicast(remote) && (s.cfg.AllowRemote == nil || s.cfg.AllowRemote(remote))
}

func (s *Service) readDiscovery(conn *net.UDPConn) {
	var buf [discoverySize + 1]byte
	for {
		n, remote, err := conn.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			return
		}
		if !s.allows(remote) {
			continue
		}
		s.cfg.Diagnostics.Count(netdiag.Discovery)
		d, err := ParseDiscovery(buf[:n])
		if err != nil || d.ID == s.cfg.ID || d.Kind == ControlProfile {
			continue
		}
		s.mu.Lock()
		hidden := s.local.Status == StatusInvisible
		announce := s.selfDisc
		s.mu.Unlock()
		if hidden {
			continue
		}
		if d.Kind == Announce {
			announce.Kind = Reply
			announce.Broadcast = s.broadcastFor(remote.Addr())
			// The record carries the sender's own interface broadcast address.
			// Native 3.4 does not echo the requester's address.
			if packet, err := announce.MarshalBinary(); err == nil {
				_, _ = conn.WriteToUDPAddrPort(packet, remote)
			}
		} else if d.Kind == Reply {
			s.notifyDiscoveryProbes(remote, d)
		}
		if s.cfg.Trace != nil {
			s.cfg.Trace(fmt.Sprintf("discovery rx %s kind=%d ports=%d/%d trailer=%d",
				remote, d.Kind, d.DiscoveryPort, d.ControlPort, d.Trailer))
		}
		target := netip.AddrPortFrom(remote.Addr(), s.resolveControlPort(d))
		id, ok := s.recordDiscovery(d, remote, target, AvatarPort)
		if ok {
			s.kickHandshake(id, target)
		}
	}
}

func (s *Service) resolveControlPort(d Discovery) uint16 {
	if s.cfg.RemoteControlPort != int(ControlPort) {
		return uint16(s.cfg.RemoteControlPort)
	}
	if d.ControlPort >= 1024 {
		return d.ControlPort
	}
	return uint16(s.cfg.RemoteControlPort)
}

func (s *Service) recordDiscovery(d Discovery, discovery, control netip.AddrPort, tcpPort uint16) (string, bool) {
	id := keyForDiscovery(d.ID)
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.peers[id]
	if p == nil {
		if len(s.peers) >= maxSessions && !s.evictOfflinePeerLocked() {
			if s.cfg.Trace != nil {
				s.cfg.Trace(fmt.Sprintf("discovery peer table full (%d/%d): dropped %s (%s)", len(s.peers), maxSessions, id, control))
			}
			return "", false
		}
		p = &nativePeer{peer: Peer{ID: id}, ready: make(chan struct{})}
		s.peers[id] = p
	}
	if p.peer.Online && p.control.Addr() != control.Addr() {
		if s.cfg.Trace != nil {
			s.cfg.Trace(fmt.Sprintf("discovery rejected address conflict for %s: online=%s got=%s", id, p.control, control))
		}
		return "", false
	}
	if other := s.byControl[control]; other != "" && other != id {
		if prior := s.peers[other]; prior != nil && prior.peer.Online {
			if s.cfg.Trace != nil {
				s.cfg.Trace(fmt.Sprintf("discovery rejected control conflict for %s: %s belongs to online %s", id, control, other))
			}
			return "", false
		}
	}
	s.byControl[control] = id
	p.lastDiscovery = time.Now()
	if discovery.IsValid() {
		p.discovery = discovery
		if d.Trailer >= 1024 && d.Trailer != control.Port() {
			p.enetSource = netip.AddrPortFrom(discovery.Addr(), d.Trailer)
		}
	}
	if !p.peer.Online {
		p.control = control
		p.tcp = netip.AddrPortFrom(control.Addr(), tcpPort)
	}
	return id, true
}

func (s *Service) evictOfflinePeerLocked() bool {
	var victimID string
	var victim *nativePeer
	for id, candidate := range s.peers {
		if candidate == nil || candidate.peer.Online || s.verified[candidate.control] == id || s.handshakes[candidate.control] {
			continue
		}
		if s.enet != nil && s.enet.connected(candidate.control) {
			continue
		}
		if victim == nil || candidate.lastDiscovery.Before(victim.lastDiscovery) {
			victimID, victim = id, candidate
		}
	}
	if victim == nil {
		return false
	}
	for addr, owner := range s.byControl {
		if owner == victimID {
			delete(s.byControl, addr)
		}
	}
	if s.verified[victim.control] == victimID {
		delete(s.verified, victim.control)
	}
	delete(s.profileSent, victim.control)
	delete(s.peers, victimID)
	if s.cfg.Trace != nil {
		s.cfg.Trace(fmt.Sprintf("evicted offline peer %s (%s) to free discovery slot", victimID, victim.control))
	}
	return true
}

func (s *Service) broadcastAnnounce() {
	s.mu.Lock()
	if !s.broadcast || s.local.Status == StatusInvisible {
		s.mu.Unlock()
		return
	}
	announce := s.selfDisc
	s.mu.Unlock()
	s.discMu.Lock()
	conn := s.discConn
	s.discMu.Unlock()
	if conn == nil {
		return
	}
	port := uint16(conn.LocalAddr().(*net.UDPAddr).Port)
	for _, addr := range s.broadcastRoutes().targets {
		announce.Broadcast = addr
		if packet, err := announce.MarshalBinary(); err == nil {
			_, _ = conn.WriteToUDPAddrPort(packet, netip.AddrPortFrom(addr, port))
		}
	}
}

func (s *Service) interfaceName() string {
	if s.cfg.Interface == nil {
		return ""
	}
	return s.cfg.Interface()
}

type broadcastRoute struct {
	subnet netip.Prefix
	addr   netip.Addr
}
type broadcastCache struct {
	name    string
	until   time.Time
	routes  []broadcastRoute
	targets []netip.Addr
}

// InvalidateBroadcastRoutes forces a refresh after a system network change.
func (s *Service) InvalidateBroadcastRoutes() {
	s.broadcastMu.Lock()
	s.broadcasts = broadcastCache{}
	s.broadcastMu.Unlock()
}

// Immutable slices are safe to share with concurrent probes and handshakes.
func (s *Service) broadcastRoutes() broadcastCache {
	name, bind := s.interfaceName(), s.cfg.BindIP
	s.broadcastMu.Lock()
	defer s.broadcastMu.Unlock()
	now := time.Now()
	if name == s.broadcasts.name && now.Before(s.broadcasts.until) {
		return s.broadcasts
	}
	next := broadcastCache{name: name, until: now.Add(10 * time.Second)}
	var targets []netip.Addr
	interfaces, _ := net.Interfaces()
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 ||
			iface.Flags&net.FlagBroadcast == 0 || name != "" && iface.Name != name {
			continue
		}
		addresses, _ := iface.Addrs()
		for _, raw := range addresses {
			prefix, err := netip.ParsePrefix(raw.String())
			if err != nil || !prefix.Addr().Is4() || prefix.Bits() >= 31 ||
				bind.IsValid() && bind != prefix.Addr() {
				continue
			}
			bytes := prefix.Addr().As4()
			for i := prefix.Bits(); i < 32; i++ {
				bytes[i/8] |= 1 << uint(7-i%8)
			}
			addr := netip.AddrFrom4(bytes)
			next.routes = append(next.routes, broadcastRoute{prefix, addr})
			if !slices.Contains(targets, addr) {
				targets = append(targets, addr)
			}
		}
	}
	if len(targets) == 0 && name == "" && !bind.IsValid() {
		targets = append(targets, netip.AddrFrom4([4]byte{255, 255, 255, 255}))
	}
	next.targets = targets
	if !s.broadcasts.until.IsZero() && (name != s.broadcasts.name || !slices.Equal(next.routes, s.broadcasts.routes)) {
		s.cfg.Diagnostics.Count(netdiag.AdapterChanged)
	}
	s.cfg.Diagnostics.Peak(netdiag.AdapterMS, time.Since(now).Milliseconds())
	s.broadcasts = next
	return next
}

func (s *Service) broadcastFor(peer netip.Addr) netip.Addr {
	if peer.Is4() {
		for _, route := range s.broadcastRoutes().routes {
			if route.subnet.Contains(peer) {
				return route.addr
			}
		}
	}
	s.mu.Lock()
	fallback := s.selfDisc.Broadcast
	s.mu.Unlock()
	if fallback.Is4() {
		return fallback
	}
	return netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

const (
	heartbeatInterval    = 12 * time.Second
	heartbeatActiveSkip  = 10 * time.Second
	heartbeatBatchSize   = 16
	heartbeatBatchPause  = 40 * time.Millisecond
	broadcastInterval    = 45 * time.Second
	coldBroadcastBackoff = 5 * time.Second
)

func (s *Service) maintain() {
	heartbeatTick := time.NewTicker(heartbeatInterval)
	defer heartbeatTick.Stop()
	s.broadcastAnnounce()
	coldRetries := 2
	nextBroadcast := time.Now().Add(coldBroadcastBackoff)
	for {
		select {
		case <-s.ctx.Done():
			return
		case now := <-heartbeatTick.C:
			s.enet.expire(now)
			s.mu.Lock()
			onlineCount := 0
			var targets []netip.AddrPort
			for _, p := range s.peers {
				if !p.peer.Online {
					continue
				}
				onlineCount++
				if lastSeen, ok := s.enet.sessionLastSeen(p.control); ok && now.Sub(lastSeen) < heartbeatActiveSkip {
					continue
				}
				targets = append(targets, p.control)
			}
			s.mu.Unlock()
			if !now.Before(nextBroadcast) {
				s.broadcastAnnounce()
				if coldRetries > 0 && onlineCount == 0 {
					coldRetries--
					nextBroadcast = now.Add(coldBroadcastBackoff)
				} else {
					coldRetries = 0
					nextBroadcast = now.Add(broadcastInterval)
				}
			}
			if len(targets) > 0 {
				go s.runHeartbeatSweep(targets)
			}
		}
	}
}

// runHeartbeatSweep paces outbound heartbeat launches without waiting on each
// peer's ACK timeout so stalled or offline peers never starve healthy peers
// later in the list.
func (s *Service) runHeartbeatSweep(targets []netip.AddrPort) {
	started := time.Now()
	// Smooth large sweeps without occupying slots waiting for ACKs. Even a
	// full 2048-session sweep fits inside the existing twelve-second tick.
	batch := heartbeatBatchSize
	if len(targets) >= 256 {
		batch /= 2
	}
	launched := 0
	for _, target := range targets {
		if s.ctx.Err() != nil {
			return
		}
		// Incoming activity during pacing already proves liveness.
		if last, ok := s.enet.sessionLastSeen(target); !ok || last.After(started) {
			continue
		}
		s.mu.Lock()
		if s.heartbeating == nil {
			s.heartbeating = make(map[netip.AddrPort]bool)
		}
		if s.heartbeating[target] {
			s.mu.Unlock()
			continue
		}
		s.heartbeating[target] = true
		s.mu.Unlock()

		go func(dst netip.AddrPort) {
			defer func() {
				s.mu.Lock()
				delete(s.heartbeating, dst)
				s.mu.Unlock()
			}()
			s.cfg.Diagnostics.Count(netdiag.Heartbeat)
			_ = s.enet.SendHeartbeat(dst, []byte(`<X_HEARTBEAT docver="1" />`))
		}(target)

		launched++
		if launched%batch == 0 {
			timer := time.NewTimer(heartbeatBatchPause)
			select {
			case <-s.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

func (s *Service) onENetConnected(remote netip.AddrPort, _ *enetSession) {
	if s.ctx.Err() != nil || !s.allows(remote) {
		return
	}
	if err := s.sendInitialProfile(remote, true); err != nil && s.cfg.Trace != nil {
		s.cfg.Trace(fmt.Sprintf("initial profile push %s: %v", remote, err))
	}
	s.probeUnknownRemote(remote)
}

func (s *Service) kickHandshake(id string, target netip.AddrPort) {
	s.mu.Lock()
	p := s.peers[id]
	// Once the main control session is online, another discovery reply must not
	// initiate another connection or replay the initial handshake.
	if s.ctx.Err() != nil || s.local.Status == StatusInvisible || s.handshakes[target] ||
		p == nil || p.peer.Online {
		s.mu.Unlock()
		return
	}
	s.handshakes[target] = true
	s.cfg.Diagnostics.Count(netdiag.Handshake)
	temporary := target != p.control && target.Port() != uint16(s.cfg.RemoteControlPort)
	s.mu.Unlock()
	go func() {
		defer func() {
			if temporary {
				s.enet.dropTarget(target)
				if s.cfg.Trace != nil {
					s.cfg.Trace(fmt.Sprintf("profile bootstrap released temporary session %s", target))
				}
			}
			s.mu.Lock()
			delete(s.handshakes, target)
			s.mu.Unlock()
		}()
		select {
		case s.handshakeSem <- struct{}{}:
			defer func() { <-s.handshakeSem }()
		case <-s.ctx.Done():
			return
		}
		ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
		defer cancel()
		if err := s.enet.Connect(ctx, target); err != nil {
			if s.cfg.Trace != nil {
				s.cfg.Trace(fmt.Sprintf("control handshake connect %s: %v", target, err))
			}
			return
		}
		if temporary {
			packet, err := s.profileControlPacket(s.broadcastFor(target.Addr()))
			if err == nil {
				err = s.enet.SendAppCommand(target, uint32(ControlProfile), packet)
			}
			if s.cfg.Trace != nil && err != nil {
				s.cfg.Trace(fmt.Sprintf("profile bootstrap response %s: %v", target, err))
			}
			return
		}
		if err := s.sendInitialProfile(target, true); err != nil && s.cfg.Trace != nil {
			s.cfg.Trace(fmt.Sprintf("control handshake profile %s: %v", target, err))
		}
	}()
}

func (s *Service) profileControlPacket(broadcast netip.Addr) ([]byte, error) {
	s.mu.Lock()
	record, profile := s.selfDisc, s.local
	s.mu.Unlock()
	if profile.Status == StatusInvisible {
		return nil, ErrNotConnected
	}
	record.Kind = ControlProfile
	if broadcast.Is4() {
		record.Broadcast = broadcast
	}
	return record.MarshalBinary()
}

func (s *Service) sendInitialProfile(target netip.AddrPort, includeDiscovery bool) error {
	session := s.enet.activeSession(target)
	if session == nil {
		return ErrNotConnected
	}
	s.mu.Lock()
	profile := s.local
	if profile.Status == StatusInvisible {
		s.mu.Unlock()
		return ErrNotConnected
	}
	if s.profileSent[target] == session {
		s.mu.Unlock()
		return nil
	}
	// Both the main and temporary ports can see discovery retries for the
	// same contact. Replaying the full handshake on an established main
	// connection causes the original client to disconnect it.
	s.profileSent[target] = session
	s.mu.Unlock()
	if includeDiscovery {
		packet, err := s.profileControlPacket(s.broadcastFor(target.Addr()))
		if err != nil {
			return err
		}
		if err := s.enet.SendAppCommand(target, uint32(ControlProfile), packet); err != nil {
			return err
		}
	}
	var folderPort uint16
	if s.directories != nil {
		folderPort = s.directories.port()
	}
	payload := formatProfileWithFolder(profile, uint16(s.transfer.Port()), uint16(s.transfer.ReversePort()), 0, folderPort, s.cfg.GoIM)
	if err := s.enet.SendAppCommand(target, CmdHandshark, payload); err != nil {
		return err
	}
	return s.enet.SendAppCommand(target, CmdReady, formatReady(s.selfID))
}

func (s *Service) onENetCommand(remote netip.AddrPort, kind uint32, plain []byte) {
	if !s.allows(remote) {
		return
	}
	if s.cfg.TraceEvent != nil {
		s.cfg.TraceEvent(kind, append([]byte(nil), plain...))
	}
	if s.cfg.Trace != nil {
		s.cfg.Trace(fmt.Sprintf("received native event %d (%d bytes)", kind, len(plain)))
	}
	if kind == uint32(ControlProfile) {
		d, err := ParseDiscovery(plain)
		if err != nil || d.ID == s.cfg.ID {
			return
		}
		control := remote
		if remote.Port() != uint16(s.cfg.RemoteControlPort) {
			// The card names the identity of the session it arrived on. Stock
			// 3.4.3055 may send its profile on this session before its 9011
			// discovery reaches us.
			s.mu.Lock()
			s.cardSources[remote] = keyForDiscovery(d.ID)
			s.mu.Unlock()
			control = netip.AddrPortFrom(remote.Addr(), uint16(s.cfg.RemoteControlPort))
			if s.cfg.Trace != nil {
				s.cfg.Trace(fmt.Sprintf("normalizing profile control %s to %s", remote, control))
			}
			if !s.enet.connected(control) {
				// Record the identity now: the profile on this session can
				// arrive before the main-control connect below completes.
				if _, ok := s.recordDiscovery(d, netip.AddrPort{}, control, AvatarPort); !ok {
					return
				}
				go func() {
					// Native 3.4 replies to a profile bootstrap from its fixed
					// control port and sends the full profile on that same main
					// connection.
					ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
					defer cancel()
					if err := s.enet.Connect(ctx, control); err != nil {
						if s.cfg.Trace != nil {
							s.cfg.Trace(fmt.Sprintf("profile main-control connect %s: %v", control, err))
						}
						return
					}
					if _, ok := s.recordDiscovery(d, netip.AddrPort{}, control, AvatarPort); ok {
						_ = s.sendInitialProfile(control, true)
					}
				}()
				return
			}
		}
		id, ok := s.recordDiscovery(d, netip.AddrPort{}, control, AvatarPort)
		if ok {
			s.recordSessionProfileTag(id, remote, d.ProfileTag)
			go func() { _ = s.sendInitialProfile(control, true) }()
		}
		return
	}
	s.mu.Lock()
	id := s.byControl[remote]
	if id == "" {
		// Stock 3.4.3055 also dials us from the ENet port it advertised in
		// its discovery trailer, and may send its profile only there.
		id = s.cardSources[remote]
		if s.peers[id] == nil {
			id = ""
			for candidate, peer := range s.peers {
				if peer.enetSource == remote {
					id = candidate
					break
				}
			}
		}
		// An online contact keeps its address; another host cannot claim it.
		if p := s.peers[id]; p != nil && (!p.peer.Online || p.control.Addr() == remote.Addr()) {
			s.byControl[remote] = id
		} else {
			id = ""
		}
	}
	p := s.peers[id]
	ready := p != nil && p.peer.Online && s.verified[remote] == id
	s.mu.Unlock()
	if id == "" {
		if s.cfg.Trace != nil {
			s.cfg.Trace(fmt.Sprintf("dropped native event %d from unknown control %s", kind, remote))
		}
		s.probeUnknownRemote(remote)
		return
	} // no IP-only attribution or arbitrary peer fallback
	if kind == CmdHandshark {
		hs, err := ParseHandshark(plain)
		if err != nil || !validWireProfile(hs.Info) {
			if s.cfg.Trace != nil {
				s.cfg.Trace(fmt.Sprintf("received profile rejected from %s: parse=%v nameLen=%d status=%d",
					remote, err, len(hs.Info.Name), hs.Info.Status))
			}
			return
		}
		s.receiveProfile(id, remote, hs.Info, &hs)
		return
	}
	if !ready {
		return
	}
	switch kind {
	case CmdChangeInfo:
		var info profileChange
		if decodeNativeXML(plain, "X_CHANGE_INFO", &info) == nil && validWireProfile(info.wireProfile) {
			s.receiveProfile(id, remote, info.wireProfile, nil)
		}
	case CmdChangeStatus:
		if status, err := ParseChangeStatus(plain); err == nil && status <= StatusAway {
			s.mu.Lock()
			if p.peer.Status == status {
				s.mu.Unlock()
				return
			}
			p.peer.Status = status
			value := p.peer
			s.mu.Unlock()
			s.emitPeer(value)
		}
	case CmdHeartbeat:
		return
	case CmdQuit:
		var quit struct{}
		if decodeNativeXML(plain, "X_QUIT", &quit) == nil {
			if s.isStaleQuit(id, remote) {
				if s.cfg.Trace != nil {
					s.cfg.Trace(fmt.Sprintf("ignored stale X_QUIT for %s from %s", id, remote))
				}
				return
			}
			s.lose(remote, false)
		}
	case CmdSendMsg:
		message, err := ParseDirectMessage(plain)
		if err == nil && message.PacketID != 0 {
			if message.IsReadReceipt {
				if notify := s.cfg.Callbacks.MessageReceipt; notify != nil {
					notify(id, message.PacketID)
				}
				go s.ackChatMessage(remote, message.PacketID)
				return
			}
			if len(message.Parts) != 0 || message.RecallID != "" || message.HideRecord {
				if notify := s.cfg.Callbacks.Message; notify != nil {
					if err := notify(id, message); err != nil {
						return
					}
				}
				if !message.HideRecord {
					if text := message.Text(); text != "" && s.cfg.Callbacks.Text != nil {
						s.cfg.Callbacks.Text(id, message.PacketID, text)
					}
				}
				// Do not wait for ENet reliability inside the receive callback:
				// the peer cannot acknowledge a new frame until this callback has
				// returned and the incoming packet itself has been acknowledged.
				go s.ackChatMessage(remote, message.PacketID)
			}
		}
	case CmdSendReceipt:
		if packetID, err := ParseSendReceipt(plain); err == nil && s.cfg.Callbacks.MessageReceipt != nil {
			s.cfg.Callbacks.MessageReceipt(id, packetID)
		}
	case CmdSendFlashScreen:
		if flashType, err := ParseFlashScreen(plain); err == nil && s.cfg.Callbacks.FlashScreen != nil {
			s.cfg.Callbacks.FlashScreen(id, flashType)
		}
	case CmdGroupInvite:
		if info, err := ParseGroupInvite(plain); err == nil && s.cfg.Callbacks.GroupInvite != nil {
			s.cfg.Callbacks.GroupInvite(id, info)
		}
	case CmdGroupInviteRsp:
		if reply, err := ParseGroupInviteReply(plain); err == nil && s.cfg.Callbacks.GroupInviteReply != nil {
			s.cfg.Callbacks.GroupInviteReply(id, reply)
		}
	case CmdGroupReqInfo, CmdGroupReqUser:
		if groupID, err := ParseGroupQuery(kind, plain); err == nil && s.cfg.Callbacks.GroupQuery != nil {
			s.cfg.Callbacks.GroupQuery(id, kind, groupID)
		}
	case CmdGroupReqInfoRsp, CmdGroupReqUserRsp:
		if reply, err := ParseGroupQueryReply(kind, plain); err == nil && s.cfg.Callbacks.GroupQueryReply != nil {
			s.cfg.Callbacks.GroupQueryReply(id, reply)
		}
	case CmdGroupRoster:
		if roster, err := ParseGroupRoster(plain); err == nil && s.cfg.Callbacks.GroupRoster != nil {
			s.cfg.Callbacks.GroupRoster(id, roster)
		}
	case CmdGroupInfo:
		if s.cfg.Callbacks.GroupInfo != nil {
			if info, err := ParseGroupInfo(plain); err == nil && info.OwnerID == id && info.InfoVersion > 0 {
				s.cfg.Callbacks.GroupInfo(id, info)
			}
		}
		if s.cfg.Callbacks.GroupPhoto != nil {
			if info, ok := parseGroupPhoto(plain, id); ok {
				s.cfg.Callbacks.GroupPhoto(id, info.ID, *info.PhotoMD5, info.InfoVersion)
			}
		}
	case CmdGroupExit, CmdGroupDismiss, CmdGroupKick:
		if group, err := parseGroupDeparture(plain, kind); err == nil && s.cfg.Callbacks.GroupDeparture != nil {
			s.cfg.Callbacks.GroupDeparture(id, group, kind)
		}
	case cmdGroupFileRequest:
		s.onGroupFileRequest(remote, id, plain)
	case cmdGroupFileResponse:
		s.onGroupFileResponse(id, plain)
	case cmdGroupFolderResponse:
		s.onGroupFolderResponse(id, plain)
	case cmdGroupFolderRequest:
		s.onGroupFolderRequest(remote, id, plain)
	case CmdGroupText:
		if message, err := ParseGroupMessage(plain); err == nil && s.cfg.Callbacks.GroupText != nil {
			if err := s.cfg.Callbacks.GroupText(id, message); err == nil {
				go s.ackChatMessage(remote, message.Message.PacketID)
			}
		}
	case CmdSendMsgAck:
		if packetID, err := ParseSendMsgAck(plain); err == nil && packetID != 0 {
			key := receiptKey{id, packetID}
			s.mu.Lock()
			if done := s.receipts[key]; done != nil {
				delete(s.receipts, key)
				close(done)
			}
			s.mu.Unlock()
			if notify := s.cfg.Callbacks.TextAcknowledged; notify != nil {
				notify(id, packetID)
			}
		}
	case CmdSendFile:
		offer, err := ParseSendFile(plain)
		if err == nil && offer.TaskID != 0 &&
			offer.FileID != 0 && offer.FileID <= maxFileSelector && offer.Pwd == "" && offer.Size >= 0 &&
			s.cfg.Callbacks.Files != nil {
			s.cfg.Callbacks.Files(id, offer)
		}
	case CmdSendFolder:
		if offer, err := ParseFolderOffer(plain); err == nil && s.directories != nil && s.cfg.Callbacks.Folders != nil {
			s.cfg.Callbacks.Folders(id, offer)
		}
	case CmdOperateSendFolder, CmdOperateRecvFolder:
		s.onDirectoryOperation(id, kind, plain)
	case CmdFileReverseReq:
		if selector, err := ParseReverseFileReq(plain); err == nil {
			s.startReverseChannel(id, selector)
		}
	case CmdOperateSendFile:
		taskID, op, err := ParseOperateSendFile(plain)
		if err != nil || taskID == 0 {
			return
		}
		switch {
		case op == fileSendCancel && s.cfg.Callbacks.FileCancelled != nil:
			s.cfg.Callbacks.FileCancelled(id, taskID)
		case op == fileSendDirect && s.cfg.Callbacks.FileDirect != nil:
			s.cfg.Callbacks.FileDirect(id, taskID)
		}
	case CmdOperateRecvFile:
		taskID, op, err := ParseOperateRecvFile(plain)
		if err == nil {
			s.receiveFileOperation(id, taskID, op)
		}
	case CmdProgressRecvFile:
		p, err := ParseProgressRecvFile(plain)
		if err == nil {
			s.mu.Lock()
			offer, ok := s.files[p.TaskID]
			s.mu.Unlock()
			if ok && offer.peerID == id && p.TotalSize == offer.size && p.RecvdSize >= 0 && p.RecvdSize <= offer.size {
				s.reportFile(id, p.TaskID, p.RecvdSize, p.TotalSize, p.RecvdSize == p.TotalSize, nil)
			}
		}
	}
}

func validWireProfile(p wireProfile) bool {
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 160 || !utf8.ValidString(p.Name) || p.Status > StatusAway {
		return false
	}
	for _, field := range []string{p.Group, p.Sign, p.Company, p.Department, p.Phone, p.Mobile, p.Email, p.UserFace.Hash} {
		if len(field) > 512 || !utf8.ValidString(field) {
			return false
		}
	}
	return true
}

func (s *Service) receiveProfile(id string, remote netip.AddrPort, info wireProfile, hs *XMLHandshark) {
	s.mu.Lock()
	p := s.peers[id]
	if p == nil || s.byControl[remote] != id || s.ctx.Err() != nil || s.local.Status == StatusInvisible ||
		(p.peer.Online && p.control != remote && hs == nil) {
		s.mu.Unlock()
		return
	}
	first := !p.peer.Online
	if first {
		p.control = remote
		p.peer.Address = remote.String()
	}
	if hs != nil {
		s.verified[remote] = id
		port := hs.Net.FileTranTCPPort
		if port == bits.ReverseBytes16(AvatarPort) {
			port = AvatarPort // native 3.4.3055 serializes the stock port in network byte order
		}
		if port == 0 {
			port = AvatarPort
		}
		if first || p.control == remote {
			p.tcp = netip.AddrPortFrom(remote.Addr(), port)
			folderPort := bits.ReverseBytes16(hs.Net.FolderTranTCPPort)
			p.folderTCP = netip.AddrPort{}
			if folderPort != 0 {
				p.folderTCP = netip.AddrPortFrom(remote.Addr(), folderPort)
			}
			reversePort := bits.ReverseBytes16(hs.Net.FileTranTCPReversePort)
			if reversePort != 0 {
				p.reverseTCP = netip.AddrPortFrom(remote.Addr(), reversePort)
			}
		}
		p.peer.GoIM = hs.Features.GoIM
		if hs.Features.Major != 0 {
			p.peer.Version = fmt.Sprintf("%d.%d.%d", hs.Features.Major, hs.Features.Minor, hs.Features.Build)
		}
		msgFeature := strings.TrimSpace(hs.Features.Message)
		p.peer.NudgeSupported = hs.Features.Major == 3 && msgFeature != "" && msgFeature != "0"
	}
	p.peer.Name, p.peer.Group, p.peer.Sign = info.Name, info.Group, normalizeNativeLineEndings(info.Sign)
	p.peer.DirectReceive = info.ActiveSend == 1
	p.peer.Company, p.peer.Department, p.peer.Phone, p.peer.Mobile, p.peer.Email = info.Company, info.Department, info.Phone, info.Mobile, info.Email
	p.peer.Gender = ""
	switch strings.TrimSpace(info.Sex) {
	case sexMale:
		p.peer.Gender = "male"
	case sexFemale:
		p.peer.Gender = "female"
	}
	p.peer.Status, p.peer.Online = info.Status, true
	if p.avatarRevision == 0 || p.avatar != info.UserFace {
		p.avatar = info.UserFace
		p.avatarRevision++
	}
	revision, avatar, value := p.avatarRevision, p.avatar, p.peer
	s.mu.Unlock()
	if first {
		s.cfg.Diagnostics.Count(netdiag.Online)
	}
	if first && s.cfg.Trace != nil {
		s.cfg.Trace(fmt.Sprintf("peer online id=%s remote=%s version=%s", id, remote, value.Version))
	}
	s.emitPeer(value)
	if first {
		s.mu.Lock()
		sent := s.profileSent[remote] != nil
		if p.peer.Online {
			select {
			case <-p.ready:
			default:
				close(p.ready)
			}
		}
		s.mu.Unlock()
		if !sent {
			go func() { _ = s.sendInitialProfile(remote, true) }()
		}
	}
	if avatar.ID == 0 && avatar.Hash == "" {
		if s.cfg.Callbacks.AvatarUpdated != nil {
			s.cfg.Callbacks.AvatarUpdated(id, revision, nil)
		}
	} else {
		s.fetchAvatar(id, false)
	}
}

func (s *Service) emitPeer(p Peer) {
	if s.cfg.Callbacks.Peer != nil {
		s.cfg.Callbacks.Peer(p)
	}
}

func (s *Service) recordSessionProfileTag(id string, remote netip.AddrPort, tag [16]byte) {
	if tag == ([16]byte{}) || s.enet == nil {
		return
	}
	sess := s.enet.activeSession(remote)
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.peers[id]; p != nil {
		p.instanceTag = tag
	}
	if sess != nil {
		if s.sessionTags == nil {
			s.sessionTags = make(map[*enetSession][16]byte)
		}
		s.sessionTags[sess] = tag
	}
}

func (s *Service) isStaleQuit(id string, remote netip.AddrPort) bool {
	var sess *enetSession
	if s.enet != nil {
		sess = s.enet.activeSession(remote)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.peers[id]
	if p == nil {
		return false
	}
	// A second verified session of the same instance (stock 3.4.3055 keeps
	// its own outbound session beside our 9012 one) may carry the X_QUIT, but
	// only from the current control host: a session verified on another IP
	// (an old address or a host claiming the ID) must not take the contact
	// offline.
	if p.peer.Online && p.control.IsValid() && p.control != remote &&
		(s.verified[remote] != id || remote.Addr().Unmap() != p.control.Addr().Unmap()) {
		return true
	}
	if sess != nil && p.instanceTag != ([16]byte{}) {
		if tag, ok := s.sessionTags[sess]; ok && tag != ([16]byte{}) && tag != p.instanceTag {
			return true
		}
	}
	return false
}

// onLost handles a closed ENet session.
func (s *Service) onLost(remote netip.AddrPort) { s.lose(remote, true) }

// lose detaches remote. With failover, a contact whose current session closed
// stays online on another verified session (stock 3.4.3055 keeps both its
// own outbound session and our 9012 session); an X_QUIT never fails over.
func (s *Service) lose(remote netip.AddrPort, failover bool) {
	var sess *enetSession
	if s.enet != nil {
		sess = s.enet.activeSession(remote)
	}
	s.mu.Lock()
	id := s.byControl[remote]
	delete(s.byControl, remote)
	delete(s.verified, remote)
	delete(s.cardSources, remote)
	if sent := s.profileSent[remote]; sent != nil {
		delete(s.sessionTags, sent)
	}
	if sess != nil {
		delete(s.sessionTags, sess)
	}
	delete(s.profileSent, remote)
	p := s.peers[id]
	// A closed side session leaves the contact on its current one; a
	// verified X_QUIT ends the contact whichever session carried it.
	if p == nil || !p.peer.Online || (failover && p.control != remote) {
		s.mu.Unlock()
		return
	}
	if failover && s.enet != nil {
		for other, owner := range s.verified {
			if owner == id && other.Addr() == remote.Addr() && s.byControl[other] == id && s.enet.connected(other) {
				s.cfg.Diagnostics.Count(netdiag.Failover)
				p.control = other
				p.peer.Address = other.String()
				s.mu.Unlock()
				if s.cfg.Trace != nil {
					s.cfg.Trace(fmt.Sprintf("peer %s moved from closed session %s to %s", id, remote, other))
				}
				return
			}
		}
	}
	s.cfg.Diagnostics.Count(netdiag.Offline)
	if !failover {
		s.cfg.Diagnostics.Count(netdiag.Quit)
	}
	p.peer.Online = false
	stopReverseChannels(p)
	p.ready = make(chan struct{})
	value := p.peer
	s.mu.Unlock()
	if s.cfg.Trace != nil {
		s.cfg.Trace(fmt.Sprintf("peer offline id=%s remote=%s", id, remote))
	}
	s.emitPeer(value)
}

func (s *Service) notifyDiscoveryProbes(from netip.AddrPort, reply Discovery) {
	s.discMu.Lock()
	waiters := s.discProbes[from]
	delete(s.discProbes, from)
	s.discMu.Unlock()
	for _, ch := range waiters {
		select {
		case ch <- reply:
		default:
		}
	}
}

// probeDiscovery sends a unicast Announce from the service's own bound
// discovery port (9011) rather than an ephemeral port so strict local-port
// firewall whitelists permit manual native probes.
func (s *Service) probeDiscovery(ctx context.Context, target netip.AddrPort, self Discovery) (Discovery, error) {
	if !validUnicast(target) {
		return Discovery{}, errors.New("native discovery requires IPv4 endpoints")
	}
	self.Kind = Announce
	payload, err := self.MarshalBinary()
	if err != nil {
		return Discovery{}, err
	}
	done := make(chan Discovery, 1)
	s.discMu.Lock()
	if s.discConn == nil {
		s.discMu.Unlock()
		return Discovery{}, ErrNotConnected
	}
	s.discProbes[target] = append(s.discProbes[target], done)
	s.discMu.Unlock()
	defer func() {
		s.discMu.Lock()
		waiters := slices.DeleteFunc(s.discProbes[target], func(ch chan Discovery) bool { return ch == done })
		if len(waiters) == 0 {
			delete(s.discProbes, target)
		} else {
			s.discProbes[target] = waiters
		}
		s.discMu.Unlock()
	}()

	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for range 3 {
		s.discMu.Lock()
		conn := s.discConn
		s.discMu.Unlock()
		if conn == nil {
			return Discovery{}, ErrNotConnected
		}
		if _, err := conn.WriteToUDPAddrPort(payload, target); err != nil {
			return Discovery{}, err
		}
		timer := time.NewTimer(900 * time.Millisecond)
		select {
		case reply := <-done:
			timer.Stop()
			return reply, nil
		case <-probeCtx.Done():
			timer.Stop()
			return Discovery{}, probeCtx.Err()
		case <-s.ctx.Done():
			timer.Stop()
			return Discovery{}, s.ctx.Err()
		case <-timer.C:
		}
	}
	return Discovery{}, context.DeadlineExceeded
}

const reverseProbeCooldown = 10 * time.Second

// ProbeDiscovery sends a single non-blocking unicast discovery Announce to a
// target peer's discovery port (typically 9011). When the remote replies, the
// normal discovery reader records it and kicks off the ENet handshake.
func (s *Service) ProbeDiscovery(target netip.AddrPort) {
	if s.ctx == nil || s.ctx.Err() != nil || !s.allows(target) {
		return
	}
	s.mu.Lock()
	announce, hidden := s.selfDisc, s.local.Status == StatusInvisible
	s.mu.Unlock()
	if hidden {
		return
	}
	announce.Kind = Announce
	announce.Broadcast = s.broadcastFor(target.Addr())
	packet, err := announce.MarshalBinary()
	if err != nil {
		return
	}
	s.discMu.Lock()
	conn := s.discConn
	s.discMu.Unlock()
	if conn == nil {
		return
	}
	if _, err := conn.WriteToUDPAddrPort(packet, target); err == nil {
		s.cfg.Diagnostics.Count(netdiag.Probe)
	}
}

func (s *Service) probeUnknownRemote(remote netip.AddrPort) {
	ip := remote.Addr().Unmap()
	if s.ctx == nil || !ip.Is4() || !s.allows(remote) {
		return
	}
	now := time.Now()
	s.mu.Lock()
	if s.ctx.Err() != nil || s.local.Status == StatusInvisible ||
		s.cfg.DiscoveryPort == 0 ||
		s.byControl[remote] != "" || s.cardSources[remote] != "" {
		s.mu.Unlock()
		return
	}
	if s.reverseProbeAt == nil {
		s.reverseProbeAt = make(map[netip.Addr]time.Time)
	}
	if last, ok := s.reverseProbeAt[ip]; ok && now.Sub(last) < reverseProbeCooldown {
		s.mu.Unlock()
		return
	}
	if len(s.reverseProbeAt) >= 256 {
		for addr, at := range s.reverseProbeAt {
			if now.Sub(at) >= reverseProbeCooldown {
				delete(s.reverseProbeAt, addr)
			}
		}
		if len(s.reverseProbeAt) >= 256 {
			s.mu.Unlock()
			return
		}
	}
	s.reverseProbeAt[ip] = now
	port := uint16(s.cfg.DiscoveryPort)
	s.mu.Unlock()
	go s.ProbeDiscovery(netip.AddrPortFrom(ip, port))
}

func (s *Service) Probe(ctx context.Context, target netip.AddrPort, controlPort, transferPort int) error {
	_, err := s.ProbePeer(ctx, target, controlPort, transferPort)
	return err
}

func (s *Service) ProbePeer(ctx context.Context, target netip.AddrPort, controlPort, transferPort int) (Peer, error) {
	if !s.allows(target) {
		return Peer{}, errors.New("内网通目标不在当前网络接口")
	}
	s.mu.Lock()
	announce, hidden := s.selfDisc, s.local.Status == StatusInvisible
	s.mu.Unlock()
	if hidden {
		return Peer{}, errors.New("隐身状态下不可探测内网通")
	}
	announce.Broadcast = s.broadcastFor(target.Addr())
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	reply, err := s.probeDiscovery(ctx, target, announce)
	if err != nil {
		return Peer{}, fmt.Errorf("内网通发现 %s: %w", target, err)
	}
	if controlPort == 0 {
		controlPort = int(s.resolveControlPort(reply))
	}
	if transferPort == 0 {
		transferPort = int(AvatarPort)
	}
	control := netip.AddrPortFrom(target.Addr(), uint16(controlPort))
	id, ok := s.recordDiscovery(reply, target, control, uint16(transferPort))
	if !ok {
		return Peer{}, errors.New("内网通控制地址和已知设备冲突")
	}
	s.mu.Lock()
	p := s.peers[id]
	wait := p.ready
	s.mu.Unlock()
	s.kickHandshake(id, control)
	select {
	case <-wait:
		s.mu.Lock()
		peer := p.peer
		s.mu.Unlock()
		if !peer.Online {
			return Peer{}, ErrNotConnected
		}
		return peer, nil
	case <-ctx.Done():
		if s.enet.connected(control) {
			return Peer{}, fmt.Errorf("内网通资料握手 %s: %w", control, ctx.Err())
		}
		return Peer{}, fmt.Errorf("内网通控制握手 %s: %w", control, ctx.Err())
	case <-s.ctx.Done():
		return Peer{}, s.ctx.Err()
	}
}

func (s *Service) control(peerID string) (netip.AddrPort, netip.AddrPort, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.peers[peerID]; p != nil && p.peer.Online {
		return p.control, p.tcp, nil
	}
	return netip.AddrPort{}, netip.AddrPort{}, ErrNotConnected
}

func (s *Service) SendText(peerID, text string) error {
	return s.SendTextWithID(peerID, 0, text)
}

// SendQuit notifies a connected peer that this endpoint is going offline.
func (s *Service) SendQuit(peerID string) error {
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	return s.enet.SendAppCommand(control, CmdQuit, []byte("<X_QUIT docver=\"1\"/>"))
}

func (s *Service) SendReadReceipt(peerID string, packetID uint64, modern bool, summary string) error {
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	if modern {
		seq := uint64(max(1, s.messageSeq.Add(1)))
		payload, err := FormatModernReadReceipt(seq, summary)
		if err != nil {
			return err
		}
		return s.enet.SendAppCommand(control, CmdSendMsg, payload)
	}
	if packetID == 0 {
		return errors.New("invalid native receipt packet ID")
	}
	return s.enet.SendAppCommand(control, CmdSendReceipt, FormatSendReceipt(packetID))
}

func (s *Service) SendFlashScreen(peerID string) error {
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	return s.enet.SendAppCommand(control, CmdSendFlashScreen, FormatFlashScreen(1))
}

func (s *Service) SendTextWithID(peerID string, packetID uint64, text string) error {
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	if packetID == 0 || packetID > uint64(^uint32(0)) {
		packetID = uint64(s.messageSeq.Add(1))
	}
	payload, err := FormatSendMsg(packetID, text)
	if err != nil {
		return err
	}
	return s.enet.SendAppCommand(control, CmdSendMsg, payload)
}

func (s *Service) isStockPeer(peerID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.peers[peerID]
	return p != nil && !p.peer.GoIM
}

// SendTextConfirmed uses the same application identifiers on every delivery
// attempt. The caller can retain its outbox entry on an uncertain receipt.
func (s *Service) SendTextConfirmed(ctx context.Context, peerID string, packetID uint64, id, text string, queuedAt time.Time) error {
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	payload, err := formatMessage(packetID, id, nativeTextPartsForPeer(text, s.isStockPeer(peerID)), queuedAt)
	if err != nil {
		return err
	}
	return s.sendWithReceipt(ctx, peerID, control, CmdSendMsg, packetID, payload)
}

func (s *Service) SendTextRecall(ctx context.Context, peerID string, packetID uint64, id, targetID string) error {
	if packetID == 0 {
		return errors.New("invalid native recall packet")
	}
	body, err := formatRecallPayload(id, targetID)
	if err != nil {
		return err
	}
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	return s.sendWithReceipt(ctx, peerID, control, CmdSendMsg, packetID, formatDirectBody(packetID, body, time.Time{}))
}

func (s *Service) ackChatMessage(remote netip.AddrPort, packetID uint64) {
	if err := s.enet.SendAppCommand(remote, CmdSendMsgAck, FormatSendMsgAck(packetID)); err != nil && s.cfg.Trace != nil {
		s.cfg.Trace("send native message acknowledgement: " + err.Error())
	}
}

func (s *Service) sendWithReceipt(ctx context.Context, peerID string, control netip.AddrPort, kind uint32, packetID uint64, payload []byte) error {
	key := receiptKey{peerID, packetID}
	done := make(chan struct{})
	s.mu.Lock()
	if s.receipts[key] != nil {
		s.mu.Unlock()
		return ErrDeliveryUncertain
	}
	if s.receipts == nil {
		s.receipts = make(map[receiptKey]chan struct{})
	}
	s.receipts[key] = done
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.receipts[key] == done {
			delete(s.receipts, key)
		}
		s.mu.Unlock()
	}()
	if err := s.enet.SendAppCommand(control, kind, payload); err != nil && !errors.Is(err, ErrDeliveryUncertain) {
		return err
	}
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-timer.C:
	case <-ctx.Done():
	case <-s.ctx.Done():
	}
	return ErrDeliveryUncertain
}

func (s *Service) SendFileOffer(peerID string, taskID uint64, name string, size, lastMod int64, path string) error {
	return s.SendFileOfferWithIDs(peerID, taskID, taskID, name, size, lastMod, path)
}

func (s *Service) SendFileOfferWithIDs(peerID string, taskID, fileID uint64, name string, size, lastMod int64, path string) error {
	return s.SendFileOfferWithAccess(peerID, taskID, fileID, name, size, lastMod, path, FileAccess{})
}

func (s *Service) SendFileOfferWithAccess(peerID string, taskID, fileID uint64, name string, size, lastMod int64, path string, access FileAccess) error {
	control, err := s.prepareFileOfferWithAccess(peerID, taskID, fileID, size, path, access)
	if err != nil {
		return err
	}
	err = s.enet.SendAppCommand(control, CmdSendFile, FormatSendFile(taskID, fileID, name, size, lastMod))
	if err != nil && !errors.Is(err, ErrDeliveryUncertain) {
		s.dropFile(taskID)
	}
	return err
}

// RememberFileOffer makes the original selector available without sending another invitation.
func (s *Service) RememberFileOffer(peer string, task, file uint64, size int64, path string, access FileAccess) error {
	_, err := s.prepareFileOfferWithAccess(peer, task, file, size, path, access)
	return err
}

func (s *Service) HasFileOffer(peer string, task, file uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	offer, ok := s.files[task]
	return ok && offer.peerID == peer && offer.fileID == file
}

func (s *Service) RequestDirectSend(peerID string, taskID, fileID uint64) error {
	s.mu.Lock()
	peer := s.peers[peerID]
	if peer == nil || !peer.peer.Online {
		s.mu.Unlock()
		return ErrNotConnected
	}
	if !peer.peer.DirectReceive || peer.peer.GoIM {
		s.mu.Unlock()
		return errors.New("对方未开启内网通主动接收，请等待对方手动接收")
	}
	offer, exists := s.files[taskID]
	control := peer.control
	s.mu.Unlock()
	if !exists || offer.peerID != peerID || offer.fileID != fileID || offer.accepted {
		return errors.New("该文件当前无法主动发送")
	}
	return s.enet.SendAppCommand(control, CmdOperateSendFile, FormatOperateSendFile(taskID, fileSendDirect))
}

func (s *Service) SendChatImage(ctx context.Context, peerID string, packetID uint64, id string, taskID, fileID uint64, size int64, digest [16]byte, path string) error {
	part, err := chatImagePart(fileID, size, digest)
	if err != nil {
		return err
	}
	payload, err := formatMessage(packetID, id, []MsgDataTxt{part}, time.Time{})
	if err != nil {
		return err
	}
	control, err := s.prepareFileOffer(peerID, taskID, fileID, size, path)
	if err != nil {
		return err
	}
	err = s.sendWithReceipt(ctx, peerID, control, CmdSendMsg, packetID, payload)
	if err != nil && !errors.Is(err, ErrDeliveryUncertain) {
		s.dropFile(taskID)
	}
	return err
}

func chatImagePart(fileID uint64, size int64, digest [16]byte) (MsgDataTxt, error) {
	if size <= 0 || size > MaxChatImageBytes || fileID == avatarSelector || fileID == 0 || fileID > maxFileSelector {
		return MsgDataTxt{}, errors.New("invalid native chat image")
	}
	return MsgDataTxt{Img: &MsgTxt{T: "feihu", V: fmt.Sprintf("%d|%x", fileID, digest)}}, nil
}

func (s *Service) prepareFileOffer(peerID string, taskID, fileID uint64, size int64, path string) (netip.AddrPort, error) {
	return s.prepareFileOfferWithAccess(peerID, taskID, fileID, size, path, FileAccess{})
}

func (s *Service) prepareFileOfferWithAccess(peerID string, taskID, fileID uint64, size int64, path string, access FileAccess) (netip.AddrPort, error) {
	control, _, err := s.control(peerID)
	if err != nil {
		return netip.AddrPort{}, err
	}
	s.mu.Lock()
	p := s.peers[peerID]
	chunked := p != nil && !p.peer.GoIM
	if taskID == 0 || taskID > maxFileSelector || fileID == 0 || fileID > maxFileSelector || !validFileSize(size, chunked) {
		s.mu.Unlock()
		return netip.AddrPort{}, errors.New("内网通文件超出此版本的传输范围")
	}
	old, exists := s.files[taskID]
	if exists && (old.peerID != peerID || old.fileID != fileID || old.size != size) {
		s.mu.Unlock()
		return netip.AddrPort{}, errors.New("内网通任务编号已被占用")
	}
	if err := s.transfer.registerFileWithAccess(fileID, taskID, path, size, control.Addr(), chunked, access); err != nil {
		s.mu.Unlock()
		return netip.AddrPort{}, err
	}
	if !exists {
		s.files[taskID] = fileOffer{peerID: peerID, fileID: fileID, size: size}
	}
	s.mu.Unlock()
	return control, nil
}

func (s *Service) receiveFileOperation(peer string, task uint64, op uint32) {
	s.mu.Lock()
	offer, ok := s.files[task]
	if !ok || offer.peerID != peer {
		s.mu.Unlock()
		return
	}
	if op == fileReceiveAccept {
		offer.accepted = true
		s.files[task] = offer
		s.mu.Unlock()
		return
	}
	p := s.peers[peer]
	if op != fileReceiveStop && !(op == fileReceiveStopLegacy && p != nil && p.peer.GoIM) {
		s.mu.Unlock()
		return
	}
	reason := ErrFileRejected
	if offer.accepted {
		reason = ErrFileCancelled
	}
	s.dropFileLocked(task)
	s.mu.Unlock()
	s.reportFile(peer, task, 0, offer.size, false, reason)
}

func (s *Service) dropFile(task uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropFileLocked(task)
}

func (s *Service) dropFileLocked(task uint64) {
	offer := s.files[task]
	delete(s.files, task)
	for key, item := range s.groupFiles {
		if item.task == task {
			delete(s.groupFiles, key)
		}
	}
	if p := s.peers[offer.peerID]; p != nil && s.offerCountLocked(offer.peerID) == 0 {
		stopReverseChannels(p)
	}
	if offer.fileID != 0 {
		s.transfer.UnregisterFile(offer.fileID)
	}
}

func (s *Service) offerCountLocked(peerID string) int {
	count := 0
	for _, offer := range s.files {
		if offer.peerID == peerID {
			count++
		}
	}
	return count
}

func stopReverseChannels(p *nativePeer) {
	for selector, channel := range p.reverse {
		delete(p.reverse, selector)
		channel.cancel()
	}
}

// The receiver chooses the reverse selector independently of TASK_ID and
// FILE_ID. The bootstrap precedes the receiver's separate TCP file request.
// Keep it scoped to a peer with outstanding offers and leave file access
// checks to the normal transfer listener.
func (s *Service) startReverseChannel(peerID string, selector uint64) {
	if selector == 0 || selector > maxFileSelector {
		return
	}
	s.mu.Lock()
	p := s.peers[peerID]
	if p == nil || !p.peer.Online || !validUnicast(p.reverseTCP) ||
		p.reverse[selector] != nil || len(p.reverse) >= min(8, s.offerCountLocked(peerID)) {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	channel := &reverseChannel{cancel: cancel}
	if p.reverse == nil {
		p.reverse = make(map[uint64]*reverseChannel)
	}
	p.reverse[selector] = channel
	target := p.reverseTCP
	s.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			s.mu.Lock()
			if p.reverse[selector] == channel {
				delete(p.reverse, selector)
			}
			s.mu.Unlock()
		}()
		conn, err := openReverseFileChannel(ctx, s.cfg.BindIP, target, selector)
		if err != nil {
			if s.cfg.Trace != nil && ctx.Err() == nil {
				s.cfg.Trace("open native file reverse channel: " + err.Error())
			}
			return
		}
		defer conn.Close()
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
		defer stop()
		// No file data uses this connection. Hold it until the peer
		// disconnects or we no longer have outstanding offers for it.
		var unexpected [1]byte
		_, _ = io.ReadFull(conn, unexpected[:])
	}()
}

func (s *Service) onFileStream(task uint64, done, total int64, failure error) {
	s.mu.Lock()
	offer, ok := s.files[task]
	complete := failure == nil && done == total
	if ok {
		if complete {
			s.dropFileLocked(task)
		} else if done > 0 && !offer.accepted {
			offer.accepted = true
			s.files[task] = offer
		}
	}
	s.mu.Unlock()
	if ok {
		if failure != nil {
			failure = fmt.Errorf("内网通文件发送中断: %w", failure)
		}
		s.reportFile(offer.peerID, task, done, total, complete, failure)
	}
}

func (s *Service) reportFile(peer string, task uint64, done, total int64, complete bool, err error) {
	if s.cfg.Callbacks.FileProgress != nil {
		s.cfg.Callbacks.FileProgress(peer, task, done, total, complete, err)
	}
}

func (s *Service) StopReceiving(peerID string, taskID uint64) error {
	if taskID == 0 {
		return errors.New("invalid native file task")
	}
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	return s.enet.SendAppCommand(control, CmdOperateRecvFile, FormatOperateRecvFile(taskID, fileReceiveStop))
}

func (s *Service) CancelSend(peerID string, taskID uint64) error {
	if taskID == 0 {
		return errors.New("invalid native file task")
	}
	s.mu.Lock()
	for key, item := range s.groupFiles {
		if item.task == taskID {
			if key.peer != peerID {
				s.mu.Unlock()
				return errors.New("内网通任务与联系人不匹配")
			}
			s.dropFileLocked(taskID)
			s.mu.Unlock()
			return nil
		}
	}
	if offer, ok := s.files[taskID]; ok {
		if offer.peerID != peerID {
			s.mu.Unlock()
			return errors.New("内网通任务与联系人不匹配")
		}
		s.dropFileLocked(taskID)
	}
	s.mu.Unlock()
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	return s.enet.SendAppCommand(control, CmdOperateSendFile, FormatOperateSendFile(taskID, fileSendCancel))
}

func (s *Service) AcceptFile(ctx context.Context, peerID string, taskID, fileID uint64, total int64, destPath string, progress func(int64)) error {
	if err := s.receiveFile(ctx, peerID, taskID, fileID, total, destPath, false, progress, nil); err != nil {
		return err
	}
	return s.ReportFileReceived(peerID, taskID, total)
}

// StageFile keeps the received prefix on interruption. The caller reports completion
// after it has published the file. A stock sender may renew its task number while
// the data connection still serves the original file selector.
func (s *Service) StageFile(ctx context.Context, peerID string, taskID, fileID uint64, total int64, partial string, progress func(int64), currentTask func() uint64) error {
	return s.receiveFile(ctx, peerID, taskID, fileID, total, partial, true, progress, currentTask)
}

func (s *Service) receiveFile(ctx context.Context, peerID string, taskID, fileID uint64, total int64,
	destPath string, resume bool, progress func(int64), currentTask func() uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	control, tcp, err := s.control(peerID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	p := s.peers[peerID]
	stockClient := p != nil && !p.peer.GoIM
	s.mu.Unlock()
	if taskID == 0 || fileID == 0 || fileID > maxFileSelector || !validFileSize(total, stockClient) {
		return errors.New("invalid native file transfer")
	}
	selector := fileID // Older GoIM peers expect their offered file ID.
	if stockClient {
		selector = uint64(max(1, s.messageSeq.Add(1)))
	}
	key := reverseKey{remote: tcp.Addr(), selector: selector}
	reverseReady, err := s.transfer.expectReverse(key)
	if err != nil {
		return err
	}
	defer s.transfer.finishReverse(key)
	if err = s.enet.SendAppCommand(control, CmdFileReverseReq, FormatReverseFileReq(selector)); err != nil {
		return err
	}
	if err = s.enet.SendAppCommand(control, CmdOperateRecvFile, FormatOperateRecvFile(taskID, fileReceiveAccept)); err != nil {
		return err
	}
	// The native sender normally connects to our reverse listener before it
	// serves cmd 3. Keep the two-second fallback for older native builds and
	// synthetic peers that only implement the direct transfer path.
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-reverseReady:
	case <-timer.C:
	case <-ctx.Done():
		return ctx.Err()
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
	var lastReport time.Time
	var lastDone int64
	return downloadFileTo(ctx, s.cfg.BindIP, tcp, fileID, total, destPath, stockClient, resume, func(done, total int64) {
		if progress != nil {
			progress(done)
		}
		now := time.Now()
		elapsed := now.Sub(lastReport)
		if done == total || elapsed < time.Second || ctx.Err() != nil {
			return
		}
		rate := int64(0)
		if !lastReport.IsZero() {
			rate = int64(float64(done-lastDone) / elapsed.Seconds())
		}
		lastReport, lastDone = now, done
		task := taskID
		if currentTask != nil {
			task = currentTask()
		}
		// A lost progress packet must not discard a healthy TCP download.
		_ = s.reportReceiveProgress(peerID, task, done, total, rate)
	})
}

func (s *Service) reportReceiveProgress(peerID string, taskID uint64, done, total, rate int64) error {
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	speed := fmt.Sprintf("%d KB/s", rate/1024)
	return s.enet.SendAppCommand(control, CmdProgressRecvFile, FormatProgressRecvFile(taskID, total, done, speed))
}

func (s *Service) ReportFileReceived(peerID string, taskID uint64, size int64) error {
	return s.reportReceiveProgress(peerID, taskID, size, size, 0)
}

// AcknowledgeFileReceive reattaches the sender's transfer pane to an existing download.
func (s *Service) AcknowledgeFileReceive(peerID string, taskID uint64, done, total int64) error {
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	if err := s.enet.SendAppCommand(control, CmdOperateRecvFile, FormatOperateRecvFile(taskID, fileReceiveAccept)); err != nil {
		return err
	}
	if done >= total {
		return nil // Only publication may send 100%, including for empty files.
	}
	return s.reportReceiveProgress(peerID, taskID, done, total, 0)
}

func localWireProfile(p Peer, png []byte) wireProfile {
	info := wireProfile{Name: p.Name, Group: p.Group, Sign: p.Sign, Status: p.Status,
		Sex: sexUnspecified, Company: p.Company, Department: p.Department, Phone: p.Phone, Mobile: p.Mobile, Email: p.Email}
	if p.DirectReceive {
		info.ActiveSend = 1
	}
	if p.Gender == "male" {
		info.Sex = sexMale
	} else if p.Gender == "female" {
		info.Sex = sexFemale
	}
	if len(png) != 0 {
		digest := md5.Sum(png)
		info.UserFace = wireAvatar{ID: avatarSelector, Hash: hex.EncodeToString(digest[:])}
	}
	return info
}

func (s *Service) UpdateProfile(p Peer, png []byte) {
	info := localWireProfile(p, png)
	s.mu.Lock()
	previous := s.local
	if info == previous {
		s.mu.Unlock()
		return
	}
	s.transfer.SetAvatar(png)
	s.local = info
	_, _ = rand.Read(s.selfDisc.ProfileTag[:])
	var targets []netip.AddrPort
	for _, peer := range s.peers {
		if peer.peer.Online {
			targets = append(targets, peer.control)
		}
	}
	s.mu.Unlock()
	go func() {
		payload := formatProfileChange(info)
		for i, target := range targets {
			if i > 0 && i%heartbeatBatchSize == 0 {
				select {
				case <-s.ctx.Done():
					return
				case <-time.After(heartbeatBatchPause):
				}
			}
			s.mu.Lock()
			current := s.local == info
			s.mu.Unlock()
			if !current || s.ctx.Err() != nil {
				return
			}
			go func() { _ = s.enet.SendAppCommand(target, CmdChangeInfo, payload) }()
		}
	}()
	if previous.Status == StatusInvisible && info.Status != StatusInvisible {
		s.broadcastAnnounce()
	}
}

func (s *Service) avatarAllowed(ip netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.peers {
		// A directed avatar pull can arrive after the authenticated control
		// session and before the full profile marks the peer online. Discovery
		// or the verified control endpoint is enough to bind the request to a
		// known native identity.
		if p.control.Addr() == ip || p.discovery.Addr() == ip {
			return true
		}
	}
	return false
}

func (s *Service) AvatarCurrent(peerID string, revision uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.peers[peerID]
	return p != nil && p.peer.Online && p.avatarRevision == revision
}

func (s *Service) FetchAvatar(peerID string) error {
	_, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	s.fetchAvatar(peerID, true)
	return nil
}

const MaxChatImageBytes = 24 << 20

func (s *Service) reverseMediaLock(ip netip.Addr) *sync.Mutex {
	ip = ip.Unmap()
	s.reverseMediaMu.Lock()
	defer s.reverseMediaMu.Unlock()
	lock := s.reverseMediaLocks[ip]
	if lock == nil {
		lock = &sync.Mutex{}
		s.reverseMediaLocks[ip] = lock
	}
	return lock
}

func randomReverseToken() uint64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	token := binary.BigEndian.Uint64(b[:]) & ((1 << 63) - 1)
	if token == 0 {
		token = 1
	}
	return token
}

func (s *Service) fetchMediaWithFallback(ctx context.Context, peerID string, control, tcp netip.AddrPort, selector, limit uint32, timeout time.Duration) ([]byte, error) {
	data, err := fetchMedia(ctx, s.cfg.BindIP, tcp, selector, limit, timeout)
	if err == nil || ctx.Err() != nil {
		return data, err
	}
	var connectErr mediaConnectError
	if !errors.As(err, &connectErr) || s.transfer == nil || s.transfer.ReversePort() <= 0 {
		return nil, err
	}
	if !validUnicast(control) || !validUnicast(tcp) {
		return nil, err
	}
	return s.fetchMediaReverse(ctx, control, tcp.Addr(), selector, limit, timeout, err)
}

func (s *Service) fetchMediaReverse(ctx context.Context, control netip.AddrPort, remote netip.Addr, selector, limit uint32, timeout time.Duration, directErr error) ([]byte, error) {
	lock := s.reverseMediaLock(remote)
	lock.Lock()
	defer lock.Unlock()

	var lastErr error = directErr
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if s.ctx.Err() != nil {
			return nil, s.ctx.Err()
		}
		token := randomReverseToken()
		conns, cleanup, err := s.transfer.expectReverseMedia(remote)
		if err != nil {
			return nil, err
		}
		if err := s.enet.SendAppCommand(control, CmdFileReverseReq, FormatReverseFileReq(token)); err != nil {
			cleanup()
			return nil, err
		}
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)
		data, err := s.pullReverseMediaAttempt(attemptCtx, conns, selector, limit, token)
		cancel()
		cleanup()
		if err == nil {
			return data, nil
		}
		lastErr = err
		if attempt == 0 && errors.Is(err, errReverseBeforeBind) && ctx.Err() == nil && s.ctx.Err() == nil {
			continue
		}
		return nil, lastErr
	}
	return nil, lastErr
}

func (s *Service) pullReverseMediaAttempt(ctx context.Context, conns <-chan net.Conn, selector, limit uint32, token uint64) ([]byte, error) {
	waitDeadline := time.NewTimer(min(5*time.Second, time.Until(deadlineOr(ctx, 5*time.Second))))
	defer waitDeadline.Stop()
	open := transferOpenRequest(selector)
	for {
		select {
		case conn := <-conns:
			data, err := fetchMediaOverConn(ctx, conn, selector, limit, open, &token)
			_ = conn.Close()
			if err == nil {
				return data, nil
			}
			if errors.Is(err, errReverseTokenMismatch) && ctx.Err() == nil {
				continue
			}
			return nil, err
		case <-waitDeadline.C:
			return nil, errors.New("timed out waiting for native reverse media connection")
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-s.ctx.Done():
			return nil, s.ctx.Err()
		}
	}
}

func deadlineOr(ctx context.Context, fallback time.Duration) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return time.Now().Add(fallback)
}

func (s *Service) FetchChatImage(ctx context.Context, peerID string, ref ChatImageRef) ([]byte, error) {
	control, tcp, err := s.control(peerID)
	if err != nil {
		return nil, err
	}
	if ref.Selector == 0 || ref.Selector == avatarSelector {
		return nil, errors.New("invalid native chat image selector")
	}
	data, err := s.fetchMediaWithFallback(ctx, peerID, control, tcp, ref.Selector, MaxChatImageBytes, 15*time.Second)
	if err == nil && md5.Sum(data) != ref.Digest {
		return nil, errors.New("native chat image did not match its digest")
	}
	return data, err
}

func (s *Service) fetchAvatar(peerID string, force bool) {
	s.mu.Lock()
	p := s.peers[peerID]
	if p == nil || !p.peer.Online || p.avatarFetching || p.avatar.ID == 0 && p.avatar.Hash == "" ||
		!force && p.avatarCached == p.avatarRevision {
		s.mu.Unlock()
		return
	}
	p.avatarFetching = true
	s.mu.Unlock()
	go func() {
		if s.avatarSem != nil {
			select {
			case s.avatarSem <- struct{}{}:
				defer func() { <-s.avatarSem }()
			case <-s.ctx.Done():
				s.mu.Lock()
				p.avatarFetching = false
				s.mu.Unlock()
				return
			}
		}
		for {
			s.mu.Lock()
			rev, control, tcp, avatar, online := p.avatarRevision, p.control, p.tcp, p.avatar, p.peer.Online
			s.mu.Unlock()
			var png []byte
			if online && (avatar.ID != 0 || avatar.Hash != "") {
				selector := avatar.ID
				if selector == 0 {
					selector = avatarSelector
				}
				if selector <= maxFileSelector {
					data, err := s.fetchMediaWithFallback(s.ctx, peerID, control, tcp, uint32(selector), avatarMaxBytes, 5*time.Second)
					if err == nil {
						png, err = validateAvatar(data)
					}
					if s.cfg.Trace != nil && err != nil {
						s.cfg.Trace("avatar transfer: " + err.Error())
					}
				}
			}
			s.mu.Lock()
			if rev != p.avatarRevision {
				s.mu.Unlock()
				continue
			}
			p.avatarFetching = false
			current := p.peer.Online && len(png) > 0
			if current {
				p.avatarCached = rev
			}
			s.mu.Unlock()
			if current && s.cfg.Callbacks.AvatarUpdated != nil {
				s.cfg.Callbacks.AvatarUpdated(peerID, rev, png)
			}
			return
		}
	}()
}
