package core

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"goim/internal/domain"
)

// wireGroupCollab syncs group announcement and pinned messages independently of
// signed domain.Group so GoIM <0.4 peers keep verifying group_state cleanly.
type wireGroupCollab struct {
	GroupID      string
	OwnerID      string
	Revision     uint64
	Announcement *domain.GroupAnnouncement   `json:",omitempty"`
	Pins         []domain.GroupPinnedMessage `json:",omitempty"`
	Signature    []byte                      `json:",omitempty"`
}

func canonicalGroupCollabForSign(w wireGroupCollab) wireGroupCollab {
	out := wireGroupCollab{
		GroupID:  w.GroupID,
		OwnerID:  w.OwnerID,
		Revision: w.Revision,
	}
	if w.Announcement != nil {
		ann := *w.Announcement
		if !ann.UpdatedAt.IsZero() {
			ann.UpdatedAt = ann.UpdatedAt.UTC().Truncate(time.Second)
		}
		out.Announcement = &ann
	}
	if len(w.Pins) > 0 {
		out.Pins = make([]domain.GroupPinnedMessage, len(w.Pins))
		for i, p := range w.Pins {
			p.LocalOnly = false
			if !p.PinnedAt.IsZero() {
				p.PinnedAt = p.PinnedAt.UTC().Truncate(time.Second)
			}
			out.Pins[i] = p
		}
	}
	return out
}

func groupCollabSignBody(w wireGroupCollab) []byte {
	b, _ := json.Marshal(canonicalGroupCollabForSign(w))
	return b
}

func signGroupCollab(w *wireGroupCollab, key ed25519.PrivateKey) {
	*w = canonicalGroupCollabForSign(*w)
	w.Signature = ed25519.Sign(key, groupCollabSignBody(*w))
}

func verifyGroupCollab(g domain.Group, w wireGroupCollab) bool {
	if g.ID == "" || g.Transport != domain.TransportGoIM || w.GroupID != g.ID || w.OwnerID != g.OwnerID {
		return false
	}
	if len(g.OwnerKey) != ed25519.PublicKeySize || len(w.Signature) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(g.OwnerKey, groupCollabSignBody(w), w.Signature)
}

func groupCollabIndex(s *domain.State, groupID string) int {
	for i := range s.GroupCollab {
		if s.GroupCollab[i].GroupID == groupID {
			return i
		}
	}
	return -1
}

func upsertGroupCollabLocked(s *domain.State, entry domain.GroupCollab) {
	idx := groupCollabIndex(s, entry.GroupID)
	empty := entry.Announcement == nil && len(entry.Pins) == 0 && entry.Revision == 0
	if empty {
		if idx >= 0 {
			s.GroupCollab = slices.Delete(s.GroupCollab, idx, idx+1)
		}
		return
	}
	if idx < 0 {
		s.GroupCollab = append(s.GroupCollab, entry)
	} else {
		s.GroupCollab[idx] = entry
	}
}

func sanitizeAnnouncementContent(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		raw = strings.ToValidUTF8(raw, "")
	}
	raw = strings.ReplaceAll(raw, "\x00", "")
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	raw = strings.ReplaceAll(raw, "\v", "\n")
	raw = strings.ReplaceAll(raw, "\f", "\n")
	raw = strings.ReplaceAll(raw, "\u0085", "\n")
	raw = strings.ReplaceAll(raw, "\u2028", "\n")
	raw = strings.ReplaceAll(raw, "\u2029", "\n")
	content := strings.TrimSpace(raw)
	if utf8.RuneCountInString(content) > domain.MaxGroupAnnouncementRunes {
		return "", errors.New("群公告最多 1000 个字符")
	}
	return content, nil
}

func sanitizeGroupPins(pins []domain.GroupPinnedMessage, localOnly bool) []domain.GroupPinnedMessage {
	if len(pins) == 0 {
		return nil
	}
	seen := make(map[string]bool, min(len(pins), domain.MaxGroupPinnedMessages))
	out := make([]domain.GroupPinnedMessage, 0, min(len(pins), domain.MaxGroupPinnedMessages))
	for _, p := range pins {
		id := cleanQuoteText(p.MessageID, maxQuoteIDRunes)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		p.MessageID = id
		p.SenderID = cleanQuoteText(p.SenderID, maxQuoteIDRunes)
		p.SenderName = cleanQuoteText(p.SenderName, maxQuoteNameRunes)
		p.Kind = cleanQuoteText(p.Kind, 24)
		p.Preview = cleanQuoteText(p.Preview, domain.MaxPinPreviewRunes)
		p.PinnedBy = cleanQuoteText(p.PinnedBy, maxQuoteIDRunes)
		p.LocalOnly = localOnly
		if !p.PinnedAt.IsZero() {
			p.PinnedAt = p.PinnedAt.UTC().Truncate(time.Second)
		}
		out = append(out, p)
		if len(out) >= domain.MaxGroupPinnedMessages {
			break
		}
	}
	return out
}

