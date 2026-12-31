package core

import (
	"errors"
	"strings"
	"time"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

// Native rooms are separate from signed GoIM groups. An incoming roster can
// only come from the original client that owns that room.
type nativeGroup struct {
	WireID, Owner               string
	InfoVersion, MembersVersion uint64
	PhotoVersion                uint64 `json:",omitempty"`
	SelfLeft                    bool   `json:",omitempty"`
	KickedAtMembersVersion      uint64 `json:",omitempty"`
	// A 3000 can be accepted (and revoked) before its full roster arrives.
	InvitedAtMembersVersion uint64 `json:",omitempty"`
}

type nativeGroupInvite struct {
	GroupID       string                       `json:",omitempty"`
	WireID        string                       `json:",omitempty"`
	Owner         string                       `json:",omitempty"`
	Explicit      bool                         `json:",omitempty"`
	Info          *neiwangtong.GroupInviteInfo `json:",omitempty"`
	PendingRoster *neiwangtong.GroupRoster     `json:",omitempty"`
	Announcement  *pendingNativeAnnouncement   `json:",omitempty"`
}

type pendingNativeAnnouncement struct {
	Version uint64
	Content string
}

func (room nativeGroup) departed(g domain.Group) bool {
	return room.SelfLeft || room.KickedAtMembersVersion != 0 || g.Left
}

func (room nativeGroup) blocksRejoin(g domain.Group, version uint64) bool {
	return room.departed(g) && version <= max(room.MembersVersion, room.KickedAtMembersVersion, room.InvitedAtMembersVersion)
}

// Membership, group details and explicit announcement updates can arrive in
// different packets. Missing announcement fields do not advance their version.
func (inv *nativeGroupInvite) rememberInfo(info neiwangtong.GroupInviteInfo) {
	if (info.AnnouncementPresent || info.Announcement != "") &&
		(inv.Announcement == nil || info.InfoVersion > inv.Announcement.Version) {
		inv.Announcement = &pendingNativeAnnouncement{info.InfoVersion, info.Announcement}
	}
	if old := inv.Info; old != nil {
		members := max(old.MembersVersion, info.MembersVersion)
		if info.InfoVersion <= old.InfoVersion {
			info = *old
		}
		info.MembersVersion = members
	}
	inv.Info = &info
}

func (inv *nativeGroupInvite) collectInfo() {
	// Also hydrate invitations persisted before separate announcement tracking.
	if inv.Info != nil {
		inv.rememberInfo(*inv.Info)
	}
	if inv.PendingRoster != nil {
		inv.rememberInfo(inv.PendingRoster.InviteInfo())
	}
}

func (inv *nativeGroupInvite) merge(next nativeGroupInvite) {
	inv.collectInfo()
	if next.Info != nil {
		inv.rememberInfo(*next.Info)
	}
	if r := next.PendingRoster; r != nil {
		inv.rememberInfo(r.InviteInfo())
		if inv.PendingRoster == nil || r.MembersVersion >= inv.PendingRoster.MembersVersion {
			inv.PendingRoster = r
		}
	}
	inv.Explicit = inv.Explicit || next.Explicit
}

const (
	nativeGroupRosterDelivery      = "native_group_roster"
	nativeGroupPhotoDelivery       = "native_group_photo"
	nativeGroupInfoDelivery        = "native_group_info"
	nativeGroupExitDelivery        = "native_group_exit"
	nativeGroupDismissDelivery     = "native_group_dismiss"
	nativeGroupKickDelivery        = "native_group_kick"
	nativeGroupInviteReplyDelivery = "native_group_invite_reply"
	nativeGroupQueryUserDelivery   = "native_group_query_user"
)

func nativeGroupID(wireID string) string { return legacyStableID("nwt-group", wireID) }

func (n *Node) isNativeGroup(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.data.NativeGroups[id].WireID != ""
}

func (n *Node) createNativeGroup(s domain.State, name string, targets []string) error {
	wireID := newID()
	g := domain.Group{ID: nativeGroupID(wireID), Name: name, OwnerID: s.Self.ID, Transport: transportNWT,
		Members: append([]string{s.Self.ID}, targets...), Epoch: 2}
	room := nativeGroup{WireID: wireID, Owner: keyIDFromNative(nativeIDForGoIM(s.Self.ID)),
		InfoVersion: g.Epoch, MembersVersion: g.Epoch}
	return n.durable(func(p *persisted) []pending {
		if p.NativeGroups == nil {
			p.NativeGroups = make(map[string]nativeGroup)
		}
		p.NativeGroups[g.ID] = room
		installGroupState(&p.State, g)
		p.State.Notice = "内网通群聊已创建"
		return nativeInvitationDeliveries(g, g.Members)
	})
}

func nativeInvitationDeliveries(g domain.Group, added []string) []pending {
	out := nativeRosterDeliveries(g)
	for i := range out {
		if contains(added, out[i].PeerID) {
			out[i].Envelope.Status = "invite"
		}
	}
	return out
}

func nativeRosterDeliveries(group domain.Group) []pending {
	return nativeGroupDeliveries(group, nativeGroupRosterDelivery)
}

func nativeGroupDeliveries(group domain.Group, kind string) []pending {
	var out []pending
	for _, peer := range group.Members {
		if peer != group.OwnerID {
			out = append(out, pending{PeerID: peer, Envelope: envelope{Type: kind, Target: group.ID}})
		}
	}
	return out
}

func (n *Node) renameNativeGroup(g domain.Group, selfID, name string) error {
	if g.OwnerID != selfID {
		return errors.New("只有群主可以执行此操作")
	}
	if g.Name == name {
		return nil
	}
	return n.durable(func(p *persisted) []pending {
		room := p.NativeGroups[g.ID]
		room.InfoVersion++
		p.NativeGroups[g.ID] = room
		g.Name, g.Epoch = name, max(room.InfoVersion, room.MembersVersion)
		installGroupState(&p.State, g)
		return nativeRosterDeliveries(g)
	})
}

func (n *Node) addNativeGroupMembers(group domain.Group, state domain.State, ids []string) error {
	previousSize := len(group.Members)
	for _, id := range ids {
		if contains(group.Members, id) {
			continue
		}
		peer := state.Peer(id)
		if !peer.Online || peer.Transport != transportNWT || !peer.SupportsGroups() {
			return errors.New("请选择在线的内网通联系人")
		}
		group.Members = append(group.Members, id)
	}
	if len(group.Members) == previousSize {
		return errors.New("请选择尚未加入的联系人")
	}
	if len(group.Members) > 256 {
		return errors.New("群聊人数已达上限")
	}
	return n.durable(func(p *persisted) []pending {
		room := p.NativeGroups[group.ID]
		room.MembersVersion++
		p.NativeGroups[group.ID] = room
		group.Epoch = max(room.InfoVersion, room.MembersVersion)
		installGroupState(&p.State, group)
		return nativeInvitationDeliveries(group, group.Members[previousSize:])
	})
}

func (n *Node) nativeRosterForDelivery(groupID, recipient string) (neiwangtong.GroupRoster, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	state := &n.data.State
	room, group := n.data.NativeGroups[groupID], state.Group(groupID)
	if room.WireID == "" || group.OwnerID != state.Self.ID || group.Left || group.Dissolved || !contains(group.Members, recipient) {
		return neiwangtong.GroupRoster{}, errors.New("这个成员已无法收到内网通群名单")
	}
	announcement := ""
	if ann := state.GroupCollabFor(groupID).Announcement; ann != nil {
		announcement = ann.Content
	}
	roster := neiwangtong.GroupRoster{
		ID:                  room.WireID,
		Name:                group.Name,
		OwnerID:             room.Owner,
		Announcement:        announcement,
		AnnouncementPresent: true,
		InfoVersion:         room.InfoVersion,
		MembersVersion:      room.MembersVersion,
		PhotoMD5:            group.AvatarMD5,
		Members:             make([]neiwangtong.GroupMember, 0, len(group.Members)),
	}
	for _, id := range group.Members {
		if id == state.Self.ID {
			roster.Members = append(roster.Members, neiwangtong.GroupMember{ID: room.Owner, Name: state.Self.Name})
			continue
		}
		wire := wireCompatibilityID(&n.data, id, transportNWT)
		if wire == "" {
			return neiwangtong.GroupRoster{}, errors.New("内网通群成员的连接身份已变更")
		}
		roster.Members = append(roster.Members, neiwangtong.GroupMember{ID: wire, Name: state.Peer(id).Name})
	}
	return roster, nil
}

func (n *Node) receiveNeiwangtongGroupInvite(peerID string, info neiwangtong.GroupInviteInfo) {
	if info.OwnerID != peerID {
		return
	}
	var fetchPhotoOwner string
	err := n.durableFromReader(func(p *persisted) []pending {
		s := &p.State
		owner := n.nativeGroupSenderLocked(peerID)
		if owner.ID == "" {
			return nil
		}
		id := nativeGroupID(info.ID)
		current, known := p.NativeGroups[id]
		currentGroup := s.Group(id)
		if known && (current.Owner != peerID || currentGroup.Dissolved || current.blocksRejoin(currentGroup, info.MembersVersion)) {
			return nil
		}
		if known && currentGroup.ID != "" && !currentGroup.Left && !currentGroup.Dissolved &&
			!current.SelfLeft && contains(currentGroup.Members, s.Self.ID) {
			applyNativeGroupInfoLocked(p, id, owner.ID, info)
			return nil
		}
		meta := nativeGroupInvite{
			GroupID:  id,
			WireID:   info.ID,
			Owner:    peerID,
			Explicit: true,
			Info:     &info,
		}
		if s.Settings.AutoAcceptGroupInvites {
			meta = consumeNativeInviteLocked(p, meta)
			var out []pending
			out, fetchPhotoOwner = n.acceptNativeGroupInviteLocked(p, owner.ID, info.Name, meta)
			s.Notice = "已自动加入群聊"
			return out
		}
		upsertNativeGroupInviteLocked(p, owner.ID, id, info.Name, meta)
		return nil
	})
	if err == nil && fetchPhotoOwner != "" {
		n.fetchNativeGroupAvatar(fetchPhotoOwner, nativeGroupID(info.ID))
	}
}

func (n *Node) receiveNeiwangtongGroupInviteReply(peerID string, reply neiwangtong.GroupInviteReply) {
	id := nativeGroupID(reply.GroupID)
	_ = n.durableFromReader(func(p *persisted) []pending {
		s := &p.State
		room, group := p.NativeGroups[id], s.Group(id)
		sender := n.nativeGroupSenderLocked(peerID).ID
		if room.WireID == "" || group.ID == "" || group.OwnerID != s.Self.ID || group.Dissolved || sender == "" {
			return nil
		}
		if !contains(group.Members, sender) {
			return nil
		}
		if reply.Action == neiwangtong.GroupInviteAccept {
			return []pending{{PeerID: sender, Envelope: envelope{Type: nativeGroupRosterDelivery, Target: id}}}
		}
		if reply.Action == neiwangtong.GroupInviteDecline {
			group.Members = without(group.Members, sender)
			room.MembersVersion++
			p.NativeGroups[id] = room
			group.Epoch = max(room.InfoVersion, room.MembersVersion)
			installGroupState(s, group)
			return append(nativeRosterDeliveries(group), n.cancelInvalidGroup(p, group)...)
		}
		return nil
	})
}

func upsertNativeGroupInviteLocked(p *persisted, fromID, groupID, groupName string, meta nativeGroupInvite) {
	if p.NativeGroupInvites == nil {
		p.NativeGroupInvites = make(map[string]nativeGroupInvite)
	}
	for i := range p.State.Invitations {
		inv := &p.State.Invitations[i]
		if inv.Status != "pending" || inv.Kind != "join" || inv.GroupID != groupID {
			continue
		}
		existing, ok := p.NativeGroupInvites[inv.ID]
		if !ok || existing.Owner != meta.Owner {
			continue
		}
		existing.merge(meta)
		if existing.Info != nil && existing.Info.Name != "" {
			inv.GroupName = existing.Info.Name
		}
		p.NativeGroupInvites[inv.ID] = existing
		return
	}
	inv := domain.Invitation{
		ID:        newID(),
		GroupID:   groupID,
		GroupName: groupName,
		FromID:    fromID,
		Kind:      "join",
		Status:    "pending",
		CreatedAt: time.Now(),
	}
	p.State.Invitations = append(p.State.Invitations, inv)
	p.NativeGroupInvites[inv.ID] = meta
}

func consumeNativeInviteLocked(p *persisted, incoming nativeGroupInvite) nativeGroupInvite {
	for i := range p.State.Invitations {
		inv := &p.State.Invitations[i]
		if inv.Status != "pending" || inv.GroupID != incoming.GroupID {
			continue
		}
		if meta, ok := p.NativeGroupInvites[inv.ID]; ok && meta.Owner == incoming.Owner {
			meta.merge(incoming)
			incoming = meta
			inv.Status = "expired"
			delete(p.NativeGroupInvites, inv.ID)
		}
	}
	return incoming
}

func (n *Node) answerNativeGroupInvite(inv domain.Invitation, accept bool) (bool, error) {
	n.mu.Lock()
	meta, ok := n.data.NativeGroupInvites[inv.ID]
	n.mu.Unlock()
	if !ok {
		return false, nil
	}
	var fetchPhotoOwner string
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		current, exists := p.NativeGroupInvites[inv.ID]
		if !exists {
			return nil
		}
		status := "rejected"
		if accept {
			status = "accepted"
		}
		for i := range s.Invitations {
			if s.Invitations[i].ID == inv.ID {
				s.Invitations[i].Status = status
			}
		}
		delete(p.NativeGroupInvites, inv.ID)
		if p.NativeGroups == nil {
			p.NativeGroups = make(map[string]nativeGroup)
		}
		if accept {
			var out []pending
			out, fetchPhotoOwner = n.acceptNativeGroupInviteLocked(p, inv.FromID, inv.GroupName, current)
			return out
		}
		// Record the highest membership version seen before declining, even
		// for an unversioned 3000 or a newer 3003 received while pending.
		room := p.NativeGroups[current.GroupID]
		room.WireID, room.Owner, room.SelfLeft = current.WireID, current.Owner, true
		if current.Info != nil {
			room.MembersVersion = max(room.MembersVersion, current.Info.MembersVersion)
		}
		if current.PendingRoster != nil {
			room.MembersVersion = max(room.MembersVersion, current.PendingRoster.MembersVersion)
		}
		p.NativeGroups[current.GroupID] = room
		if current.Explicit {
			return []pending{{
				PeerID: inv.FromID, WireTransport: transportNWT, WirePeerID: current.Owner,
				Envelope: envelope{Type: nativeGroupInviteReplyDelivery, Target: current.WireID, Status: "rejected"},
			}}
		}
		return []pending{{
			PeerID: inv.FromID, WireTransport: transportNWT, WirePeerID: current.Owner,
			Envelope: envelope{Type: nativeGroupExitDelivery, Target: current.WireID},
		}}
	})
	if err == nil && fetchPhotoOwner != "" {
		n.fetchNativeGroupAvatar(fetchPhotoOwner, meta.GroupID)
	}
	return true, err
}

