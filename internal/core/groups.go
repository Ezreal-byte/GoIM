package core

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"goim/internal/domain"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

func groupID(root []byte, nonce string) string {
	h := sha256.Sum256(append(append([]byte(nil), root...), []byte(nonce)...))
	return hex.EncodeToString(h[:16])
}
func groupBody(g domain.Group) []byte {
	g.Signature = nil
	g.Left = false
	b, _ := json.Marshal(g)
	return b
}
func signGroup(g *domain.Group, key ed25519.PrivateKey) {
	g.Signature = ed25519.Sign(key, groupBody(*g))
}

type ownershipBody struct {
	GroupID string
	FromID  string
	ToID    string
	ToKey   []byte
	Epoch   uint64
}

func proofBody(id string, p domain.Ownership) []byte {
	b, _ := json.Marshal(ownershipBody{id, p.FromID, p.ToID, p.ToKey, p.Epoch})
	return b
}
func verifyGroup(g domain.Group) bool {
	if g.Transport != domain.TransportGoIM || len(g.RootKey) != ed25519.PublicKeySize || g.ID != groupID(g.RootKey, g.Nonce) || len(g.Members) > 256 || utf8.RuneCountInString(g.Name) > 30 {
		return false
	}
	if g.AvatarHash != "" && !validGroupAvatarHash(g.AvatarHash) {
		return false
	}
	key := g.RootKey
	epoch := uint64(0)
	for _, p := range g.Ownership {
		if p.FromID != keyID(key) || len(p.ToKey) != ed25519.PublicKeySize || p.ToID != keyID(p.ToKey) || p.Epoch <= epoch || !ed25519.Verify(key, proofBody(g.ID, p), p.Signature) {
			return false
		}
		key = p.ToKey
		epoch = p.Epoch
	}
	return g.Epoch >= epoch && g.OwnerID == keyID(key) && bytes.Equal(g.OwnerKey, key) && contains(g.Members, g.OwnerID) && ed25519.Verify(key, groupBody(g), g.Signature)
}
func extendsOwnership(old, next domain.Group) bool {
	if !bytes.Equal(old.RootKey, next.RootKey) || len(next.Ownership) < len(old.Ownership) {
		return false
	}
	for i, p := range old.Ownership {
		q := next.Ownership[i]
		if p.FromID != q.FromID || p.ToID != q.ToID || p.Epoch != q.Epoch || !bytes.Equal(p.ToKey, q.ToKey) || !bytes.Equal(p.Signature, q.Signature) {
			return false
		}
	}
	return true
}
func groupPeers(s domain.State, g domain.Group) []domain.Peer {
	var list []domain.Peer
	for _, id := range g.Members {
		p := s.Peer(id)
		p.Avatar = ""
		if len(p.PublicKey) == ed25519.PublicKeySize {
			list = append(list, p)
		}
	}
	return list
}
func installGroupState(s *domain.State, g domain.Group) {
	i := groupIndex(s, g.ID)
	g.Left = false
	if i < 0 {
		s.Groups = append(s.Groups, g)
	} else {
		if ownerEpoch(s.Groups[i]) != ownerEpoch(g) {
			// Keep the previous preview until the new owner's first signed snapshot.
			entry := s.GroupCollabFor(g.ID).Clone()
			entry.Revision = 0
			upsertGroupCollabLocked(s, entry)
		}
		g.Left = s.Groups[i].Left
		s.Groups[i] = g
	}
	if contains(g.Members, s.Self.ID) {
		ensureGroup(s, g)
	}
	for i := range s.Invitations {
		v := &s.Invitations[i]
		if v.GroupID != g.ID || v.Kind != "join" {
			continue
		}
		if v.FromID == s.Self.ID && !contains(g.Pending, v.ToID) && v.Status == "pending" {
			if contains(g.Members, v.ToID) {
				v.Status = "accepted"
			} else {
				v.Status = "withdrawn"
			}
		}
		if v.FromID != s.Self.ID && !contains(g.Pending, s.Self.ID) && !contains(g.Members, s.Self.ID) {
			v.Status = "withdrawn"
		}
	}
}
func groupDeliveries(s domain.State, g domain.Group, extra ...string) []pending {
	var out []pending
	var ids []string
	avatar := groupAvatarBytes(g)
	all := append(append(append([]string(nil), g.Members...), g.Pending...), extra...)
	for _, id := range all {
		if id != "" && id != s.Self.ID && !contains(ids, id) {
			ids = append(ids, id)
			out = append(out, pending{PeerID: id, Envelope: envelope{
				Type: "group_state", Group: g, GroupAvatar: avatar, Peers: groupPeers(s, g),
			}})
		}
	}
	return out
}
func groupAllows(g domain.Group, self, peer string) bool {
	return g.ID != "" && !g.Dissolved && !g.Left && contains(g.Members, self) && contains(g.Members, peer)
}

