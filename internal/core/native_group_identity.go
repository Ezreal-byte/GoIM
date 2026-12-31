package core

import (
	"crypto/ed25519"
	"net/netip"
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
// compatPeers, never accepts a raw GoIM peer ID as a Neiwangtong wire ID, and
// cross-checks the route's LAN IP against any active TLS connection for that
// GoIM peer.
func (n *Node) nativeGroupSenderLocked(peerID string) domain.Peer {
	wire := strings.ToLower(strings.TrimSpace(peerID))
	if wire == "" {
		return domain.Peer{}
	}
	state := &n.data.State
	// A GoIM peer's raw ID is broadcast in GoIM discovery and is never a valid
	// Neiwangtong wire ID (its derived wire ID is sha256(goimID)[:16]).
	if p, ok := state.LookupPeer(wire); ok && p.Transport == domain.TransportGoIM {
		return domain.Peer{}
	}
	route, ok := n.compatPeers[compatibilityEndpoint{transportNWT, wire}]
	if !ok || !route.Online || route.IsLegacyNeiwangtong() {
		return domain.Peer{}
	}
	canonical := wire
	if id := goIMPeerForNativeID(state, wire); id != "" {
		canonical = id
	} else if p, found := state.LookupPeer(wire); found && p.CompatibilityAliasOf != "" {
		if c, ok := state.LookupPeer(p.CompatibilityAliasOf); ok && c.ID != "" {
			canonical = c.ID
		}
	}
	if bridge, bridged := bridgeFor(&n.data, canonical); bridged {
		canonical = bridge.CanonicalID
	}
	if p, found := state.LookupPeer(canonical); found && p.ID != "" {
		if p.IsLegacyNeiwangtong() {
			return domain.Peer{}
		}
		if p.Transport == domain.TransportGoIM {
			if pc := n.connections[p.ID]; pc != nil && !nativeRouteMatchesTLSIP(route.Address, pc.peer.Address) {
				return domain.Peer{}
			}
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

func nativeRouteMatchesTLSIP(routeAddr, tlsAddr string) bool {
	ra, err1 := netip.ParseAddrPort(routeAddr)
	ta, err2 := netip.ParseAddrPort(tlsAddr)
	if err1 != nil || err2 != nil {
		return true
	}
	rip, tip := ra.Addr().Unmap(), ta.Addr().Unmap()
	if !rip.Is4() || !tip.Is4() || rip.IsLoopback() || tip.IsLoopback() {
		return true
	}
	return rip == tip
}

// migrateNativeGroupAliases rewrites stored native group owners, members,
// senders, transfers, files, message targets, collab metadata, nicknames,
// pending invites, and native outbox entries from derived wire aliases to
// canonical GoIM contacts so conversations do not show offline duplicates or
// lose in-flight transfer/recall state after the GoIM TLS link is established.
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
	nativeGroups := make(map[string]bool)
	nativeConvs := make(map[string]bool)
	for i := range s.Groups {
		g := &s.Groups[i]
		if g.Transport != transportNWT {
			continue
		}
		nativeGroups[g.ID] = true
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
	nativeMsgIDs := make(map[string]bool)
	for i := range s.Messages {
		m := &s.Messages[i]
		if !nativeConvs[m.ConversationID] {
			continue
		}
		nativeMsgIDs[m.ID] = true
		if c, ok := remap[m.SenderID]; ok {
			m.SenderID = c
		}
	}
	for i := range s.Files {
		f := &s.Files[i]
		if !nativeConvs[f.ConversationID] {
			continue
		}
		nativeMsgIDs[f.ID] = true
		if c, ok := remap[f.SenderID]; ok {
			f.SenderID = c
		}
	}
	for i := range s.Transfers {
		t := &s.Transfers[i]
		if !nativeConvs[t.ConversationID] {
			continue
		}
		if c, ok := remap[t.PeerID]; ok {
			if t.LegacyTransport == "" {
				t.LegacyTransport = transportNWT
			}
			if t.RemotePeerID == "" && t.LegacyTransport == transportNWT {
				t.RemotePeerID = t.PeerID
			}
			t.PeerID = c
		}
	}
	for msgID, targets := range data.MessageTargets {
		if !nativeMsgIDs[msgID] {
			continue
		}
		changed := false
		updated := make([]string, 0, len(targets))
		seen := make(map[string]bool, len(targets))
		for _, target := range targets {
			if c, ok := remap[target]; ok {
				target = c
				changed = true
			}
			if seen[target] {
				changed = true
				continue
			}
			seen[target] = true
			updated = append(updated, target)
		}
		if changed {
			data.MessageTargets[msgID] = updated
		}
	}
	for i := range s.GroupCollab {
		gc := &s.GroupCollab[i]
		if !nativeGroups[gc.GroupID] {
			continue
		}
		if gc.Announcement != nil {
			if c, ok := remap[gc.Announcement.UpdatedBy]; ok {
				gc.Announcement.UpdatedBy = c
			}
		}
		for j := range gc.Pins {
			if c, ok := remap[gc.Pins[j].SenderID]; ok {
				gc.Pins[j].SenderID = c
			}
		}
	}
	type nicknameKey struct{ groupID, peerID string }
	seenNicknames := make(map[nicknameKey]bool, len(s.GroupNicknames))
	dedupNicknames := make([]domain.GroupNickname, 0, len(s.GroupNicknames))
	for _, gn := range s.GroupNicknames {
		if nativeGroups[gn.GroupID] {
			if c, ok := remap[gn.PeerID]; ok {
				gn.PeerID = c
			}
		}
		key := nicknameKey{gn.GroupID, gn.PeerID}
		if seenNicknames[key] {
			continue
		}
		seenNicknames[key] = true
		dedupNicknames = append(dedupNicknames, gn)
	}
	s.GroupNicknames = dedupNicknames
	for i := range s.Invitations {
		inv := &s.Invitations[i]
		if _, isNative := data.NativeGroupInvites[inv.ID]; !isNative && !nativeGroups[inv.GroupID] {
			continue
		}
		if c, ok := remap[inv.FromID]; ok {
			inv.FromID = c
		}
	}
	for id, entry := range data.Outbox {
		gid := deliveryGroup(data, entry)
		if gid == "" {
			switch entry.Envelope.Type {
			case nativeGroupExitDelivery, nativeGroupDismissDelivery, nativeGroupKickDelivery,
				nativeGroupInviteReplyDelivery, nativeGroupQueryUserDelivery:
				if entry.Envelope.Target != "" {
					gid = nativeGroupID(entry.Envelope.Target)
				}
			}
		}
		if gid == "" || (!nativeGroups[gid] && data.NativeGroups[gid].WireID == "") {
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