func (n *Node) acceptNativeGroupInviteLocked(p *persisted, fromID, groupName string, current nativeGroupInvite) ([]pending, string) {
	s := &p.State
	if p.NativeGroups == nil {
		p.NativeGroups = make(map[string]nativeGroup)
	}
	current.collectInfo()
	applyInviteInfo := func() {
		if current.Info != nil {
			applyNativeGroupInfoLocked(p, current.GroupID, fromID, *current.Info)
		}
		if ann := current.Announcement; ann != nil {
			applyNativeGroupAnnouncementLocked(s, current.GroupID, fromID, ann.Content, ann.Version, true)
		}
	}
	if current.PendingRoster != nil {
		out := n.applyNativeGroupRosterLocked(p, current.Owner, *current.PendingRoster, true)
		applyInviteInfo()
		if current.Explicit {
			out = append(out, pending{
				PeerID: fromID, WireTransport: transportNWT, WirePeerID: current.Owner,
				Envelope: envelope{Type: nativeGroupInviteReplyDelivery, Target: current.WireID, Status: "accepted"},
			})
		}
		return out, current.Owner
	}
	// Explicit 3000 invitation without a cached 3003 roster yet: install an
	// active group placeholder so the ensuing 3007/3003 roster applies directly.
	existing := p.NativeGroups[current.GroupID]
	existing.WireID = current.WireID
	existing.Owner = current.Owner
	existing.SelfLeft = false
	existing.KickedAtMembersVersion = 0
	if current.Info != nil {
		existing.InvitedAtMembersVersion = current.Info.MembersVersion
		groupName = current.Info.Name
	}
	p.NativeGroups[current.GroupID] = existing
	if peerIndex(s, fromID) < 0 {
		name := "内网通联系人"
		if route := n.compatPeers[compatibilityEndpoint{transportNWT, current.Owner}]; route.Name != "" {
			name = route.Name
		}
		s.Peers = append(s.Peers, domain.Peer{ID: fromID, Name: name,
			Transport: transportNWT, ClientType: domain.ClientNeiwangtong})
	}
	if idx := groupIndex(s, current.GroupID); idx < 0 {
		g := domain.Group{
			ID: current.GroupID, Name: groupName, OwnerID: fromID,
			Transport: transportNWT, Members: []string{fromID, s.Self.ID},
		}
		s.Groups = append(s.Groups, g)
		ensureGroup(s, g)
	} else {
		g := s.Groups[idx]
		g.Left = false
		g.Dissolved = false
		if !contains(g.Members, s.Self.ID) {
			g.Members = append(g.Members, s.Self.ID)
		}
		s.Groups[idx] = g
		ensureGroup(s, g)
	}
	applyInviteInfo()
	return []pending{
		{PeerID: fromID, WireTransport: transportNWT, WirePeerID: current.Owner,
			Envelope: envelope{Type: nativeGroupInviteReplyDelivery, Target: current.WireID, Status: "accepted"}},
		{PeerID: fromID, WireTransport: transportNWT, WirePeerID: current.Owner,
			Envelope: envelope{Type: nativeGroupQueryUserDelivery, Target: current.WireID}},
	}, ""
}