func conversationAllows(s *domain.State, conversation, peer string) bool {
	id, group := strings.CutPrefix(conversation, "group:")
	return !group || groupAllows(s.Group(id), s.Self.ID, peer)
}

func deliveryGroup(p *persisted, delivery pending) string {
	e := delivery.Envelope
	conversation := e.Message.ConversationID
	switch e.Type {
	case "file_offer":
		conversation = e.File.ConversationID
	case "file_retry":
		if index := transferIndex(&p.State, e.TransferID); index >= 0 {
			conversation = p.State.Transfers[index].ConversationID
		}
	case nativeGroupRosterDelivery, nativeGroupPhotoDelivery, nativeGroupInfoDelivery:
		return e.Target
	case "group_nickname":
		return e.Group.ID
	case "group_robots":
		if e.GroupRobots != nil {
			return e.GroupRobots.GroupID
		}
		return ""
	case "group_collab":
		if e.GroupCollab != nil {
			return e.GroupCollab.GroupID
		}
		return ""
	case "message_reaction":
		if e.Reaction != nil {
			conversation = e.Reaction.ConversationID
		}
	}
	id, group := strings.CutPrefix(conversation, "group:")
	if !group {
		return ""
	}
	return id
}

func deliveryAllowed(p *persisted, delivery pending) bool {
	id := deliveryGroup(p, delivery)
	if delivery.Envelope.Type == "group_collab" {
		g := p.State.Group(id)
		w := delivery.Envelope.GroupCollab
		if w == nil || g.OwnerID != p.State.Self.ID || w.OwnerID != g.OwnerID || w.OwnerEpoch != ownerEpoch(g) {
			return false
		}
	}
	return id == "" || groupAllows(p.State.Group(id), p.State.Self.ID, delivery.PeerID)
}

