package core

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"goim/internal/domain"
	ipmsgproto "goim/internal/ipmsg"
	"goim/internal/neiwangtong"
	"goim/internal/netdiag"
)

func (n *Node) initializeCompatibility() {
	if n.compatibilityDisabled {
		return
	}
	settings := n.data.State.Settings
	if n.ipmsgOverride {
		n.ipmsgStatus = domain.CompatibilityStatus{Unavailable: true, Problem: "本次运行已通过 --no-ipmsg 禁用飞鸽／飞秋互通"}
	}
	if cfg := settings.Neiwangtong; cfg.Enabled {
		_ = n.applyNeiwangtong(cfg)
	}
	if cfg := settings.IPMSG; cfg.Enabled && !n.ipmsgOverride {
		_ = n.applyIPMSG(cfg)
	}
}

func (n *Node) connectVia(transport, raw string) error {
	address := strings.TrimSpace(raw)
	if address == "" {
		return errors.New("请输入 IP 或 IP:端口")
	}
	switch transport {
	case domain.TransportAuto:
		endpoint, err := parseAutoEndpoint(address)
		if err != nil {
			return err
		}
		key := "auto:" + endpoint.String()
		n.mu.Lock()
		if n.closing || n.dialing[key] {
			n.mu.Unlock()
			return nil
		}
		n.dialing[key] = true
		n.mu.Unlock()
		n.async(func() {
			defer func() { n.mu.Lock(); delete(n.dialing, key); n.mu.Unlock() }()
			if err := n.connectAuto(endpoint); err != nil && n.ctx.Err() == nil {
				n.report(err)
			}
		})
	case domain.TransportGoIM:
		n.dialTo(address, "", false)
	case domain.TransportIPMSG:
		if addr, err := netip.ParseAddr(strings.Trim(address, "[]")); err == nil && addr.Unmap().Is4() {
			s := n.snapshot(false)
			address = netip.AddrPortFrom(addr.Unmap(), uint16(s.Settings.IPMSG.Port)).String()
		}
		n.async(func() {
			if err := n.connectLegacy(address); err != nil {
				n.report(err)
			}
		})
	case domain.TransportNeiwangtong:
		if addr, err := netip.ParseAddr(strings.Trim(address, "[]")); err == nil && addr.Unmap().Is4() {
			s := n.snapshot(false)
			address = netip.AddrPortFrom(addr.Unmap(), uint16(s.Settings.Neiwangtong.Port)).String()
		}
		n.async(func() {
			if err := n.connectNeiwangtong(address); err != nil {
				n.report(err)
			}
		})
	default:
		return errors.New("未知连接方式")
	}
	return nil
}

func parseAutoEndpoint(raw string) (netip.AddrPort, error) {
	if address, err := netip.ParseAddr(strings.Trim(raw, "[]")); err == nil && !address.IsUnspecified() && !address.IsMulticast() {
		return netip.AddrPortFrom(address.Unmap(), 47842), nil
	}
	if endpoint, err := netip.ParseAddrPort(raw); err == nil && endpoint.Port() != 0 &&
		!endpoint.Addr().IsUnspecified() && !endpoint.Addr().IsMulticast() {
		return netip.AddrPortFrom(endpoint.Addr().Unmap(), endpoint.Port()), nil
	}
	return netip.AddrPort{}, errors.New("自动连接需要 IP 或 IP:GoIM 端口")
}

func (n *Node) connectAuto(endpoint netip.AddrPort) error {
	n.mu.Lock()
	var knownGoIM string
	for _, peer := range n.data.State.Peers {
		if peer.Transport == domain.TransportGoIM && len(peer.PublicKey) != 0 && peer.Address == endpoint.String() {
			knownGoIM = peer.ID
			break
		}
	}
	nwt, legacy := n.neiwangtong != nil, n.legacy != nil
	settings := n.data.State.Settings
	n.mu.Unlock()
	tlsErr := n.connectGoIM(endpoint.String(), knownGoIM)
	if tlsErr == nil {
		return nil
	}
	if knownGoIM != "" || !endpoint.Addr().Is4() || (!nwt && !legacy) {
		return fmt.Errorf("无法连接 GoIM %s: %w", endpoint, tlsErr)
	}
	var attempts []error
	if nwt && n.ctx.Err() == nil {
		address := netip.AddrPortFrom(endpoint.Addr(), uint16(settings.Neiwangtong.Port))
		if err := n.connectNeiwangtong(address.String()); err == nil {
			return nil
		} else if errors.Is(err, errNeedsGoIMConnection) {
			return fmt.Errorf("%w: %v", err, tlsErr)
		} else {
			attempts = append(attempts, err)
		}
	}
	if legacy && n.ctx.Err() == nil {
		address := netip.AddrPortFrom(endpoint.Addr(), uint16(settings.IPMSG.Port))
		if err := n.connectLegacy(address.String()); err == nil {
			return nil
		} else {
			attempts = append(attempts, err)
		}
	}
	return fmt.Errorf("自动连接 %s 失败（GoIM: %v）: %w", endpoint.Addr(), tlsErr, errors.Join(attempts...))
}