func (n *Node) buildSignedGroupCollab(g domain.Group, entry domain.GroupCollab) *wireGroupCollab {
	w := &wireGroupCollab{
		GroupID:      g.ID,
		OwnerID:      g.OwnerID,
		Revision:     entry.Revision,
		Announcement: entry.Announcement,
		Pins:         sanitizeGroupPins(entry.Pins, false),
	}
	signGroupCollab(w, n.key)
	return w
}

func (n *Node) groupCollabDeliveriesLocked(s domain.State, g domain.Group, entry domain.GroupCollab) []pending {
	if g.Transport != domain.TransportGoIM || g.OwnerID != s.Self.ID || g.Left || g.Dissolved {
		return nil
	}
	wire := n.buildSignedGroupCollab(g, entry)
	var out []pending
	for _, id := range g.Members {
		if id == "" || id == s.Self.ID {
			continue
		}
		out = append(out, pending{
			PeerID:   id,
			Envelope: envelope{Type: "group_collab", GroupCollab: wire},
		})
	}
	return out
}

func (n *Node) sendOwnedGroupCollabToPeer(peerID string) {
	n.mu.Lock()
	s := n.data.State
	if !s.Peer(peerID).GroupCollabSupported {
		n.mu.Unlock()
		return
	}
	var envelopes []envelope
	for _, g := range s.Groups {
		if g.Transport != domain.TransportGoIM || g.OwnerID != s.Self.ID || g.Left || g.Dissolved || !contains(g.Members, peerID) {
			continue
		}
		entry := s.GroupCollabFor(g.ID)
		if entry.Revision == 0 && entry.Announcement == nil && len(entry.Pins) == 0 {
			continue
		}
		envelopes = append(envelopes, envelope{
			Type:        "group_collab",
			GroupCollab: n.buildSignedGroupCollab(g, entry),
		})
	}
	n.mu.Unlock()
	for _, env := range envelopes {
		_ = n.send(peerID, env)
	}
}

func (n *Node) setGroupAnnouncement(groupID, rawContent string, notifyChat bool) error {
	content, err := sanitizeAnnouncementContent(rawContent)
	if err != nil {
		return err
	}
	n.groupMu.Lock()
	defer n.groupMu.Unlock()

	var rejected error
	var shouldNotify bool
	err = n.durable(func(p *persisted) []pending {
		s := &p.State
		g := s.Group(groupID)
		if g.ID == "" || g.Left || g.Dissolved || !contains(g.Members, s.Self.ID) {
			rejected = errors.New("群聊已不可用")
			return nil
		}
		if g.Transport == legacyIPMSG {
			rejected = errors.New("飞秋群聊不支持群公告")
			return nil
		}
		if g.OwnerID != s.Self.ID {
			rejected = errors.New("只有群主可以编辑群公告")
			return nil
		}

		entry := s.GroupCollabFor(g.ID).Clone()
		entry.GroupID = g.ID
		oldContent := ""
		if entry.Announcement != nil {
			oldContent = entry.Announcement.Content
		}
		if oldContent == content {
			return nil
		}
		if content == "" {
			entry.Announcement = nil
		} else {
			entry.Announcement = &domain.GroupAnnouncement{
				Content:   content,
				UpdatedBy: s.Self.ID,
				UpdatedAt: time.Now().UTC().Truncate(time.Second),
			}
		}

		if g.Transport == transportNWT {
			room := p.NativeGroups[g.ID]
			if room.WireID == "" {
				rejected = errors.New("内网通群信息不可用")
				return nil
			}
			room.InfoVersion++
			p.NativeGroups[g.ID] = room
			g.Epoch = max(room.InfoVersion, room.MembersVersion)
			installGroupState(s, g)
			entry.Revision = room.InfoVersion
			upsertGroupCollabLocked(s, entry)
			if content == "" {
				s.Notice = "群公告已清空"
			} else {
				s.Notice = "群公告已发布"
				shouldNotify = notifyChat
			}
			s.NoticeSeq++
			return nativeGroupDeliveries(g, nativeGroupInfoDelivery)
		}

		entry.Revision++
		upsertGroupCollabLocked(s, entry)
		if content == "" {
			s.Notice = "群公告已清空"
		} else {
			s.Notice = "群公告已发布"
			shouldNotify = notifyChat
		}
		s.NoticeSeq++
		return n.groupCollabDeliveriesLocked(*s, g, entry)
	})
	if err != nil {
		return err
	}
	if rejected != nil {
		return rejected
	}
	if shouldNotify && content != "" {
		_ = n.sendText("group:"+groupID, "【群公告】\n"+content)
	}
	return nil
}