func (n *Node) receiveNeiwangtongGroupRoster(peerID string, roster neiwangtong.GroupRoster) {
	n.handleNativeGroupRoster(peerID, roster, false)
}

func (n *Node) handleNativeGroupRoster(peerID string, roster neiwangtong.GroupRoster, fromSync bool) {
	if roster.OwnerID != peerID {
		return
	}
	var shouldFetchAvatar bool
	err := n.durableFromReader(func(p *persisted) []pending {
		s := &p.State
		owner := n.nativeGroupSenderLocked(peerID)
		if owner.ID == "" {
			return nil
		}
		id := nativeGroupID(roster.ID)
		current, known := p.NativeGroups[id]
		currentGroup := s.Group(id)
		if known && (currentGroup.Dissolved || current.Owner != peerID) {
			return nil
		}
		// Metadata and membership advance independently. A delayed roster
		// must not revert a newer name, undo a departure, or recreate a declined group.
		if known && (current.blocksRejoin(currentGroup, roster.MembersVersion) || fromSync && current.departed(currentGroup)) {
			return nil
		}
		if known && (roster.MembersVersion < max(current.MembersVersion, current.InvitedAtMembersVersion) ||
			!fromSync && roster.MembersVersion == current.MembersVersion && roster.InfoVersion <= current.InfoVersion) {
			applyNativeGroupInfoLocked(p, id, owner.ID, roster.InviteInfo())
			return nil
		}
		self := keyIDFromNative(nativeIDForGoIM(s.Self.ID))
		found := false
		for _, member := range roster.Members {
			found = found || member.ID == self
		}
		if !found && !known {
			consumeNativeInviteLocked(p, nativeGroupInvite{GroupID: id, Owner: peerID})
			return nil // an unrelated group's announcement must not create a conversation
		}
		// Require user confirmation before joining any new native group, or re-joining
		// one that the user previously left/declined/was removed from when re-added at a
		// strictly newer MembersVersion.
		reinvitedAfterLeave := known && current.departed(currentGroup) && found
		if !fromSync && ((!known && found) || reinvitedAfterLeave) {
			rosterCopy := roster
			meta := nativeGroupInvite{
				GroupID:       id,
				WireID:        roster.ID,
				Owner:         peerID,
				Explicit:      false,
				PendingRoster: &rosterCopy,
			}
			if s.Settings.AutoAcceptGroupInvites {
				meta = consumeNativeInviteLocked(p, meta)
				out, photoOwner := n.acceptNativeGroupInviteLocked(p, owner.ID, roster.Name, meta)
				shouldFetchAvatar = photoOwner != ""
				s.Notice = "已自动加入群聊"
				return out
			}
			upsertNativeGroupInviteLocked(p, owner.ID, id, roster.Name, meta)
			return nil
		}
		if !known {
			return nil
		}
		shouldFetchAvatar = true
		return n.applyNativeGroupRosterLocked(p, peerID, roster, fromSync)
	})
	if err == nil && shouldFetchAvatar {
		n.fetchNativeGroupAvatar(peerID, nativeGroupID(roster.ID))
	}
}