func (n *Node) setCompatibility(transport string, cfg domain.CompatibilityConfig) error {
	if cfg.Port < 1 || cfg.Port > 65535 {
		return errors.New("端口须在 1 到 65535 之间")
	}
	n.compatMu.Lock()
	defer n.compatMu.Unlock()
	if transport == domain.TransportNeiwangtong {
		n.mu.Lock()
		if cfg == n.data.State.Settings.Neiwangtong && cfg.Enabled == (n.neiwangtong != nil) {
			n.neiwangtongStatus.Pending = nil
			n.neiwangtongStatus.Problem = ""
			n.mu.Unlock()
			n.signal()
			return nil
		}
		if n.neiwangtongTransfersActiveLocked() {
			n.neiwangtongStatus.Pending = &cfg
			n.neiwangtongStatus.Problem = ""
			n.mu.Unlock()
			n.signal()
			return nil
		}
		n.neiwangtongStatus.Pending = nil
		n.mu.Unlock()
		return n.applyNeiwangtong(cfg)
	}
	if transport != domain.TransportIPMSG {
		return errors.New("未知互通协议")
	}
	if n.ipmsgOverride {
		return errors.New("本次运行已通过 --no-ipmsg 禁用飞鸽／飞秋互通")
	}

	n.mu.Lock()
	if cfg == n.data.State.Settings.IPMSG && cfg.Enabled == (n.legacy != nil) {
		n.ipmsgStatus.Pending = nil
		n.ipmsgStatus.Problem = ""
		n.mu.Unlock()
		n.signal()
		return nil
	}
	if n.ipmsgTransfersActiveLocked() {
		n.ipmsgStatus.Pending = &cfg
		n.ipmsgStatus.Problem = ""
		n.mu.Unlock()
		n.signal()
		return nil
	}
	n.ipmsgStatus.Pending = nil
	n.mu.Unlock()
	return n.applyIPMSG(cfg)
}

func (n *Node) ipmsgTransfersActiveLocked() bool {
	for _, t := range n.data.State.Transfers {
		if t.LegacyTransport == domain.TransportIPMSG &&
			(t.Status == "preparing" || t.Status == "transferring" || t.Status == "verifying" || n.transfers[t.ID] != nil) {
			return true
		}
	}
	return false
}

func (n *Node) neiwangtongTransfersActiveLocked() bool {
	for _, t := range n.data.State.Transfers {
		if t.LegacyTransport == domain.TransportNeiwangtong &&
			(t.Status == "preparing" || t.Status == "transferring" || t.Status == "verifying" || n.transfers[t.ID] != nil) {
			return true
		}
	}
	return false
}

func (n *Node) kickCompatibility() {
	n.mu.Lock()
	if n.closing || n.compatScheduled {
		n.mu.Unlock()
		return
	}
	hasPendingIPMSG := n.ipmsgStatus.Pending != nil && !n.ipmsgTransfersActiveLocked()
	hasPendingNWT := n.neiwangtongStatus.Pending != nil && !n.neiwangtongTransfersActiveLocked()
	if !hasPendingIPMSG && !hasPendingNWT {
		n.mu.Unlock()
		return
	}
	n.compatScheduled = true
	n.mu.Unlock()
	n.async(func() {
		n.compatMu.Lock()
		defer n.compatMu.Unlock()
		n.mu.Lock()
		n.compatScheduled = false
		if n.closing {
			n.mu.Unlock()
			return
		}
		var applyIP *domain.CompatibilityConfig
		if n.ipmsgStatus.Pending != nil && !n.ipmsgTransfersActiveLocked() {
			cfg := *n.ipmsgStatus.Pending
			n.ipmsgStatus.Pending = nil
			applyIP = &cfg
		}
		var applyNWT *domain.CompatibilityConfig
		if n.neiwangtongStatus.Pending != nil && !n.neiwangtongTransfersActiveLocked() {
			cfg := *n.neiwangtongStatus.Pending
			n.neiwangtongStatus.Pending = nil
			applyNWT = &cfg
		}
		n.mu.Unlock()
		if applyIP != nil {
			if err := n.applyIPMSG(*applyIP); err != nil {
				n.report(err)
			}
		}
		if applyNWT != nil {
			if err := n.applyNeiwangtong(*applyNWT); err != nil {
				n.report(err)
			}
		}
	})
}

