package core

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"goim/internal/domain"
	"goim/internal/netdiag"
)

// A saved link from a previous version. We retain confirmed links so already
// linked chats and transfers keep their IDs. Discovery never creates links.
type peerBridge struct {
	CanonicalID   string
	IPMSGID       string
	NeiwangtongID string
	Confirmed     bool
}

type compatibilityEndpoint struct {
	transport string
	id        string
}

func nativeIDForGoIM(id string) [16]byte {
	hash := sha256.Sum256([]byte(id))
	return [16]byte(hash[:16])
}

func keyIDFromNative(id [16]byte) string { return hex.EncodeToString(id[:]) }

func goIMPeerForNativeID(s *domain.State, nativeID string) string {
	if len(nativeID) != 32 {
		return ""
	}
	for _, peer := range s.Peers {
		if peer.Transport != domain.TransportGoIM || len(peer.PublicKey) != ed25519.PublicKeySize || keyID(peer.PublicKey) != peer.ID {
			continue
		}
		id := nativeIDForGoIM(peer.ID)
		if hex.EncodeToString(id[:]) == nativeID {
			return peer.ID
		}
	}
	return ""
}

func removeUnverifiedBridges(data *persisted) {
	for id, bridge := range data.PeerBridges {
		if bridge.Confirmed {
			for _, contactID := range []string{bridge.IPMSGID, bridge.NeiwangtongID} {
				if i := peerIndex(&data.State, contactID); i >= 0 && data.State.Peers[i].Transport != domain.TransportGoIM {
					preferNativeContact(data, &data.State.Peers[i], bridge)
				}
			}
			continue
		}
		delete(data.PeerBridges, id)
		// Previous builds could promote the IPMSG contact by rewriting its
		// transport. Restore that contact's wire identity; history stays put.
		if i := peerIndex(&data.State, bridge.IPMSGID); i >= 0 {
			peer := &data.State.Peers[i]
			if strings.HasPrefix(peer.ID, "ipmsg-") && peer.Transport == transportNWT {
				peer.Transport, peer.Address = legacyIPMSG, ""
				peer.ClientType = domain.ClientNeiwangtong
			}
		}
	}
}

func preferNativeContact(data *persisted, peer *domain.Peer, bridge peerBridge) {
	if peer.Transport != transportNWT {
		peer.Address = ""
	}
	peer.Transport, peer.ClientType = transportNWT, domain.ClientNeiwangtong
	peer.CompatibilityAliasOf = ""
	if peer.ID != bridge.CanonicalID {
		peer.CompatibilityAliasOf = bridge.CanonicalID
		migrateContactPreferences(data, peer.ID, bridge.CanonicalID)
	}
}

func bridgeFor(data *persisted, id string) (peerBridge, bool) {
	for _, bridge := range data.PeerBridges {
		if bridge.Confirmed && (id == bridge.IPMSGID || id == bridge.NeiwangtongID) {
			return bridge, true
		}
	}
	return peerBridge{}, false
}

func wireCompatibilityID(data *persisted, id, transport string) string {
	if bridge, ok := bridgeFor(data, id); ok {
		if transport == transportNWT {
			return bridge.NeiwangtongID
		}
		return bridge.IPMSGID
	}
	if i := peerIndex(&data.State, id); i >= 0 {
		peer := data.State.Peers[i]
		if peer.Transport == transport && (peer.CompatibilityAliasOf == "" || transport == transportNWT) {
			// A GoIM device's Neiwangtong alias keeps talking over its own wire
			// identity for native groups and legacy transfers.
			return id
		}
		if transport == transportNWT && peer.Transport == domain.TransportGoIM {
			// Native Neiwangtong groups still exchange traffic on the GoIM
			// device's derived wire identity even when direct chat uses TLS.
			return keyIDFromNative(nativeIDForGoIM(peer.ID))
		}
	}
	return ""
}

func transferWireID(data *persisted, transfer domain.Transfer) string {
	if transfer.RemotePeerID != "" {
		return transfer.RemotePeerID
	}
	return wireCompatibilityID(data, transfer.PeerID, transfer.LegacyTransport)
}

// Call under n.mu, or inside a durable mutation. An incoming event is tied to
// the sending adapter even when another adapter is preferred for new sends.
func (n *Node) compatibilitySenderLocked(transport, id string) domain.Peer {
	route, ok := n.compatPeers[compatibilityEndpoint{transport, id}]
	if !ok || !route.Online {
		return domain.Peer{}
	}
	canonical := id
	if bridge, ok := bridgeFor(&n.data, id); ok {
		canonical = bridge.CanonicalID
	} else if route.IsLegacyNeiwangtong() {
		return domain.Peer{}
	}
	peer := n.data.State.Peer(canonical)
	if peer.Transport == domain.TransportGoIM || peer.IsLegacyNeiwangtong() ||
		(peer.CompatibilityAliasOf != "" && n.data.State.Peer(peer.CompatibilityAliasOf).Transport == domain.TransportGoIM) {
		return domain.Peer{}
	}
	return peer
}