func (n *Node) applyNativeGroupRosterLocked(p *persisted, peerID string, roster neiwangtong.GroupRoster, acceptSelf bool) []pending {
	s := &p.State
	owner := n.nativeGroupSenderLocked(peerID)
	if owner.ID == "" {
		return nil
	}
	id := nativeGroupID(roster.ID)
	current := p.NativeGroups[id]
	self := keyIDFromNative(nativeIDForGoIM(s.Self.ID))
	found := false
	for _, member := range roster.Members {
		found = found || member.ID == self
	}
	i := groupIndex(s, id)
	currentGroup := s.Group(id)
	if i >= 0 && roster.InfoVersion <= current.InfoVersion {
		if roster.InfoVersion < current.InfoVersion {
			roster.Announcement, roster.AnnouncementPresent = "", false
			roster.PhotoMD5 = currentGroup.AvatarMD5
		}
		roster.InfoVersion, roster.Name = current.InfoVersion, currentGroup.Name
	}
	members := make([]string, 0, len(roster.Members))
	for _, member := range roster.Members {
		if member.ID == self {
			members = append(members, s.Self.ID)
			continue
		}
		memberID := canonicalNativeMember(s, member.ID)
		if bridge, ok := bridgeFor(p, memberID); ok {
			memberID = bridge.CanonicalID
		}
		if peerIndex(s, memberID) < 0 {
			name := member.Name
			if name == "" {
				name = "内网通联系人"
			}
			s.Peers = append(s.Peers, domain.Peer{ID: memberID, Name: name,
				Transport: transportNWT, ClientType: domain.ClientNeiwangtong})
		}
		if !contains(members, memberID) {
			members = append(members, memberID)
		}
	}
	if p.NativeGroups == nil {
		p.NativeGroups = make(map[string]nativeGroup)
	}
	kickedAt := current.KickedAtMembersVersion
	selfLeft := current.SelfLeft
	if acceptSelf && found {
		selfLeft = false
		kickedAt = 0
	} else if roster.MembersVersion > kickedAt {
		kickedAt = 0
	}
	notMember := !found || selfLeft || kickedAt != 0
	room := nativeGroup{WireID: roster.ID, Owner: roster.OwnerID,
		InfoVersion: roster.InfoVersion, MembersVersion: roster.MembersVersion,
		SelfLeft: selfLeft && found, KickedAtMembersVersion: kickedAt}
	photo := roster.PhotoMD5
	room.PhotoVersion = max(current.PhotoVersion, roster.InfoVersion)
	if current.PhotoVersion != 0 && current.PhotoVersion >= roster.InfoVersion {
		photo = currentGroup.AvatarMD5
	}
	p.NativeGroups[id] = room
	if notMember {
		members = without(members, s.Self.ID)
	}
	avatarHash, avatarPath := "", ""
	if photo != "" && photo == currentGroup.AvatarMD5 {
		avatarHash, avatarPath = currentGroup.AvatarHash, currentGroup.Avatar
	}
	g := domain.Group{ID: id, Name: roster.Name, OwnerID: owner.ID, Transport: transportNWT, Members: members,
		Epoch: max(roster.InfoVersion, roster.MembersVersion), Left: notMember,
		AvatarHash: avatarHash, AvatarMD5: photo, Avatar: avatarPath}
	if i < 0 {
		s.Groups = append(s.Groups, g)
	} else {
		s.Groups[i] = g
	}
	applyNativeGroupAnnouncementLocked(s, id, owner.ID, roster.Announcement, roster.InfoVersion, roster.AnnouncementPresent)
	ensureGroup(s, g)
	return n.cancelInvalidGroup(p, g)
}