// applyIPMSG opens both replacement sockets before touching the active service or
// persisting the change. The caller serializes adapter changes.
func (n *Node) applyIPMSG(cfg domain.CompatibilityConfig) error {
	var service *ipmsgproto.Service
	live := new(atomic.Bool)
	if cfg.Enabled {
		port := strconv.Itoa(cfg.Port)
		if _, goPort, _ := net.SplitHostPort(n.listener.Addr().String()); port == goPort || cfg.Port == discoveryPort {
			return n.compatFailure(fmt.Errorf("端口 %d 已用于 GoIM 通信", cfg.Port))
		}
		var err error
		service, err = n.newIPMSG(cfg.Port, live)
		if err != nil {
			return n.compatFailure(err)
		}
	}
	n.mu.Lock()
	if n.ipmsgTransfersActiveLocked() {
		n.ipmsgStatus.Pending = &cfg
		n.mu.Unlock()
		if service != nil {
			service.Close()
		}
		n.signal()
		return nil
	}
	oldSettings := n.data.State.Settings.IPMSG
	n.data.State.Settings.IPMSG = cfg
	if err := saveStore(n.db, &n.data); err != nil {
		n.data.State.Settings.IPMSG = oldSettings
		n.mu.Unlock()
		if service != nil {
			service.Close()
		}
		return n.compatFailure(err)
	}
	old := n.legacy
	if n.legacyLive != nil {
		n.legacyLive.Store(false)
	}
	n.legacy, n.legacyLive = service, live
	n.ipmsgStatus = domain.CompatibilityStatus{Active: service != nil}
	n.clearCompatibilityRoutesLocked(legacyIPMSG)
	n.data.State.Revision++
	n.data.State.Error = ""
	autoDiscovery := !n.data.State.Settings.DisableAutoDiscovery
	broadcast := n.discovery && autoDiscovery
	live.Store(service != nil)
	n.mu.Unlock()
	n.signal()
	if old != nil {
		old.Close()
	}
	n.syncLegacyNativePeers()
	if service != nil {
		service.SetBroadcastEnabled(broadcast)
	}
	n.replayAvailableCompatibility()
	if service != nil && autoDiscovery {
		n.probeCompatibilityTransport(true, legacyIPMSG)
	}
	return nil
}

func (n *Node) compatFailure(err error) error {
	err = fmt.Errorf("飞鸽／飞秋互通: %w", err)
	n.mu.Lock()
	n.ipmsgStatus.Problem = err.Error()
	n.mu.Unlock()
	n.signal()
	return err
}