// observeGoIMCompatibilityRoute keeps the Neiwangtong wire route of a GoIM
// device without adding a duplicate compatibility contact. GoIM direct chats
// still use TLS, while native Neiwangtong groups use this route.
func (n *Node) observeGoIMCompatibilityRoute(value domain.Peer) {
	n.lockObserved()
	if n.closing {
		n.mu.Unlock()
		return
	}
	// Never accept a raw GoIM peer ID as a Neiwangtong wire route.
	if p, ok := n.data.State.LookupPeer(value.ID); ok && p.Transport == domain.TransportGoIM {
		n.mu.Unlock()
		return
	}
	key := compatibilityEndpoint{value.Transport, value.ID}
	previous, known := n.compatPeers[key]
	if known && previous.Online == value.Online && previous.Address == value.Address &&
		previous.Name == value.Name && sameCompatibilityProfile(&previous, &value) {
		n.mu.Unlock()
		return
	}
	n.rememberCompatibilityRouteLocked(value)
	cameOnline := value.Online && (!known || !previous.Online)
	canonical := goIMPeerForNativeID(&n.data.State, value.ID)
	n.mu.Unlock()
	if cameOnline {
		n.replayNativeGoIMRoute(canonical, value.ID)
	}
}

func (n *Node) replayNativeGoIMRoute(canonical, wireID string) {
	if canonical != "" {
		n.async(func() { n.replay(canonical) })
	}
	if wireID != "" && wireID != canonical {
		n.async(func() { n.replay(wireID) })
	}
}

const (
	compatSignalCoalesce = 120 * time.Millisecond
	compatSaveDebounce   = 2500 * time.Millisecond
	compatSaveMaxDelay   = 6 * time.Second
)

func (n *Node) peerIndexLocked(s *domain.State, id string) int {
	if s != &n.data.State {
		return peerIndex(s, id)
	}
	if n.peerIdx != nil {
		if idx, ok := n.peerIdx[id]; ok && idx >= 0 && idx < len(s.Peers) && s.Peers[idx].ID == id {
			return idx
		}
		if len(n.peerIdx) == len(s.Peers) {
			// Verify the map isn't stale after in-place slice rewrites by checking one slot;
			// if not found in a fresh map, the peer is genuinely absent.
			if len(s.Peers) == 0 || n.peerIdx[s.Peers[len(s.Peers)-1].ID] == len(s.Peers)-1 {
				return -1
			}
		}
	}
	if n.peerIdx == nil {
		n.peerIdx = make(map[string]int, len(s.Peers))
	} else {
		clear(n.peerIdx)
	}
	found := -1
	for i := range s.Peers {
		n.peerIdx[s.Peers[i].ID] = i
		if s.Peers[i].ID == id {
			found = i
		}
	}
	return found
}

// ContactGroup is local presentation state and may differ from the wire.
func sameCompatibilityProfile(a, b *domain.Peer) bool {
	return a.Presence == b.Presence && a.Name == b.Name && a.Address == b.Address && a.ClientType == b.ClientType &&
		a.Signature == b.Signature && a.Details == b.Details && a.Version == b.Version &&
		a.NudgeSupported == b.NudgeSupported && a.NativeDirectReceive == b.NativeDirectReceive
}