func (n *Node) receiveNeiwangtongGroupInfo(peerID string, info neiwangtong.GroupInviteInfo) {
	if info.OwnerID != peerID || info.InfoVersion == 0 {
		return
	}
	id := nativeGroupID(info.ID)
	_ = n.durableFromReader(func(p *persisted) []pending {
		owner := n.nativeGroupSenderLocked(peerID)
		if owner.ID == "" {
			return nil
		}
		for _, pending := range p.NativeGroupInvites {
			if pending.GroupID == id && pending.Owner == peerID {
				upsertNativeGroupInviteLocked(p, owner.ID, id, info.Name, nativeGroupInvite{GroupID: id, Owner: peerID, Info: &info})
				return nil
			}
		}
		applyNativeGroupInfoLocked(p, id, owner.ID, info)
		return nil
	})
}

func applyNativeGroupInfoLocked(p *persisted, id, ownerID string, info neiwangtong.GroupInviteInfo) {
	s := &p.State
	room, known := p.NativeGroups[id]
	idx := groupIndex(s, id)
	if !known || idx < 0 || ownerID == "" || room.Owner != info.OwnerID || s.Groups[idx].Dissolved || s.Groups[idx].Left || info.InfoVersion < room.InfoVersion {
		return
	}
	if info.InfoVersion > room.InfoVersion {
		room.InfoVersion = info.InfoVersion
		p.NativeGroups[id] = room
		if info.Name != "" {
			s.Groups[idx].Name = info.Name
		}
		s.Groups[idx].Epoch = max(room.InfoVersion, room.MembersVersion)
		ensureGroup(s, s.Groups[idx])
	}
	applyNativeGroupAnnouncementLocked(s, id, ownerID, info.Announcement, info.InfoVersion, info.AnnouncementPresent)
}