func (n *Node) applyNeiwangtong(cfg domain.CompatibilityConfig) error {
	var service *neiwangtong.Service
	live := new(atomic.Bool)
	if cfg.Enabled {
		port := strconv.Itoa(cfg.Port)
		if _, goPort, _ := net.SplitHostPort(n.listener.Addr().String()); port == goPort || cfg.Port == discoveryPort {
			return n.compatNwtFailure(fmt.Errorf("端口 %d 已用于 GoIM 通信", cfg.Port))
		}
		n.mu.Lock()
		current := n.neiwangtong
		n.mu.Unlock()
		if current != nil {
			return n.rebindNeiwangtongDiscovery(current, cfg)
		}
		var err error
		service, err = n.newNeiwangtong(cfg.Port, live)
		if err != nil {
			return n.compatNwtFailure(err)
		}
	}
	n.mu.Lock()
	if n.neiwangtongTransfersActiveLocked() {
		n.neiwangtongStatus.Pending = &cfg
		n.mu.Unlock()
		if service != nil {
			service.Close()
		}
		n.signal()
		return nil
	}
	oldSettings := n.data.State.Settings.Neiwangtong
	n.data.State.Settings.Neiwangtong = cfg
	if err := saveStore(n.db, &n.data); err != nil {
		n.data.State.Settings.Neiwangtong = oldSettings
		n.mu.Unlock()
		if service != nil {
			service.Close()
		}
		return n.compatNwtFailure(err)
	}
	old := n.neiwangtong
	if n.neiwangtongLive != nil {
		n.neiwangtongLive.Store(false)
	}
	n.neiwangtong, n.neiwangtongLive = service, live
	n.neiwangtongStatus = domain.CompatibilityStatus{Active: service != nil}
	n.clearCompatibilityRoutesLocked(transportNWT)
	n.data.State.Revision++
	n.data.State.Error = ""
	autoDiscovery := !n.data.State.Settings.DisableAutoDiscovery
	broadcast := n.discovery && autoDiscovery
	live.Store(service != nil)
	n.mu.Unlock()
	n.signal()
	if old != nil {
		old.Close()
	}
	n.syncLegacyNativePeers()
	if service != nil {
		service.SetBroadcastEnabled(broadcast)
	}
	n.replayAvailableCompatibility()
	if service != nil && autoDiscovery {
		n.probeCompatibilityTransport(true, transportNWT)
	}
	return nil
}

const (
	compatProbeInterval        = 60 * time.Second
	compatProbePendingInterval = 5 * time.Second
)

const maxCompatProbesPerTick = 32

// probePersistedCompatibility dispatches unicast discovery packets via n.async
// to offline persisted Neiwangtong and IPMSG/FeiQ contacts so cross-subnet
// peers automatically reconnect after restart without relying on local
// broadcasts. When force is true (user-initiated refresh), per-peer cooldowns
// and per-tick caps are bypassed.
func (n *Node) probePersistedCompatibility(force bool) {
	n.probeCompatibilityTransport(force, "")
}