func (n *Node) pinGroupMessage(conversationID, messageID string) error {
	n.groupMu.Lock()
	defer n.groupMu.Unlock()

	var rejected error
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		conv := s.Conversation(conversationID)
		if conv.ID == "" || conv.Kind != "group" {
			rejected = errors.New("仅群聊支持置顶消息")
			return nil
		}
		g := s.Group(conv.GroupID)
		if g.ID == "" || g.Left || g.Dissolved || !contains(g.Members, s.Self.ID) {
			rejected = errors.New("群聊已不可用")
			return nil
		}
		localOnly := g.Transport != domain.TransportGoIM
		if !localOnly && g.OwnerID != s.Self.ID {
			rejected = errors.New("只有群主可以置顶群消息")
			return nil
		}
		idx := messageIndex(s, conversationID, messageID)
		if idx < 0 {
			rejected = errors.New("消息不存在或已删除")
			return nil
		}
		m := s.Messages[idx]
		if m.Deleted || m.Recalled || m.Kind == "system" {
			rejected = errors.New("该消息不支持置顶")
			return nil
		}

		pin := buildGroupPinSnapshot(s, conv, m, s.Self.ID, localOnly)
		entry := s.GroupCollabFor(g.ID).Clone()
		entry.GroupID = g.ID
		pins := make([]domain.GroupPinnedMessage, 0, min(len(entry.Pins)+1, domain.MaxGroupPinnedMessages))
		pins = append(pins, pin)
		for _, existing := range entry.Pins {
			if existing.MessageID == pin.MessageID {
				continue
			}
			pins = append(pins, existing)
			if len(pins) >= domain.MaxGroupPinnedMessages {
				break
			}
		}
		entry.Pins = pins
		if localOnly {
			upsertGroupCollabLocked(s, entry)
			s.Notice = "已置顶消息（仅本机可见）"
			s.NoticeSeq++
			return nil
		}
		entry.Revision++
		upsertGroupCollabLocked(s, entry)
		s.Notice = "已置顶消息"
		s.NoticeSeq++
		return n.groupCollabDeliveriesLocked(*s, g, entry)
	})
	return errors.Join(err, rejected)
}

func (n *Node) unpinGroupMessage(conversationID, messageID string) error {
	n.groupMu.Lock()
	defer n.groupMu.Unlock()

	var rejected error
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		conv := s.Conversation(conversationID)
		if conv.ID == "" || conv.Kind != "group" {
			rejected = errors.New("仅群聊支持置顶消息")
			return nil
		}
		g := s.Group(conv.GroupID)
		if g.ID == "" {
			return nil
		}
		localOnly := g.Transport != domain.TransportGoIM
		if !localOnly && (g.Left || g.Dissolved || g.OwnerID != s.Self.ID) {
			rejected = errors.New("只有群主可以取消置顶")
			return nil
		}
		entry := s.GroupCollabFor(g.ID).Clone()
		if len(entry.Pins) == 0 {
			return nil
		}
		removed := false
		kept := entry.Pins[:0]
		for _, pin := range entry.Pins {
			if pin.MessageID == messageID {
				removed = true
				continue
			}
			kept = append(kept, pin)
		}
		if !removed {
			return nil
		}
		entry.GroupID = g.ID
		entry.Pins = kept
		if localOnly {
			upsertGroupCollabLocked(s, entry)
			s.Notice = "已取消本机置顶"
			s.NoticeSeq++
			return nil
		}
		entry.Revision++
		upsertGroupCollabLocked(s, entry)
		s.Notice = "已取消置顶"
		s.NoticeSeq++
		return n.groupCollabDeliveriesLocked(*s, g, entry)
	})
	return errors.Join(err, rejected)
}

func (n *Node) receiveGroupCollab(peer string, e envelope) error {
	w := e.GroupCollab
	if w == nil || w.GroupID == "" {
		return errors.New("无效的群协作状态")
	}
	n.groupMu.Lock()
	defer n.groupMu.Unlock()

	var rejected error
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		g := s.Group(w.GroupID)
		if g.ID == "" || g.Transport != domain.TransportGoIM || g.Left || g.Dissolved || !contains(g.Members, s.Self.ID) {
			return nil
		}
		if peer != g.OwnerID || !verifyGroupCollab(g, *w) {
			rejected = errors.New("群协作状态签名校验失败")
			return nil
		}
		current := s.GroupCollabFor(g.ID)
		if w.Revision <= current.Revision && current.Revision > 0 {
			return nil
		}
		var ann *domain.GroupAnnouncement
		if w.Announcement != nil {
			clean, annErr := sanitizeAnnouncementContent(w.Announcement.Content)
			if annErr != nil {
				rejected = annErr
				return nil
			}
			if clean != "" {
				ann = &domain.GroupAnnouncement{
					Content:   clean,
					UpdatedBy: cleanQuoteText(w.Announcement.UpdatedBy, maxQuoteIDRunes),
					UpdatedAt: w.Announcement.UpdatedAt.UTC().Truncate(time.Second),
				}
			}
		}
		next := domain.GroupCollab{
			GroupID:      g.ID,
			Revision:     w.Revision,
			Announcement: ann,
			Pins:         sanitizeGroupPins(w.Pins, false),
		}
		upsertGroupCollabLocked(s, next)
		return nil
	})
	return errors.Join(err, rejected)
}