func (n *Node) receiveNeiwangtongGroupQuery(service *neiwangtong.Service, peerID string, kind uint32, wireGroupID string) {
	if service == nil {
		return
	}
	replyKind := neiwangtong.CmdGroupReqUserRsp
	if kind == neiwangtong.CmdGroupReqInfo {
		replyKind = neiwangtong.CmdGroupReqInfoRsp
	}
	id := nativeGroupID(wireGroupID)
	n.mu.Lock()
	if n.closing {
		n.mu.Unlock()
		return
	}
	state := &n.data.State
	room, known := n.data.NativeGroups[id]
	group := state.Group(id)
	sender := n.nativeGroupSenderLocked(peerID).ID
	selfWire := keyIDFromNative(nativeIDForGoIM(state.Self.ID))
	var reply neiwangtong.GroupQueryReply
	var shouldReply bool
	switch {
	case !known || group.ID == "":
		// Not authoritative: only the group owner answers queries. Replying
		// NOT_FOUND here would risk dissolving groups a peer has not synced yet.
	case group.Dissolved:
		if room.Owner == selfWire {
			reply = neiwangtong.GroupQueryReply{Kind: replyKind, Ret: neiwangtong.GroupQueryNotFound, GroupID: wireGroupID}
			shouldReply = true
		}
	case group.OwnerID != state.Self.ID:
		// Only the group owner authoritatively answers 3004/3006 queries.
	case sender == "":
		// Ignore queries from unobserved or offline wire routes instead of
		// replying NOT_MEMBER and causing a valid peer to mark itself kicked.
	case !contains(group.Members, sender):
		reply = neiwangtong.GroupQueryReply{Kind: replyKind, Ret: neiwangtong.GroupQueryNotMember, GroupID: wireGroupID}
		shouldReply = true
	default:
		announcement := ""
		if ann := state.GroupCollabFor(group.ID).Announcement; ann != nil {
			announcement = ann.Content
		}
		roster := neiwangtong.GroupRoster{
			ID:                  room.WireID,
			Name:                group.Name,
			OwnerID:             room.Owner,
			Announcement:        announcement,
			AnnouncementPresent: true,
			InfoVersion:         room.InfoVersion,
			MembersVersion:      room.MembersVersion,
			PhotoMD5:            group.AvatarMD5,
		}
		info := roster.InviteInfo()
		reply = neiwangtong.GroupQueryReply{Kind: replyKind, Ret: neiwangtong.GroupQueryOK, GroupID: room.WireID, Info: &info}
		if replyKind == neiwangtong.CmdGroupReqUserRsp {
			roster.Members = make([]neiwangtong.GroupMember, 0, len(group.Members))
			valid := true
			for _, memberID := range group.Members {
				if memberID == state.Self.ID {
					roster.Members = append(roster.Members, neiwangtong.GroupMember{ID: room.Owner, Name: state.Self.Name})
					continue
				}
				wire := wireCompatibilityID(&n.data, memberID, transportNWT)
				if wire == "" {
					valid = false
					break
				}
				roster.Members = append(roster.Members, neiwangtong.GroupMember{ID: wire, Name: state.Peer(memberID).Name})
			}
			if valid {
				reply.Roster = &roster
				shouldReply = true
			}
		} else {
			shouldReply = true
		}
	}
	n.mu.Unlock()
	if shouldReply {
		go func() { _ = service.SendGroupQueryReply(peerID, reply) }()
	}
}

func (n *Node) receiveNeiwangtongGroupQueryReply(peerID string, reply neiwangtong.GroupQueryReply) {
	switch reply.Ret {
	case neiwangtong.GroupQueryNotFound:
		n.receiveNeiwangtongGroupDeparture(peerID, reply.GroupID, neiwangtong.CmdGroupDismiss)
	case neiwangtong.GroupQueryNotMember:
		n.receiveNeiwangtongGroupDeparture(peerID, reply.GroupID, neiwangtong.CmdGroupKick)
	case neiwangtong.GroupQueryOK:
		if reply.Roster != nil && reply.Roster.ID == reply.GroupID {
			n.handleNativeGroupRoster(peerID, *reply.Roster, true)
			return
		}
		if reply.Info != nil && reply.Info.ID == reply.GroupID {
			n.receiveNeiwangtongGroupInfo(peerID, *reply.Info)
		}
	}
}

func (n *Node) syncNativeGroupsWithOwner(service *neiwangtong.Service, peer, wire string) {
	now := time.Now()
	n.mu.Lock()
	if n.nativeGroupSyncAt == nil {
		n.nativeGroupSyncAt = make(map[string]time.Time)
	}
	var wireGroupIDs []string
	state := &n.data.State
	for _, group := range state.Groups {
		if group.Transport != transportNWT || group.OwnerID != peer || group.Left || group.Dissolved ||
			!contains(group.Members, state.Self.ID) {
			continue
		}
		room := n.data.NativeGroups[group.ID]
		if room.WireID == "" || room.Owner != wire {
			continue
		}
		if last := n.nativeGroupSyncAt[group.ID]; !last.IsZero() && now.Sub(last) < 10*time.Second {
			continue
		}
		n.nativeGroupSyncAt[group.ID] = now
		wireGroupIDs = append(wireGroupIDs, room.WireID)
	}
	n.mu.Unlock()
	for _, wireID := range wireGroupIDs {
		groupWireID := wireID
		go func() {
			_ = service.SendGroupQuery(wire, neiwangtong.CmdGroupReqUser, groupWireID)
		}()
	}
}

// nativeGroupRosterRefresh throttles periodic roster pulls from stock owners.
// Roster queries are only needed to recover from missed pushes; polling the
// owner too often is heavy on stock clients.
const nativeGroupRosterRefresh = 5 * time.Minute