// Starting the second adapter must not start another forced sweep of the first.
func (n *Node) probeCompatibilityTransport(force bool, only string) {
	now := time.Now()
	type probe struct {
		id, key, address string
		addr             netip.AddrPort
		feiq             bool
	}
	var nwt *neiwangtong.Service
	var legacy *ipmsgproto.Service
	var nwtTargets, legacyTargets []probe

	n.mu.Lock()
	if n.closing || n.data.State.Self.Presence == domain.PresenceInvisible {
		n.mu.Unlock()
		return
	}
	nwt, legacy = n.neiwangtong, n.legacy
	if nwt == nil && legacy == nil {
		n.mu.Unlock()
		return
	}
	pendingOutbox := make(map[string]bool)
	for _, delivery := range n.data.Outbox {
		pendingOutbox[delivery.PeerID] = true
	}
	nwtPort := n.data.State.Settings.Neiwangtong.Port
	if nwtPort < 1 || nwtPort > 65535 {
		nwtPort = domain.NeiwangtongDiscoveryPort
	}
	if n.compatProbeAt == nil {
		n.compatProbeAt = make(map[string]time.Time)
	}
	liveKeys := make(map[string]struct{}, len(n.data.State.Peers))
	for _, peer := range n.data.State.Peers {
		if peer.Transport == transportNWT || peer.Transport == legacyIPMSG {
			liveKeys[peer.Transport+":"+peer.ID] = struct{}{}
		}
	}
	for key := range n.compatProbeAt {
		if strings.HasPrefix(key, "goim-route:") {
			continue
		}
		if _, ok := liveKeys[key]; !ok {
			delete(n.compatProbeAt, key)
		}
	}
	seenNWT := make(map[netip.AddrPort]bool)
	seenLegacy := make(map[netip.AddrPort]bool)
	peers := n.data.State.Peers
	total := len(peers)
	start := 0
	if total > 0 {
		start = n.compatProbeCursor % total
		if start < 0 {
			start = 0
		}
	}
	nextCursor := start
	for offset := 0; offset < total; offset++ {
		idx := (start + offset) % total
		if !force && len(nwtTargets)+len(legacyTargets) >= maxCompatProbesPerTick {
			nextCursor = idx
			break
		}
		peer := peers[idx]
		nextCursor = (idx + 1) % total
		if peer.Online || peer.Address == "" || peer.CompatibilityAliasOf != "" || peer.IsLegacyNeiwangtong() {
			continue
		}
		if n.data.ContactVisibility[peer.ID] != "" {
			continue
		}
		if only != "" && peer.Transport != only {
			continue
		}
		if peer.Transport != transportNWT && peer.Transport != legacyIPMSG {
			continue
		}
		endpoint, err := netip.ParseAddrPort(peer.Address)
		if err != nil {
			continue
		}
		ip := endpoint.Addr().Unmap()
		if !ip.Is4() || ip.IsUnspecified() || ip.IsMulticast() {
			continue
		}
		interval := compatProbeInterval
		if pendingOutbox[peer.ID] {
			interval = compatProbePendingInterval
		}
		key := peer.Transport + ":" + peer.ID
		if !force {
			if last, ok := n.compatProbeAt[key]; ok && now.Sub(last) < interval {
				continue
			}
		}
		switch peer.Transport {
		case transportNWT:
			if nwt == nil {
				continue
			}
			port := n.data.CompatDiscoveryPorts[peer.ID]
			if port == 0 {
				port = uint16(nwtPort)
			}
			target := netip.AddrPortFrom(ip, port)
			if !seenNWT[target] {
				seenNWT[target] = true
				nwtTargets = append(nwtTargets, probe{id: peer.ID, key: key, address: peer.Address, addr: target})
			}
			n.compatProbeAt[key] = now
		case legacyIPMSG:
			if legacy == nil || endpoint.Port() == 0 {
				continue
			}
			target := netip.AddrPortFrom(ip, endpoint.Port())
			if !seenLegacy[target] {
				seenLegacy[target] = true
				legacyTargets = append(legacyTargets, probe{id: peer.ID, key: key, address: peer.Address, addr: target,
					feiq: peer.ClientType == domain.ClientFeiQ,
				})
			}
			n.compatProbeAt[key] = now
		}
	}
	if !force && total > 0 {
		n.compatProbeCursor = nextCursor
	}
	n.mu.Unlock()

	if len(nwtTargets) == 0 && len(legacyTargets) == 0 {
		return
	}
	n.async(func() {
		// Spread a large address book over several batches. A broadcast reply
		// may already have brought a peer online by the time its turn comes.
		for i, target := range append(nwtTargets, legacyTargets...) {
			if i > 0 && i%16 == 0 {
				select {
				case <-n.ctx.Done():
					return
				case <-time.After(40 * time.Millisecond):
				}
			}
			native := i < len(nwtTargets)
			n.mu.Lock()
			stop := n.closing || n.data.State.Self.Presence == domain.PresenceInvisible
			idx := n.peerIndexLocked(&n.data.State, target.id)
			// A newer sweep supersedes work still queued for this peer.
			skip := idx < 0 || n.compatProbeAt[target.key] != now || n.data.State.Peers[idx].Address != target.address ||
				n.data.State.Peers[idx].Online || n.data.State.Peers[idx].CompatibilityAliasOf != "" || n.data.ContactVisibility[target.id] != "" ||
				(native && n.neiwangtong != nwt) || (!native && n.legacy != legacy)
			n.mu.Unlock()
			if stop {
				return
			}
			if skip {
				continue
			}
			if native {
				nwt.ProbeDiscovery(target.addr)
			} else {
				n.diag.Count(netdiag.LegacyProbe)
				legacy.ProbeUnicast(target.addr, target.feiq)
			}
		}
	})
}

func (n *Node) rebindNeiwangtongDiscovery(service *neiwangtong.Service, cfg domain.CompatibilityConfig) error {
	next, err := service.PrepareDiscovery(cfg.Port)
	if err != nil {
		return n.compatNwtFailure(err)
	}
	n.mu.Lock()
	if n.neiwangtongTransfersActiveLocked() {
		n.neiwangtongStatus.Pending = &cfg
		n.mu.Unlock()
		_ = next.Close()
		n.signal()
		return nil
	}
	old := n.data.State.Settings.Neiwangtong
	n.data.State.Settings.Neiwangtong = cfg
	if err := saveStore(n.db, &n.data); err != nil {
		n.data.State.Settings.Neiwangtong = old
		n.mu.Unlock()
		_ = next.Close()
		return n.compatNwtFailure(err)
	}
	n.neiwangtongStatus = domain.CompatibilityStatus{Active: true}
	n.data.State.Error = ""
	n.data.State.Revision++
	service.AdoptDiscovery(next)
	n.mu.Unlock()
	n.signal()
	return nil
}