func (n *Node) observeCompatibilityPeer(value domain.Peer) {
	// The adapter tracks liveness on every packet. An unchanged announcement
	// does not change the contact or require another state update.
	n.lockObserved()
	if n.closing {
		n.mu.Unlock()
		return
	}
	previous, known := n.compatPeers[compatibilityEndpoint{value.Transport, value.ID}]
	if known && value.Transport == legacyIPMSG && previous.Online &&
		(!value.Online || previous.Address != value.Address || previous.ClientType != value.ClientType) {
		id := value.ID
		if bridge, ok := bridgeFor(&n.data, id); ok {
			id = bridge.CanonicalID
		}
		n.resetTypingPeerLocked(id)
	}
	sameProfile := known && previous.ContactGroup == value.ContactGroup && sameCompatibilityProfile(&previous, &value)
	if sameProfile && previous.Online == value.Online {
		n.mu.Unlock()
		return
	}
	s := &n.data.State
	i := n.peerIndexLocked(s, value.ID)
	if value.IsLegacyNeiwangtong() {
		if i < 0 || s.Peers[i].Transport == domain.TransportGoIM {
			n.mu.Unlock()
			return
		}
		saved := s.Peers[i]
		if saved.Transport == transportNWT || saved.IsLegacyNeiwangtong() && !saved.Online {
			n.rememberCompatibilityRouteLocked(value)
			n.mu.Unlock()
			return // only old transfers need this wire now; the contact did not change
		}
	}

	if value.Transport == transportNWT {
		if canonical := goIMPeerForNativeID(s, value.ID); canonical != "" {
			// This device already uses GoIM TLS for direct chat; keep its
			// native wire route for native groups without adding a duplicate contact.
			key := compatibilityEndpoint{value.Transport, value.ID}
			previousRoute, knownRoute := n.compatPeers[key]
			n.rememberCompatibilityRouteLocked(value)
			cameOnline := value.Online && (!knownRoute || !previousRoute.Online)
			n.mu.Unlock()
			if cameOnline {
				n.replayNativeGoIMRoute(canonical, value.ID)
			}
			return
		}
	}
	if i >= 0 && s.Peers[i].Transport == domain.TransportGoIM {
		n.mu.Unlock()
		return
	}
	// The version marker identifies the Neiwangtong 2425 announcement,
	// but does not prove it belongs to any particular native identity.
	// Keep it only for history and transfers already bound to that wire ID.
	if i < 0 && value.IsLegacyNeiwangtong() {
		n.mu.Unlock()
		return
	}

	// Never suppress a profile, grouping, link or deleted-contact change.
	_, bridged := bridgeFor(&n.data, value.ID)
	transient := sameProfile && !bridged && i >= 0 && s.Peers[i].Transport == value.Transport &&
		s.Peers[i].CompatibilityAliasOf == "" && n.data.ContactVisibility[value.ID] == "" && sameCompatibilityProfile(&s.Peers[i], &value)
	var group string
	if transient {
		group = s.Peers[i].ContactGroup
	}
	n.rememberCompatibilityRouteLocked(value)
	if i < 0 {
		value.ContactGroup = ""
		s.Peers = append(s.Peers, value)
		if n.peerIdx != nil {
			n.peerIdx[value.ID] = len(s.Peers) - 1
		}
	}
	linked := n.refreshCompatibilityContactLocked(&n.data, value.ID)
	var toReplay []string
	for _, id := range linked {
		if n.needsCompatReplayLocked(id) {
			toReplay = append(toReplay, id)
		}
	}
	n.data.State.Revision++
	if value.Transport == transportNWT {
		n.compatSyncLegacy = true
	}
	var signalNow, syncLegacyNow bool
	if transient && s.Peers[i].ContactGroup == group {
		n.diag.Count(netdiag.Volatile)
		signalNow, syncLegacyNow = n.scheduleCompatSignalLocked(time.Now())
	} else {
		signalNow, syncLegacyNow = n.scheduleCompatFlushLocked()
	}
	n.mu.Unlock()

	if syncLegacyNow {
		n.syncLegacyNativePeers()
	}
	if signalNow {
		n.signal()
	}
	for _, id := range toReplay {
		n.async(func() { n.replay(id) })
	}
}

func (n *Node) needsCompatReplayLocked(peerID string) bool {
	for _, delivery := range n.data.Outbox {
		if delivery.PeerID == peerID {
			return true
		}
	}
	for _, task := range n.data.State.Transfers {
		if task.PeerID == peerID && !terminalTransfer(task.Status) {
			return true
		}
	}
	for _, group := range n.data.State.Groups {
		if group.Transport == transportNWT && group.OwnerID == peerID && !group.Left && !group.Dissolved {
			return true
		}
	}
	for _, ng := range n.data.NativeGroups {
		if ng.Owner == peerID && !ng.SelfLeft {
			return true
		}
	}
	return false
}

// scheduleCompatFlushLocked coalesces high-frequency compatibility contact
// presence/avatar bursts so UDP reader loops never block on BoltDB fsync or
// flood the UI with hundreds of full snapshots per second.
func (n *Node) scheduleCompatFlushLocked() (signalNow, syncLegacyNow bool) {
	now := time.Now()
	n.compatDirty = true
	if n.compatDirtySince.IsZero() {
		n.compatDirtySince = now
	}
	remaining := compatSaveMaxDelay - now.Sub(n.compatDirtySince)
	if n.compatSaveTimer == nil {
		delay := compatSaveDebounce
		if remaining < delay {
			delay = max(remaining, time.Millisecond)
		}
		n.compatSaveTimer = time.AfterFunc(delay, func() {
			n.async(n.flushCompatSave)
		})
	} else if remaining > 0 {
		n.compatSaveTimer.Reset(min(compatSaveDebounce, remaining))
	}

	return n.scheduleCompatSignalLocked(now)
}