// syncNativeGroupRosters gently polls the owner of each joined native group
// for roster updates so members that missed a push catch up without hammering
// stock Neiwangtong clients.
func (n *Node) syncNativeGroupRosters(service *neiwangtong.Service) {
	if service == nil {
		return
	}
	now := time.Now()
	type rosterQuery struct{ wire, groupWire string }
	n.mu.Lock()
	if n.closing || n.neiwangtong != service || n.data.State.Self.Presence == domain.PresenceInvisible {
		n.mu.Unlock()
		return
	}
	if n.nativeGroupSyncAt == nil {
		n.nativeGroupSyncAt = make(map[string]time.Time)
	}
	state := &n.data.State
	activeGroups := make(map[string]struct{})
	var jobs []rosterQuery
	for i := range state.Groups {
		group := &state.Groups[i]
		if group.Transport != transportNWT || group.Left || group.Dissolved || !contains(group.Members, state.Self.ID) {
			continue
		}
		activeGroups[group.ID] = struct{}{}
		room := n.data.NativeGroups[group.ID]
		if room.WireID == "" || room.Owner == "" || group.OwnerID == "" || group.OwnerID == state.Self.ID {
			continue
		}
		wire := wireCompatibilityID(&n.data, group.OwnerID, transportNWT)
		if wire == "" || wire != room.Owner {
			continue
		}
		if route := n.compatPeers[compatibilityEndpoint{transportNWT, wire}]; !route.Online {
			continue
		}
		if last := n.nativeGroupSyncAt[group.ID]; !last.IsZero() && now.Sub(last) < nativeGroupRosterRefresh {
			continue
		}
		n.nativeGroupSyncAt[group.ID] = now
		jobs = append(jobs, rosterQuery{wire: wire, groupWire: room.WireID})
	}
	for gid := range n.nativeGroupSyncAt {
		if _, ok := activeGroups[gid]; !ok {
			delete(n.nativeGroupSyncAt, gid)
		}
	}
	n.mu.Unlock()
	for _, job := range jobs {
		query := job
		n.async(func() {
			_ = service.SendGroupQuery(query.wire, neiwangtong.CmdGroupReqUser, query.groupWire)
		})
	}
}

func (n *Node) departNativeGroup(groupID string, dismiss bool) error {
	var rejected error
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		room, group := p.NativeGroups[groupID], s.Group(groupID)
		index := groupIndex(s, groupID)
		if index < 0 || room.WireID == "" || group.Left || group.Dissolved || !contains(group.Members, s.Self.ID) {
			rejected = errors.New("群聊已不可用")
			return nil
		}
		if dismiss && group.OwnerID != s.Self.ID {
			rejected = errors.New("只有群主可以执行此操作")
			return nil
		}
		if !dismiss && group.OwnerID == s.Self.ID {
			rejected = errors.New("群主需先转让群主或解散群聊")
			return nil
		}
		kind := nativeGroupExitDelivery
		if dismiss {
			group.Dissolved = true
			kind = nativeGroupDismissDelivery
		} else {
			room.SelfLeft = true
			p.NativeGroups[groupID] = room
			group.Left, group.Members = true, without(group.Members, s.Self.ID)
		}
		s.Groups[index] = group
		out := n.cancelInvalidGroup(p, group)
		for _, peer := range group.Members {
			if peer == s.Self.ID {
				continue
			}
			out = append(out, pending{PeerID: peer, WireTransport: transportNWT, WirePeerID: wireCompatibilityID(p, peer, transportNWT),
				Envelope: envelope{Type: kind, Target: room.WireID}})
		}
		return out
	})
	return errors.Join(err, rejected)
}

func (n *Node) removeNativeGroupMember(groupID, peer string) error {
	var rejected error
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		room, group := p.NativeGroups[groupID], s.Group(groupID)
		if room.WireID == "" || group.Left || group.Dissolved || group.OwnerID != s.Self.ID {
			rejected = errors.New("只有群主可以执行此操作")
			return nil
		}
		if peer == s.Self.ID || !contains(group.Members, peer) {
			rejected = errors.New("请选择要移出群聊的成员")
			return nil
		}
		group.Members = without(group.Members, peer)
		room.MembersVersion++
		p.NativeGroups[groupID] = room
		group.Epoch = max(room.InfoVersion, room.MembersVersion)
		installGroupState(s, group)
		out := n.cancelInvalidGroup(p, group)
		out = append(out, pending{PeerID: peer, WireTransport: transportNWT, WirePeerID: wireCompatibilityID(p, peer, transportNWT),
			Envelope: envelope{Type: nativeGroupKickDelivery, Target: room.WireID}})
		return append(out, nativeRosterDeliveries(group)...)
	})
	return errors.Join(err, rejected)
}

func (n *Node) receiveNeiwangtongGroupDeparture(peerID, wireGroupID string, kind uint32) {
	id := nativeGroupID(wireGroupID)
	_ = n.durableFromReader(func(p *persisted) []pending {
		s := &p.State
		room, group := p.NativeGroups[id], s.Group(id)
		sender := n.nativeGroupSenderLocked(peerID).ID
		index := groupIndex(s, id)
		if index < 0 || room.WireID == "" || group.Left || group.Dissolved || sender == "" || !contains(group.Members, sender) {
			return nil
		}
		switch kind {
		case neiwangtong.CmdGroupDismiss, neiwangtong.CmdGroupKick:
			if room.Owner != peerID || sender != group.OwnerID {
				return nil
			}
			if kind == neiwangtong.CmdGroupDismiss {
				group.Dissolved = true
			} else {
				group.Left, group.Members = true, without(group.Members, s.Self.ID)
				room.KickedAtMembersVersion = room.MembersVersion
				p.NativeGroups[id] = room
			}
			s.Groups[index] = group
			return n.cancelInvalidGroup(p, group)
		case neiwangtong.CmdGroupExit:
			if sender == group.OwnerID {
				return nil
			}
		default:
			return nil
		}
		group.Members = without(group.Members, sender)
		var out []pending
		if group.OwnerID == s.Self.ID {
			room.MembersVersion++
			p.NativeGroups[id] = room
			group.Epoch = max(room.InfoVersion, room.MembersVersion)
			out = nativeRosterDeliveries(group)
		}
		installGroupState(s, group)
		return append(out, n.cancelInvalidGroup(p, group)...)
	})
}

