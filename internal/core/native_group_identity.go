package core

import (
	"crypto/ed25519"
	"strings"

	"goim/internal/domain"
)

// canonicalNativeMember folds a native group roster wire ID back to the GoIM
// contact of the same device. GoIM devices appear in native rosters with
// sha256(GoIM ID)[:16]; keeping that wire as a separate Neiwangtong contact
// would make group members and message senders show up as offline duplicates.
func canonicalNativeMember(s *domain.State, memberID string) string {
	memberID = strings.ToLower(strings.TrimSpace(memberID))
	if memberID == "" {
		return memberID
	}
	if p, ok := s.LookupPeer(memberID); ok && p.ID != "" {
		if p.Transport == domain.TransportGoIM {
			return p.ID
		}
		if p.CompatibilityAliasOf != "" {
			if c, ok := s.LookupPeer(p.CompatibilityAliasOf); ok && c.ID != "" {
				return c.ID
			}
		}
	}
	if id := goIMPeerForNativeID(s, memberID); id != "" {
		return id
	}
	return memberID
}

// nativeGroupSenderLocked resolves the sender of a native Neiwangtong group
// event to its canonical contact (including GoIM devices that also participate
// in native Neiwangtong groups). It enforces an active online route in
// compatPeers so unobserved or offline wire IDs cannot spoof group traffic.
func (n *Node) nativeGroupSenderLocked(peerID string) domain.Peer {
	wire := strings.ToLower(strings.TrimSpace(peerID))
	if wire == "" {
		return domain.Peer{}
	}
	route, ok := n.compatPeers[compatibilityEndpoint{transportNWT, wire}]
	if !ok || !route.Online || route.IsLegacyNeiwangtong() {
		return domain.Peer{}
	}
	state := &n.data.State
	canonical := canonicalNativeMember(state, wire)
	if bridge, bridged := bridgeFor(&n.data, canonical); bridged {
		canonical = bridge.CanonicalID
	}
	if p, found := state.LookupPeer(canonical); found && p.ID != "" {
		if p.IsLegacyNeiwangtong() {
			return domain.Peer{}
		}
		p.Online = true
		if p.Address == "" {
			p.Address = route.Address
		}
		if p.Name == "" {
			p.Name = route.Name
		}
		return p
	}
	// A GoIM peer discovered on the native wire before its GoIM TLS handshake
	// finishes is intentionally kept out of s.Peers; synthesize its group
	// identity strictly from the verified online route.
	return domain.Peer{
		ID:         canonical,
		Name:       route.Name,
		Address:    route.Address,
		Presence:   route.Presence,
		Online:     true,
		ClientType: route.ClientType,
		Transport:  transportNWT,
	}
}

// migrateNativeGroupAliases rewrites stored native group owners, members,
// senders, pending invites, and native outbox entries from derived wire aliases
// to canonical GoIM contacts so conversations do not show offline duplicates
// after the GoIM TLS link is established.
func migrateNativeGroupAliases(data *persisted) {
	s := &data.State
	remap := make(map[string]string)
	for _, p := range s.Peers {
		if p.Transport == domain.TransportGoIM && len(p.PublicKey) == ed25519.PublicKeySize && keyID(p.PublicKey) == p.ID {
			remap[keyIDFromNative(nativeIDForGoIM(p.ID))] = p.ID
		}
	}
	for _, p := range s.Peers {
		if p.CompatibilityAliasOf != "" && p.ID != p.CompatibilityAliasOf {
			if c, ok := s.LookupPeer(p.CompatibilityAliasOf); ok && c.ID != "" {
				remap[p.ID] = c.ID
			}
		}
	}
	if len(remap) == 0 {
		return
	}
	nativeConvs := make(map[string]bool)
	for i := range s.Groups {
		g := &s.Groups[i]
		if g.Transport != transportNWT {
			continue
		}
		nativeConvs["group:"+g.ID] = true
		if c, ok := remap[g.OwnerID]; ok {
			g.OwnerID = c
		}
		members := make([]string, 0, len(g.Members))
		seen := make(map[string]bool, len(g.Members))
		for _, member := range g.Members {
			if c, ok := remap[member]; ok {
				member = c
			}
			if seen[member] {
				continue
			}
			seen[member] = true
			members = append(members, member)
		}
		g.Members = members
	}
	for i := range s.Messages {
		m := &s.Messages[i]
		if !nativeConvs[m.ConversationID] {
			continue
		}
		if c, ok := remap[m.SenderID]; ok {
			m.SenderID = c
		}
	}
	for i := range s.Invitations {
		inv := &s.Invitations[i]
		if _, isNative := data.NativeGroupInvites[inv.ID]; !isNative && !nativeConvs["group:"+inv.GroupID] {
			continue
		}
		if c, ok := remap[inv.FromID]; ok {
			inv.FromID = c
		}
	}
	for id, entry := range data.Outbox {
		gid := deliveryGroup(data, entry)
		if gid == "" || !nativeConvs["group:"+gid] {
			continue
		}
		if c, ok := remap[entry.PeerID]; ok {
			if entry.WireTransport == "" {
				entry.WireTransport = transportNWT
			}
			if entry.WirePeerID == "" {
				entry.WirePeerID = entry.PeerID
			}
			entry.PeerID = c
			data.Outbox[id] = entry
		}
	}
}