func (n *Node) scheduleCompatSignalLocked(now time.Time) (signalNow, syncLegacyNow bool) {
	if !n.compatSignalScheduled {
		if now.Sub(n.compatLastSignal) >= compatSignalCoalesce {
			n.compatLastSignal = now
			signalNow = true
			syncLegacyNow = n.compatSyncLegacy
			n.compatSyncLegacy = false
		} else {
			n.compatSignalScheduled = true
			delay := compatSignalCoalesce - now.Sub(n.compatLastSignal)
			if delay < time.Millisecond {
				delay = time.Millisecond
			}
			n.compatSignalTimer = time.AfterFunc(delay, func() {
				n.async(n.flushCompatSignal)
			})
		}
	}
	return signalNow, syncLegacyNow
}

func (n *Node) flushCompatSignal() {
	n.mu.Lock()
	if n.closing {
		n.compatSignalScheduled = false
		n.compatSignalTimer = nil
		n.mu.Unlock()
		return
	}
	n.compatSignalScheduled = false
	n.compatSignalTimer = nil
	n.compatLastSignal = time.Now()
	syncLegacy := n.compatSyncLegacy
	n.compatSyncLegacy = false
	n.mu.Unlock()

	if syncLegacy {
		n.syncLegacyNativePeers()
	}
	n.signal()
}

func (n *Node) flushCompatSave() {
	n.lockObserved()
	if n.closing || !n.compatDirty {
		n.compatSaveTimer = nil
		n.compatDirty = false
		n.compatDirtySince = time.Time{}
		n.mu.Unlock()
		return
	}
	err := n.saveObservedLocked()
	n.compatSaveTimer = nil
	if err == nil {
		n.compatDirty = false
		n.compatDirtySince = time.Time{}
	} else {
		n.data.State.Error = "保存失败: " + err.Error()
	}
	n.mu.Unlock()
	if err != nil {
		n.signal()
	}
}

func (n *Node) rememberCompatibilityRouteLocked(peer domain.Peer) {
	if n.compatPeers == nil {
		n.compatPeers = make(map[compatibilityEndpoint]domain.Peer)
	}
	n.compatPeers[compatibilityEndpoint{peer.Transport, peer.ID}] = peer
}

// Rebuild only the display profile and effective route. Chat IDs, messages and
// already issued transfer requests always retain their original identities.
func (n *Node) refreshCompatibilityContactLocked(data *persisted, id string) []string {
	s := &data.State
	ids := []string{id}
	bridge, linked := bridgeFor(data, id)
	if linked {
		ids = []string{bridge.IPMSGID, bridge.NeiwangtongID}
	}
	var replay []string
	for _, contactID := range ids {
		i := n.peerIndexLocked(s, contactID)
		if i < 0 || s.Peers[i].Transport == domain.TransportGoIM {
			continue
		}
		p := &s.Peers[i]
		if p.CompatibilityAliasOf != "" && !linked {
			continue // suppressed GoIM compatibility advertisement
		}
		if linked {
			preferNativeContact(data, p, bridge)
		}
		p.Online = false
		var wireID string
		if linked {
			if p.Transport == transportNWT {
				wireID = bridge.NeiwangtongID
			} else {
				wireID = bridge.IPMSGID
			}
		} else if p.CompatibilityAliasOf == "" {
			wireID = contactID
		}
		route := n.compatPeers[compatibilityEndpoint{p.Transport, wireID}]
		if p.IsLegacyNeiwangtong() || route.IsLegacyNeiwangtong() {
			p.ClientType = domain.ClientNeiwangtong
			continue
		}
		if !route.Online {
			continue
		}
		p.Online, p.Address, p.Presence, p.LastSeen = true, route.Address, route.Presence, time.Now()
		data.restoreDeletedContact(p.ID)
		p.Name, p.ClientType = route.Name, route.ClientType
		if p.Transport == transportNWT || p.Transport == legacyIPMSG {
			p.Signature, p.Details, p.Version = route.Signature, route.Details, route.Version
			p.NudgeSupported = route.NudgeSupported
			p.NativeDirectReceive = route.NativeDirectReceive
			applyAutoDepartmentGroup(data, p)
		}
		replay = append(replay, contactID)
	}
	return replay
}

func (n *Node) clearCompatibilityRoutesLocked(transport string) {
	for key := range n.compatPeers {
		if key.transport == transport {
			delete(n.compatPeers, key)
		}
	}
	for _, peer := range n.data.State.Peers {
		if peer.Transport != domain.TransportGoIM {
			n.refreshCompatibilityContactLocked(&n.data, peer.ID)
		}
	}
}