func (n *Node) receiveNeiwangtongGroupText(peerID string, event neiwangtong.GroupMessage) error {
	message := event.Message
	if len(message.Parts) == 0 && message.RecallID == "" || !validNativeChatParts(message) {
		return errors.New("invalid native group message")
	}
	id := nativeGroupID(event.GroupID)
	var accepted bool
	var downloads, cancelled []string
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		room := s.Group(id)
		sender := n.nativeGroupSenderLocked(peerID)
		if p.NativeGroups[id].WireID == "" || room.Left || room.Dissolved || !contains(room.Members, s.Self.ID) ||
			sender.ID == "" || !contains(room.Members, sender.ID) && !contains(room.Members, peerID) {
			return nil
		}
		accepted = true
		now := time.Now()
		downloads, cancelled = applyNativeChat(p, nativeChatTarget{
			conversation: "group:" + id, sender: sender.ID, wirePeer: peerID, group: id,
		}, message, now, now)
		return nil
	})
	if err == nil && !accepted {
		err = errors.New("sender is not a member of the native group")
	}
	if err == nil {
		n.cancelRecalledTransfers(cancelled)
		for _, id := range downloads {
			n.startReceive(id, "")
		}
	}
	return err
}

func (n *Node) activeNativeGroup(id, recipient string) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	room := n.data.NativeGroups[id]
	state := &n.data.State
	group := state.Group(id)
	if room.WireID == "" || group.Left || group.Dissolved || !contains(group.Members, state.Self.ID) ||
		!contains(group.Members, recipient) {
		return "", errors.New("该联系人不在此内网通群中")
	}
	return room.WireID, nil
}

func (n *Node) canServeNativeGroupFile(wirePeer, wireGroup string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	id := nativeGroupID(wireGroup)
	sender := n.nativeGroupSenderLocked(wirePeer).ID
	group := n.data.State.Group(id)
	return !n.closing && n.data.NativeGroups[id].WireID == wireGroup && !group.Left && !group.Dissolved &&
		sender != "" && contains(group.Members, sender) && contains(group.Members, n.data.State.Self.ID)
}

func (n *Node) restoreNeiwangtongFiles(peer string) {
	n.mu.Lock()
	service := n.neiwangtong
	wire := wireCompatibilityID(&n.data, peer, transportNWT)
	peerState, knownPeer := n.data.State.LookupPeer(peer)
	peerTransport := peerState.Transport
	hasWork := false
	if service != nil && wire != "" && knownPeer {
		if peerTransport == transportNWT {
			hasWork = true
		} else if peerTransport == domain.TransportGoIM && n.compatPeers[compatibilityEndpoint{transportNWT, wire}].Online {
			for _, group := range n.data.State.Groups {
				if group.OwnerID == peer && group.Transport == transportNWT && !group.Left && !group.Dissolved &&
					group.AvatarMD5 != "" && group.Avatar == "" {
					hasWork = true
					break
				}
			}
			if !hasWork {
				for _, task := range n.data.State.Transfers {
					if task.PeerID == peer && task.Direction == "send" && !task.Revoked && !terminalTransfer(task.Status) &&
						task.LegacyTransport == transportNWT && task.RemotePacket != "" {
						hasWork = true
						break
					}
				}
			}
		}
	}
	n.mu.Unlock()
	if !hasWork {
		return
	}
	state := n.snapshot(false)
	if peerTransport == transportNWT {
		n.syncNativeGroupsWithOwner(service, peer, wire)
	}
	for _, group := range state.Groups {
		if group.OwnerID == peer && group.Transport == transportNWT && group.AvatarMD5 != "" && group.Avatar == "" {
			n.fetchNativeGroupAvatar(wire, group.ID)
		}
	}
	for _, task := range state.Transfers {
		if task.PeerID != peer || task.Direction != "send" || task.Revoked || terminalTransfer(task.Status) ||
			task.LegacyTransport != transportNWT || task.RemotePacket == "" {
			continue
		}
		file := state.File(task.FileID)
		if file.InlineImage || file.SourcePath == "" || task.RemotePeerID != "" && task.RemotePeerID != wire {
			continue
		}
		if err := neiwangtongTransferSizeError(&state, task, file); err != nil {
			if task.Status != "failed" || task.Error != err.Error() {
				n.setTransfer(task.ID, "failed", task.Done, 0, err.Error())
			}
			continue
		}
		groupID, group := strings.CutPrefix(task.ConversationID, "group:")
		if !group {
			n.restoreNeiwangtongDirectFile(service, wire, task, file)
			continue
		}
		room, err := n.activeNativeGroup(groupID, peer)
		if err != nil {
			continue
		}
		if file.Folder {
			ref := legacyStableID("nwt-group-folder", file.ID)
			if service.HasGroupFolderOffer(wire, ref) {
				continue
			}
			dir, err := neiwangtong.InspectDirectory(file.SourcePath)
			if err != nil || dir.Stamp != file.Hash {
				n.setTransfer(task.ID, "failed", task.Done, 0, "源文件夹已变化，请重新发送")
				continue
			}
			if err := service.RememberGroupFolder(wire, room, ref, task.RemotePacket, dir); err != nil {
				n.setTransfer(task.ID, "failed", task.Done, 0, err.Error())
			}
			continue
		}
		ref := neiwangtong.GroupFileRef{ID: legacyStableID("nwt-group-file", file.ID), Name: file.Name, Size: file.Size}
		if service.HasGroupFileOffer(wire, ref.ID) {
			continue
		}
		source, err := n.verifiedNeiwangtongSource(file)
		if err != nil {
			n.setTransfer(task.ID, "failed", task.Done, 0, err.Error())
			continue
		}
		ref.SourceInfo = source
		id, selector := neiwangtongOutgoingIDs(task)
		if err := service.RememberGroupFile(wire, room, ref, id, selector, file.SourcePath); err != nil {
			n.setTransfer(task.ID, "failed", task.Done, 0, err.Error())
		}
	}
}