func (n *Node) replayAvailableCompatibility() {
	n.mu.Lock()
	var ids []string
	for _, peer := range n.data.State.Peers {
		if peer.Online && peer.Transport != domain.TransportGoIM {
			ids = append(ids, peer.ID)
		}
	}
	n.mu.Unlock()
	for _, id := range ids {
		n.async(func() { n.replay(id) })
	}
}

// probeGoIMCompatibilityRoutes wakes the native Neiwangtong route of GoIM
// devices that are online over TLS and belong to an active native group, in
// case their UDP discovery broadcast was missed or power-throttled.
func (n *Node) probeGoIMCompatibilityRoutes(force bool) {
	n.mu.Lock()
	nwt := n.neiwangtong
	if nwt == nil || n.closing || n.data.State.Self.Presence == domain.PresenceInvisible {
		n.mu.Unlock()
		return
	}
	nativeMembers := make(map[string]bool)
	for _, group := range n.data.State.Groups {
		if group.Dissolved || group.Left {
			continue
		}
		if _, ok := n.data.NativeGroups[group.ID]; !ok && group.Transport != transportNWT {
			continue
		}
		for _, member := range group.Members {
			nativeMembers[member] = true
		}
	}
	if len(nativeMembers) == 0 {
		n.mu.Unlock()
		return
	}
	nwtPort := n.data.State.Settings.Neiwangtong.Port
	if nwtPort < 1 || nwtPort > 65535 {
		nwtPort = domain.NeiwangtongDiscoveryPort
	}
	if n.compatProbeAt == nil {
		n.compatProbeAt = make(map[string]time.Time)
	}
	now := time.Now()
	liveGoIMKeys := make(map[string]struct{})
	var targets []netip.AddrPort
	seen := make(map[netip.AddrPort]bool)
	for _, peer := range n.data.State.Peers {
		if peer.Transport != domain.TransportGoIM || !peer.Online || peer.Address == "" {
			continue
		}
		wire := keyIDFromNative(nativeIDForGoIM(peer.ID))
		if !nativeMembers[peer.ID] && !nativeMembers[wire] {
			continue
		}
		key := "goim-route:" + wire
		liveGoIMKeys[key] = struct{}{}
		if route, ok := n.compatPeers[compatibilityEndpoint{transportNWT, wire}]; ok && route.Online {
			continue
		}
		endpoint, err := netip.ParseAddrPort(peer.Address)
		if err != nil {
			continue
		}
		ip := endpoint.Addr().Unmap()
		if !ip.Is4() || ip.IsUnspecified() || ip.IsLoopback() {
			continue
		}
		if !force {
			if last, ok := n.compatProbeAt[key]; ok && now.Sub(last) < 15*time.Second {
				continue
			}
		}
		n.compatProbeAt[key] = now
		target := netip.AddrPortFrom(ip, uint16(nwtPort))
		if !seen[target] {
			seen[target] = true
			targets = append(targets, target)
		}
	}
	for key := range n.compatProbeAt {
		if strings.HasPrefix(key, "goim-route:") {
			if _, ok := liveGoIMKeys[key]; !ok {
				delete(n.compatProbeAt, key)
			}
		}
	}
	n.mu.Unlock()
	for _, target := range targets {
		nwt.ProbeDiscovery(target)
	}
}

func (n *Node) compatNwtFailure(err error) error {
	err = fmt.Errorf("内网通互通: %w", err)
	n.mu.Lock()
	n.neiwangtongStatus.Problem = err.Error()
	n.mu.Unlock()
	n.signal()
	return err
}

func (n *Node) hideUnusedDirectConversations() {
	s := &n.data.State
	used := make(map[string]bool, len(s.Conversations))
	for _, m := range s.Messages {
		used[m.ConversationID] = true
	}
	for _, f := range s.Files {
		used[f.ConversationID] = true
	}
	for _, t := range s.Transfers {
		used[t.ConversationID] = true
	}
	for i := range s.Conversations {
		c := &s.Conversations[i]
		if c.Kind == "direct" && !c.Opened && !used[c.ID] && c.Draft == "" && len(c.DraftParts) == 0 &&
			c.Preview == "" && !c.Pinned && !c.Muted && c.Unread == 0 {
			c.Hidden = true
		}
	}
}