// applyNativeGroupAnnouncementLocked updates the announcement for a Neiwangtong
// native group while preserving any local-only pinned messages.
func applyNativeGroupAnnouncementLocked(s *domain.State, groupID, ownerID, rawAnnouncement string, version uint64) {
	if groupID == "" {
		return
	}
	clean, err := sanitizeAnnouncementContent(rawAnnouncement)
	if err != nil {
		runes := []rune(strings.TrimSpace(rawAnnouncement))
		if len(runes) > domain.MaxGroupAnnouncementRunes {
			clean = string(runes[:domain.MaxGroupAnnouncementRunes])
		}
	}
	entry := s.GroupCollabFor(groupID).Clone()
	entry.GroupID = groupID
	if version > 0 && version < entry.Revision {
		return
	}
	if version > 0 {
		entry.Revision = version
	}
	oldContent := ""
	if entry.Announcement != nil {
		oldContent = entry.Announcement.Content
	}
	if clean == "" {
		entry.Announcement = nil
	} else if clean != oldContent || entry.Announcement == nil {
		entry.Announcement = &domain.GroupAnnouncement{
			Content:   clean,
			UpdatedBy: ownerID,
			UpdatedAt: time.Now().UTC().Truncate(time.Second),
		}
	}
	upsertGroupCollabLocked(s, entry)
}

// autoUnpinMessageLocked removes a recalled (or locally deleted) message from
// group pinned messages; if this node owns the GoIM group, broadcasts the update.
func (n *Node) autoUnpinMessageLocked(p *persisted, conversationID, messageID string, syncIfOwner bool) []pending {
	groupID, ok := strings.CutPrefix(conversationID, "group:")
	if !ok || groupID == "" || messageID == "" {
		return nil
	}
	s := &p.State
	entry := s.GroupCollabFor(groupID).Clone()
	if len(entry.Pins) == 0 {
		return nil
	}
	found := false
	kept := entry.Pins[:0]
	for _, pin := range entry.Pins {
		if pin.MessageID == messageID {
			found = true
			continue
		}
		kept = append(kept, pin)
	}
	if !found {
		return nil
	}
	entry.GroupID = groupID
	entry.Pins = kept
	g := s.Group(groupID)
	if syncIfOwner && g.Transport == domain.TransportGoIM && g.OwnerID == s.Self.ID && !g.Left && !g.Dissolved {
		entry.Revision++
		upsertGroupCollabLocked(s, entry)
		return n.groupCollabDeliveriesLocked(*s, g, entry)
	}
	upsertGroupCollabLocked(s, entry)
	return nil
}

func buildGroupPinSnapshot(s *domain.State, conv domain.Conversation, m domain.Message, pinnedBy string, localOnly bool) domain.GroupPinnedMessage {
	q, err := buildMessageQuote(s, conv, m.ID)
	senderName := ""
	preview := ""
	kind := m.Kind
	if err == nil && q != nil {
		senderName = q.SenderName
		preview = q.Text
		kind = q.Kind
	} else {
		if m.SenderID == s.Self.ID {
			senderName = s.Self.Name
		} else {
			senderName = s.Peer(m.SenderID).Name
		}
		preview = cleanQuoteText(m.Text, domain.MaxPinPreviewRunes)
	}
	if m.IsRobot() {
		preview = cleanQuoteText(m.RobotPreview(), domain.MaxPinPreviewRunes)
	}
	return domain.GroupPinnedMessage{
		MessageID:  m.ID,
		SenderID:   m.SenderID,
		SenderName: cleanQuoteText(senderName, maxQuoteNameRunes),
		Kind:       cleanQuoteText(kind, 24),
		Preview:    cleanQuoteText(preview, domain.MaxPinPreviewRunes),
		PinnedBy:   pinnedBy,
		PinnedAt:   time.Now().UTC().Truncate(time.Second),
		LocalOnly:  localOnly,
	}
}