func (n *Node) cancelInvalidGroup(p *persisted, g domain.Group) []pending {
	var out []pending
	local := p.State.Group(g.ID)
	p.PendingReactions = slices.DeleteFunc(p.PendingReactions, func(r pendingReaction) bool {
		return r.ConversationID == "group:"+g.ID && !groupAllows(local, p.State.Self.ID, r.PeerID)
	})
	for i := range p.State.Transfers {
		t := &p.State.Transfers[i]
		if t.ConversationID != "group:"+g.ID || terminalTransfer(t.Status) || receiveAlreadyPublished(p, t.ID) {
			continue
		}
		if !groupAllows(local, p.State.Self.ID, t.PeerID) {
			if cancel := n.transfers[t.ID]; cancel != nil {
				cancel()
			}
			t.Status = "cancelled"
			p.queuePartialCleanup(*t)
			t.Error = "群成员权限已变更"
			t.Speed = 0
			t.Revoked = true
			out = append(out, pending{PeerID: t.PeerID, Envelope: envelope{Type: "file_status", TransferID: t.ID, Status: "cancelled"}})
		}
	}
	for id, d := range p.Outbox {
		if deliveryGroup(p, d) == g.ID && !deliveryAllowed(p, d) {
			delete(p.Outbox, id)
		}
	}
	return out
}
func (n *Node) installGroup(g domain.Group) {
	_ = n.durable(func(p *persisted) []pending { installGroupState(&p.State, g); return n.cancelInvalidGroup(p, g) })
}
func (n *Node) broadcastGroup(g domain.Group) {
	_ = n.durable(func(p *persisted) []pending { return groupDeliveries(p.State, g) })
}
func invitationDelivery(s domain.State, g domain.Group, peer string) (domain.Invitation, pending) {
	v := domain.Invitation{ID: newID(), GroupID: g.ID, GroupName: g.Name, FromID: s.Self.ID, FromName: s.Self.Name, ToID: peer, Kind: "join", Status: "pending", CreatedAt: time.Now()}
	return v, pending{PeerID: peer, Envelope: envelope{
		Type: "group_invite", Group: g, GroupAvatar: groupAvatarBytes(g),
		Invitation: v, Peers: groupPeers(s, g),
	}}
}
func (n *Node) createGroup(name string, ids []string) error {
	n.groupMu.Lock()
	defer n.groupMu.Unlock()
	s := n.snapshot(false)
	var selected []string
	var transport string
	for _, id := range ids {
		if id == s.Self.ID || contains(selected, id) {
			continue
		}
		peer := s.Peer(id)
		if !peer.Online {
			return errors.New("建群时请选择在线联系人")
		}
		if !peer.SupportsGroups() {
			return errors.New("此联系人不支持群聊")
		}
		if len(selected) != 0 && transport != peer.Transport {
			return errors.New("一个群只能选择同一种客户端的联系人")
		}
		transport = peer.Transport
		selected = append(selected, id)
	}
	if transport == domain.TransportGoIM && len(selected) < 2 {
		return errors.New("请选择至少两位在线联系人")
	}
	if len(selected) > 255 {
		return errors.New("首期群聊最多 256 人")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = s.Peer(selected[0]).Name + "的群聊"
		if len(selected) > 1 {
			name = s.Peer(selected[0]).Name + "、" + s.Peer(selected[1]).Name
		}
	}
	r := []rune(name)
	if len(r) > 30 {
		name = string(r[:30])
	}
	if transport == transportNWT {
		return n.createNativeGroup(s, name, selected)
	}
	root := append([]byte(nil), s.Self.PublicKey...)
	nonce := newID()
	g := domain.Group{ID: groupID(root, nonce), Name: name, OwnerID: s.Self.ID, OwnerKey: root, RootKey: root, Nonce: nonce, Members: []string{s.Self.ID}, Pending: selected, Epoch: 1}
	signGroup(&g, n.key)
	return n.durable(func(p *persisted) []pending {
		installGroupState(&p.State, g)
		p.State.Notice = "群聊已创建，等待邀请确认"
		var out []pending
		for _, id := range selected {
			v, d := invitationDelivery(p.State, g, id)
			p.State.Invitations = append(p.State.Invitations, v)
			out = append(out, d)
		}
		return out
	})
}
func activeOwnership(p persisted, id string) bool {
	for _, v := range p.OwnerOffers {
		if v.GroupID == id && (v.Stage == "committing" || time.Since(v.CreatedAt) < 5*time.Minute) {
			return true
		}
	}
	return false
}
func (n *Node) inviteMembers(id string, ids []string) error {
	n.groupMu.Lock()
	defer n.groupMu.Unlock()
	s := n.snapshot(false)
	g := s.Group(id)
	if g.ID == "" || g.OwnerID != s.Self.ID || g.Dissolved || g.Left {
		return errors.New("只有群主可以邀请成员")
	}
	if g.Transport == transportNWT {
		return n.addNativeGroupMembers(g, s, ids)
	}
	n.mu.Lock()
	busy := activeOwnership(n.data, id)
	n.mu.Unlock()
	if busy {
		return errors.New("群主转让尚未结束，请稍后管理群聊")
	}
	var selected []string
	for _, peer := range ids {
		if !contains(g.Members, peer) && !contains(g.Pending, peer) && s.Peer(peer).Online {
			if transport := s.Peer(peer).Transport; transport == transportNWT || transport == legacyIPMSG {
				return errors.New("这个 GoIM 群无法邀请兼容客户端")
			}
			g.Pending = append(g.Pending, peer)
			selected = append(selected, peer)
		}
	}
	if len(g.Members)+len(g.Pending) > 256 {
		return errors.New("群聊人数已达上限")
	}
	g.Epoch++
	signGroup(&g, n.key)
	return n.durable(func(p *persisted) []pending {
		installGroupState(&p.State, g)
		out := groupDeliveries(p.State, g)
		for _, id := range selected {
			v, d := invitationDelivery(p.State, g, id)
			p.State.Invitations = append(p.State.Invitations, v)
			out = append(out, d)
		}
		return out
	})
}
func (n *Node) answerInvite(id string, accept bool) error {
	s := n.snapshot(false)
	var inv domain.Invitation
	for _, v := range s.Invitations {
		if v.ID == id {
			inv = v
			break
		}
	}
	if inv.ID == "" || inv.Status != "pending" || inv.FromID == s.Self.ID {
		return errors.New("邀请已失效")
	}
	if handled, err := n.answerNativeGroupInvite(inv, accept); handled {
		return err
	}
	if inv.Kind == "ownership" && accept {
		g := s.Group(inv.GroupID)
		if g.Left || g.Dissolved || g.OwnerID != inv.FromID || !contains(g.Members, s.Self.ID) || time.Since(inv.CreatedAt) > 5*time.Minute {
			return errors.New("群主转让邀请已失效")
		}
	}
	status := "rejected"
	if accept {
		status = "accepted"
	}
	kind := "invite_reply"
	if inv.Kind == "ownership" {
		kind = "ownership_accept"
	}
	return n.durable(func(p *persisted) []pending {
		for i := range p.State.Invitations {
			if p.State.Invitations[i].ID == id {
				p.State.Invitations[i].Status = status
			}
		}
		if accept && inv.Kind == "join" {
			if i := groupIndex(&p.State, inv.GroupID); i >= 0 {
				p.State.Groups[i].Left = false
			}
		}
		return []pending{{PeerID: inv.FromID, Envelope: envelope{Type: kind, Invitation: inv, Status: status}}}
	})
}
func (n *Node) manageGroup(c domain.Command) error {
	n.groupMu.Lock()
	defer n.groupMu.Unlock()
	s := n.snapshot(false)
	g := s.Group(c.GroupID)
	if g.ID == "" || g.Dissolved || g.Left {
		return errors.New("群聊已不可用")
	}
	if n.isNativeGroup(g.ID) {
		if c.Kind == domain.LeaveGroup || c.Kind == domain.DissolveGroup {
			return n.departNativeGroup(g.ID, c.Kind == domain.DissolveGroup)
		}
		if c.Kind == domain.RemoveMember {
			return n.removeNativeGroupMember(g.ID, c.PeerID)
		}
		if c.Kind == domain.RenameGroup {
			name := strings.TrimSpace(c.Name)
			if name == "" || utf8.RuneCountInString(name) > 30 {
				return errors.New("群名需为 1 至 30 个字符")
			}
			return n.renameNativeGroup(g, s.Self.ID, name)
		}
		if c.Kind == domain.SetGroupAvatar {
			if g.OwnerID != s.Self.ID {
				return errors.New("只有群主可以执行此操作")
			}
			return n.setNativeGroupAvatar(g.ID, c)
		}
		return errors.New("内网通群不支持这个管理操作")
	}
	if c.Kind == domain.LeaveGroup {
		for _, v := range s.Invitations {
			if v.GroupID == g.ID && v.Kind == "ownership" && v.FromID == g.OwnerID && v.Status == "accepted" {
				return errors.New("群主转让确认中，请等待完成后再退出")
			}
		}
		if g.OwnerID == s.Self.ID {
			return errors.New("群主需先转让群主或解散群聊")
		}
		return n.durable(func(p *persisted) []pending {
			if i := groupIndex(&p.State, g.ID); i >= 0 {
				p.State.Groups[i].Left = true
			}
			cleanupNonOwnedGroupRobotsLocked(p)
			out := n.cancelInvalidGroup(p, g)
			return append(out, pending{PeerID: g.OwnerID, Envelope: envelope{Type: "group_leave", Group: domain.Group{ID: g.ID}}})
		})
	}
	if g.OwnerID != s.Self.ID {
		return errors.New("只有群主可以执行此操作")
	}
	n.mu.Lock()
	busy := activeOwnership(n.data, g.ID)
	n.mu.Unlock()
	if busy {
		return errors.New("群主转让尚未结束，请稍后管理群聊")
	}
	switch c.Kind {
	case domain.RenameGroup:
		name := strings.TrimSpace(c.Name)
		if name == "" || utf8.RuneCountInString(name) > 30 {
			return errors.New("群名需为 1 至 30 个字符")
		}
		g.Name = name
	case domain.SetGroupAvatar:
		path, hash, _, err := n.prepareGroupAvatar(c)
		if err != nil {
			return err
		}
		g.Avatar, g.AvatarHash, g.AvatarMD5 = path, hash, ""
	case domain.RemoveMember, domain.WithdrawInvite:
		if c.PeerID == "" {
			for _, v := range s.Invitations {
				if v.ID == c.InvitationID {
					c.PeerID = v.ToID
				}
			}
		}
		if c.PeerID == s.Self.ID {
			return errors.New("不能移除群主")
		}
		g.Members = without(g.Members, c.PeerID)
		g.Pending = without(g.Pending, c.PeerID)
	case domain.DissolveGroup:
		g.Dissolved = true
	case domain.TransferOwner:
		target := s.Peer(c.PeerID)
		if !contains(g.Members, target.ID) || target.ID == s.Self.ID || !target.Online {
			return errors.New("请选择一位在线群成员")
		}
		if target.GroupCollabSupported && target.GroupCollabVersion < groupCollabVersion {
			return errors.New("请对方升级 GoIM 后再转让群主，以保留群公告和置顶")
		}
		inv := domain.Invitation{ID: newID(), GroupID: g.ID, GroupName: g.Name, FromID: s.Self.ID, FromName: s.Self.Name, ToID: target.ID, Kind: "ownership", Status: "pending", CreatedAt: time.Now()}
		return n.durable(func(p *persisted) []pending {
			var out []pending
			for id, v := range p.OwnerOffers {
				if v.GroupID == g.ID {
					delete(p.OwnerOffers, id)
					out = append(out, pending{PeerID: v.PeerID, Envelope: envelope{Type: "ownership_result", Invitation: domain.Invitation{ID: id, GroupID: g.ID}, Status: "expired"}})
					for i := range p.State.Invitations {
						if p.State.Invitations[i].ID == id {
							p.State.Invitations[i].Status = "expired"
						}
					}
				}
			}
			p.OwnerOffers[inv.ID] = ownershipOffer{PeerID: target.ID, GroupID: g.ID, Stage: "offered", CreatedAt: time.Now()}
			p.State.Invitations = append(p.State.Invitations, inv)
			p.State.Notice = "已发送群主转让请求"
			return append(out, pending{PeerID: target.ID, Envelope: envelope{
				Type: "ownership_offer", Group: g, GroupAvatar: groupAvatarBytes(g), Invitation: inv,
			}})
		})
	default:
		return errors.New("未知群管理操作")
	}
	g.Epoch++
	signGroup(&g, n.key)
	var purgedRobots []string
	err := n.durable(func(p *persisted) []pending {
		installGroupState(&p.State, g)
		purgedRobots = cleanupNonOwnedGroupRobotsLocked(p)
		out := groupDeliveries(p.State, g, c.PeerID)
		return append(out, n.cancelInvalidGroup(p, g)...)
	})
	if err == nil {
		n.clearPurgedRobotsSecurity(purgedRobots)
		if c.Kind == domain.DissolveGroup {
			n.syncRobotServer()
		}
	}
	return err
}
func (n *Node) receiveGroup(peer string, e envelope) error {
	n.groupMu.Lock()
	defer n.groupMu.Unlock()
	s := n.snapshot(false)
	g := e.Group
	switch e.Type {
	case "group_invite", "ownership_offer":
		if !verifyGroup(g) || peer != g.OwnerID || e.Invitation.FromID != peer || e.Invitation.GroupID != g.ID || e.Invitation.ToID != "" && e.Invitation.ToID != s.Self.ID {
			return errors.New("群邀请身份校验失败")
		}
		if e.Type == "group_invite" && !contains(g.Pending, s.Self.ID) {
			return errors.New("邀请未包含此设备")
		}
		if e.Type == "ownership_offer" && !contains(g.Members, s.Self.ID) {
			return errors.New("你不是此群成员")
		}
		if old := s.Group(g.ID); old.ID != "" && old.Epoch > g.Epoch {
			return nil
		}
		if old := s.Group(g.ID); old.ID != "" && !extendsOwnership(old, g) {
			return errors.New("群主历史不能回退或分叉")
		}
		if g.AvatarHash != "" {
			var err error
			g, err = n.prepareReceivedGroupAvatar(g, e.GroupAvatar)
			if err != nil {
				return err
			}
		}
		if err := n.durable(func(p *persisted) []pending {
			installGroupState(&p.State, g)
			for _, v := range p.State.Invitations {
				if v.ID == e.Invitation.ID {
					if e.Type == "group_invite" && v.Kind == "join" && v.Status == "accepted" && contains(g.Pending, p.State.Self.ID) {
						return []pending{{PeerID: v.FromID, Envelope: envelope{Type: "invite_reply", Invitation: e.Invitation, Status: "accepted"}}}
					}
					return nil
				}
			}
			inv := e.Invitation
			if e.Type == "group_invite" && inv.Kind == "join" && p.State.Settings.AutoAcceptGroupInvites {
				inv.Status = "accepted"
				p.State.Invitations = append(p.State.Invitations, inv)
				if i := groupIndex(&p.State, inv.GroupID); i >= 0 {
					p.State.Groups[i].Left = false
				}
				p.State.Notice = "已自动加入群聊"
				return []pending{{PeerID: inv.FromID, Envelope: envelope{Type: "invite_reply", Invitation: e.Invitation, Status: "accepted"}}}
			}
			p.State.Invitations = append(p.State.Invitations, inv)
			p.State.Notice = "收到群聊邀请"
			return nil
		}); err != nil {
			return err
		}
	case "invite_reply":
		g = s.Group(e.Invitation.GroupID)
		if g.OwnerID != s.Self.ID || !contains(g.Pending, peer) {
			return nil
		}
		valid := false
		for _, v := range s.Invitations {
			if v.ID == e.Invitation.ID && v.GroupID == g.ID && v.ToID == peer && v.Status == "pending" {
				valid = true
			}
		}
		if !valid {
			return errors.New("群邀请已撤回或失效")
		}
		n.mu.Lock()
		busy := activeOwnership(n.data, g.ID)
		n.mu.Unlock()
		if busy {
			return errors.New("群主转让中，邀请回复稍后同步")
		}
		g.Pending = without(g.Pending, peer)
		if e.Status == "accepted" {
			g.Members = append(g.Members, peer)
		}
		g.Epoch++
		signGroup(&g, n.key)
		if err := n.durable(func(p *persisted) []pending {
			installGroupState(&p.State, g)
			for i := range p.State.Invitations {
				if p.State.Invitations[i].ID == e.Invitation.ID {
					p.State.Invitations[i].Status = e.Status
				}
			}
			out := groupDeliveries(p.State, g, peer)
			if e.Status == "accepted" && (len(p.OwnedGroupRobots[g.ID]) > 0 || p.GroupRobotRevisions[g.ID] > 0) {
				summaries := make([]domain.GroupRobotSummary, 0, len(p.OwnedGroupRobots[g.ID]))
				for _, r := range p.OwnedGroupRobots[g.ID] {
					summaries = append(summaries, r.summary())
				}
				dir := groupRobotDirectory{
					GroupID:  g.ID,
					OwnerID:  p.State.Self.ID,
					Revision: p.GroupRobotRevisions[g.ID],
					Robots:   summaries,
				}
				out = append(out, pending{PeerID: peer, Envelope: envelope{Type: "group_robots", GroupRobots: &dir}})
			}
			if e.Status == "accepted" {
				if collab := p.State.GroupCollabFor(g.ID); collab.Revision > 0 || collab.Announcement != nil || len(collab.Pins) > 0 {
					out = append(out, pending{PeerID: peer, Envelope: envelope{
						Type:        "group_collab",
						GroupCollab: n.buildSignedGroupCollab(g, collab),
					}})
				}
			}
			return out
		}); err != nil {
			return err
		}
	case "group_state":
		if !verifyGroup(g) {
			return errors.New("群状态签名无效")
		}
		old := s.Group(g.ID)
		if old.ID == "" || !bytes.Equal(g.RootKey, old.RootKey) {
			return errors.New("未知群聊或身份不匹配")
		}
		if e.Proof.ToID == s.Self.ID {
			proof := e.Proof
			// The state may have committed before the acknowledgement reached the
			// previous owner. Replaying the same signed handoff is idempotent.
			for _, adopted := range old.Ownership {
				if adopted.FromID == peer && adopted.ToID == proof.ToID && adopted.Epoch == proof.Epoch && bytes.Equal(adopted.Signature, proof.Signature) {
					return nil
				}
			}
			if old.OwnerID != peer || proof.FromID != peer || proof.Epoch != old.Epoch+1 || !bytes.Equal(proof.ToKey, s.Self.PublicKey) || !ed25519.Verify(old.OwnerKey, proofBody(g.ID, proof), proof.Signature) {
				return errors.New("群主转让证书无效")
			}
			accepted := false
			for _, v := range s.Invitations {
				if v.Kind == "ownership" && v.GroupID == g.ID && v.FromID == peer && v.Status == "accepted" {
					accepted = true
				}
			}
			if !accepted {
				return errors.New("未确认群主转让")
			}
			if old.Left || old.Dissolved || !contains(old.Members, s.Self.ID) {
				return errors.New("已退出的成员不能接任群主")
			}
			// The previous owner signs the final snapshot independently from the legacy group.
			var inherited *domain.GroupCollab
			if w := e.GroupCollab; w != nil {
				if !verifyGroupCollab(old, *w) {
					return errors.New("群主交接的协作状态无效")
				}
				clean, err := cleanGroupCollab(w)
				if err != nil {
					return err
				}
				inherited = &clean
			}
			g = old
			g.Ownership = append(g.Ownership, proof)
			g.OwnerID = s.Self.ID
			g.OwnerKey = s.Self.PublicKey
			g.Epoch = proof.Epoch
			signGroup(&g, n.key)
			if err := n.durable(func(p *persisted) []pending {
				entry := p.State.GroupCollabFor(g.ID).Clone()
				installGroupState(&p.State, g)
				cleanupNonOwnedGroupRobotsLocked(p)
				for i := range p.State.Invitations {
					v := &p.State.Invitations[i]
					if v.GroupID == g.ID && v.Kind == "ownership" && v.FromID == peer && v.Status == "accepted" {
						v.Status = "completed"
					}
				}
				out := groupDeliveries(p.State, g)
				if inherited != nil && inherited.Revision >= entry.Revision {
					entry = *inherited
				}
				entry.GroupID = g.ID
				removeRecalledPins(p, &entry)
				entry.Revision = 1
				upsertGroupCollabLocked(&p.State, entry)
				return append(out, n.groupCollabDeliveriesLocked(p.State, g, entry)...)
			}); err != nil {
				return err
			}
		} else if g.Epoch > old.Epoch {
			if !extendsOwnership(old, g) {
				return errors.New("群主历史不能回退或分叉")
			}
			if g.AvatarHash != "" {
				var err error
				g, err = n.prepareReceivedGroupAvatar(g, e.GroupAvatar)
				if err != nil {
					return err
				}
			}
			var purgedRobots []string
			if err := n.durable(func(p *persisted) []pending {
				installGroupState(&p.State, g)
				purgedRobots = cleanupNonOwnedGroupRobotsLocked(p)
				for id, v := range p.OwnerOffers {
					if v.GroupID == g.ID && g.OwnerID == v.PeerID {
						delete(p.OwnerOffers, id)
					}
				}
				return n.cancelInvalidGroup(p, g)
			}); err != nil {
				return err
			}
			n.clearPurgedRobotsSecurity(purgedRobots)
			n.syncRobotServer()
		}
	case "group_leave":
		g = s.Group(g.ID)
		if g.OwnerID != s.Self.ID || !contains(g.Members, peer) {
			return nil
		}
		n.mu.Lock()
		busy := activeOwnership(n.data, g.ID)
		n.mu.Unlock()
		if busy {
			return errors.New("群主转让中，退出稍后同步")
		}
		g.Members = without(g.Members, peer)
		g.Epoch++
		signGroup(&g, n.key)
		if err := n.durable(func(p *persisted) []pending {
			installGroupState(&p.State, g)
			out := groupDeliveries(p.State, g, peer)
			return append(out, n.cancelInvalidGroup(p, g)...)
		}); err != nil {
			return err
		}
	case "ownership_accept":
		g = s.Group(e.Invitation.GroupID)
		n.mu.Lock()
		offer, ok := n.data.OwnerOffers[e.Invitation.ID]
		n.mu.Unlock()
		if !ok {
			for _, v := range s.Invitations {
				if v.ID == e.Invitation.ID && v.GroupID == g.ID && v.Kind == "ownership" && v.FromID == s.Self.ID && v.ToID == peer {
					return n.durable(func(*persisted) []pending {
						return []pending{{PeerID: peer, Envelope: envelope{Type: "ownership_result", Invitation: v, Status: "expired"}}}
					})
				}
			}
			return nil
		}
		if offer.PeerID != peer || offer.GroupID != g.ID || offer.Stage != "offered" || e.Invitation.Kind != "ownership" || e.Invitation.FromID != s.Self.ID {
			return nil
		}
		target := s.Peer(peer)
		if time.Since(offer.CreatedAt) > 5*time.Minute || g.OwnerID != s.Self.ID || g.Dissolved || !contains(g.Members, peer) ||
			target.GroupCollabSupported && target.GroupCollabVersion < groupCollabVersion {
			return n.durable(func(p *persisted) []pending {
				delete(p.OwnerOffers, e.Invitation.ID)
				for i := range p.State.Invitations {
					if p.State.Invitations[i].ID == e.Invitation.ID {
						p.State.Invitations[i].Status = "failed"
					}
				}
				return []pending{{PeerID: peer, Envelope: envelope{Type: "ownership_result", Invitation: e.Invitation, Status: "expired"}}}
			})
		}
		if e.Status != "accepted" {
			return n.durable(func(p *persisted) []pending {
				delete(p.OwnerOffers, e.Invitation.ID)
				for i := range p.State.Invitations {
					if p.State.Invitations[i].ID == e.Invitation.ID {
						p.State.Invitations[i].Status = "rejected"
					}
				}
				return nil
			})
		}
		proof := domain.Ownership{FromID: s.Self.ID, ToID: peer, ToKey: target.PublicKey, Epoch: g.Epoch + 1}
		proof.Signature = ed25519.Sign(n.key, proofBody(g.ID, proof))
		if err := n.durable(func(p *persisted) []pending {
			v := p.OwnerOffers[e.Invitation.ID]
			v.Stage = "committing"
			p.OwnerOffers[e.Invitation.ID] = v
			for i := range p.State.Invitations {
				if p.State.Invitations[i].ID == e.Invitation.ID {
					p.State.Invitations[i].Status = "accepted"
				}
			}
			return []pending{{PeerID: peer, Envelope: envelope{
				Type: "group_state", Group: g, GroupAvatar: groupAvatarBytes(g), Proof: proof,
				GroupCollab: n.buildSignedGroupCollab(g, p.State.GroupCollabFor(g.ID)),
			}}}
		}); err != nil {
			return err
		}
	case "ownership_result":
		if e.Status != "expired" {
			return errors.New("无效的群主转让结果")
		}
		return n.change(func(s *domain.State) {
			for i := range s.Invitations {
				v := &s.Invitations[i]
				if v.ID == e.Invitation.ID && v.GroupID == e.Invitation.GroupID && v.FromID == peer && v.Kind == "ownership" && (v.Status == "pending" || v.Status == "accepted") {
					v.Status = "expired"
				}
			}
		})
	case "group_nickname":
		g = s.Group(g.ID)
		if g.ID == "" || !contains(g.Members, peer) || g.Dissolved || utf8.RuneCountInString(e.Peer.Name) > 40 {
			return errors.New("群昵称更新无效")
		}
		if err := n.change(func(s *domain.State) { setGroupNicknameState(s, g.ID, peer, e.Peer.Name) }); err != nil {
			return err
		}
	}
	if verifyGroup(g) {
		for _, p := range e.Peers {
			if p.ID == s.Self.ID || !contains(g.Members, p.ID) || len(p.PublicKey) != ed25519.PublicKeySize || p.ID != keyID(p.PublicKey) {
				continue
			}
			p.Avatar = ""
			p.Online = false
			p.QuoteSupported = false
			p.FolderSupported = false
			p.WebPImageSupported = false
			p.RobotSupported = false
			p.ReactionSupported = false
			p.TypingSupported = false
			p.GroupCollabSupported = false
			p.GroupCollabVersion = 0
			_ = n.durable(func(data *persisted) []pending {
				st := &data.State
				if peerIndex(st, p.ID) < 0 {
					st.Peers = append(st.Peers, p)
				}
				nativeID := keyIDFromNative(nativeIDForGoIM(p.ID))
				if ni := peerIndex(st, nativeID); ni >= 0 && st.Peers[ni].Transport == transportNWT {
					st.Peers[ni].CompatibilityAliasOf = p.ID
					migrateContactPreferences(data, st.Peers[ni].ID, p.ID)
					st.Peers[ni].Online = false
				}
				migrateNativeGroupAliases(data)
				return nil
			})
			n.mu.Lock()
			online := n.connections[p.ID] != nil
			n.mu.Unlock()
			if !online && p.Address != "" {
				n.dialTo(p.Address, p.ID, true)
			}
		}
	}
	return nil
}
func setGroupNicknameState(s *domain.State, id, peer, name string) {
	for i := range s.GroupNicknames {
		v := &s.GroupNicknames[i]
		if v.GroupID == id && v.PeerID == peer {
			v.Name = name
			return
		}
	}
	s.GroupNicknames = append(s.GroupNicknames, domain.GroupNickname{GroupID: id, PeerID: peer, Name: name})
}
func (n *Node) setGroupNickname(id, name string) error {
	s := n.snapshot(false)
	g := s.Group(id)
	name = strings.TrimSpace(name)
	if g.ID == "" || g.Left || g.Dissolved || !contains(g.Members, s.Self.ID) {
		return errors.New("你不在此群聊中")
	}
	if g.Transport == transportNWT {
		return errors.New("内网通群不支持这个管理操作")
	}
	if utf8.RuneCountInString(name) > 40 {
		return errors.New("群昵称最多 40 个字符")
	}
	return n.durable(func(p *persisted) []pending {
		setGroupNicknameState(&p.State, id, s.Self.ID, name)
		var out []pending
		for _, peer := range g.Members {
			if peer != s.Self.ID {
				out = append(out, pending{PeerID: peer, Envelope: envelope{Type: "group_nickname", Group: domain.Group{ID: id}, Peer: domain.Peer{Name: name}}})
			}
		}
		return out
	})
}
