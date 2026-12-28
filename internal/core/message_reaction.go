package core

import (
	"errors"
	"slices"
	"strings"
	"time"

	"goim/internal/domain"
)

type wireMessageReaction struct {
	ConversationID string
	MessageID      string
	Emoji          string
	Action         string // "add" or "remove"
}

func (n *Node) toggleMessageReaction(conversationID, messageID, rawEmoji string) error {
	emoji := domain.NormalizeReactionEmoji(rawEmoji)
	if !domain.ValidReactionEmoji(emoji) {
		return errors.New("不支持的表情回应")
	}
	var rejected error
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		conv := s.Conversation(conversationID)
		if conv.ID == "" {
			rejected = errors.New("会话不存在")
			return nil
		}
		if conv.Kind == "direct" {
			peer := s.Peer(conv.PeerID)
			if reason := s.DirectReadOnlyReason(peer); reason != "" {
				rejected = errors.New(reason)
				return nil
			}
			if peer.Transport != domain.TransportGoIM || !peer.ReactionSupported {
				rejected = errors.New("仅 GoIM 联系人支持表情回应")
				return nil
			}
		} else if conv.Kind == "group" {
			g := s.Group(conv.GroupID)
			if g.ID == "" || g.Left || g.Dissolved || !contains(g.Members, s.Self.ID) {
				rejected = errors.New("你已不在此群聊中")
				return nil
			}
			if g.Transport != domain.TransportGoIM {
				rejected = errors.New("仅 GoIM 群聊支持表情回应")
				return nil
			}
		} else {
			rejected = errors.New("当前会话不支持表情回应")
			return nil
		}

		idx := messageIndex(s, conversationID, messageID)
		if idx < 0 {
			rejected = errors.New("消息不存在")
			return nil
		}
		m := &s.Messages[idx]
		if m.Deleted || m.Recalled || m.Kind == "system" {
			rejected = errors.New("该消息不支持表情回应")
			return nil
		}

		targets, err := recipients(*s, conv)
		if err != nil {
			rejected = err
			return nil
		}
		action, applyErr := applyMessageReactionToggle(m, emoji, s.Self.ID)
		if applyErr != nil {
			rejected = applyErr
			return nil
		}

		wire := &wireMessageReaction{
			ConversationID: conversationID,
			MessageID:      messageID,
			Emoji:          emoji,
			Action:         action,
		}
		var deliveries []pending
		for _, peerID := range targets {
			if s.Peer(peerID).Transport != domain.TransportGoIM {
				continue
			}
			deliveries = append(deliveries, pending{
				PeerID: peerID,
				Envelope: envelope{
					Type:     "message_reaction",
					Reaction: wire,
				},
			})
		}
		return deliveries
	})
	return errors.Join(err, rejected)
}

func (n *Node) receiveMessageReaction(peer string, e envelope) error {
	r := e.Reaction
	if r == nil || r.MessageID == "" || (r.Action != "add" && r.Action != "remove") {
		return errors.New("无效的表情回应")
	}
	emoji := domain.NormalizeReactionEmoji(r.Emoji)
	if !domain.ValidReactionEmoji(emoji) {
		return errors.New("无效的表情回应")
	}
	return n.durable(func(p *persisted) []pending {
		s := &p.State
		convID := r.ConversationID
		if !strings.HasPrefix(convID, "group:") {
			convID = directID(s.Self.ID, peer)
		}
		if !conversationAllows(s, convID, peer) || s.Peer(peer).Transport != domain.TransportGoIM || peer == s.Self.ID {
			return nil
		}
		if gid, group := strings.CutPrefix(convID, "group:"); group && s.Group(gid).Transport != domain.TransportGoIM {
			return nil
		}
		idx := messageIndex(s, convID, r.MessageID)
		if idx < 0 {
			// A deleted conversation stays hidden until the first new message.
			// Its reaction can arrive first via another group member.
			if len(r.MessageID) <= maxQuoteIDRunes && len(convID) <= 256 && !p.MessageRecalls[messageRecallKey(peer, convID, r.MessageID)] {
				p.deferReaction(pendingReaction{ConversationID: convID, MessageID: r.MessageID, PeerID: peer, Emoji: emoji, Expires: time.Now().Add(24 * time.Hour)}, r.Action)
			}
			return nil
		}
		m := &s.Messages[idx]
		if m.Deleted || m.Recalled || m.Kind == "system" {
			return nil
		}
		applyMessageReactionAction(m, emoji, peer, r.Action)
		return nil
	})
}

func applyMessageReactionToggle(m *domain.Message, emoji, peerID string) (string, error) {
	for i := range m.Reactions {
		if m.Reactions[i].Emoji != emoji {
			continue
		}
		if slices.Contains(m.Reactions[i].PeerIDs, peerID) {
			m.Reactions[i].PeerIDs = without(m.Reactions[i].PeerIDs, peerID)
			if len(m.Reactions[i].PeerIDs) == 0 {
				m.Reactions = slices.Delete(m.Reactions, i, i+1)
			}
			return "remove", nil
		}
		m.Reactions[i].PeerIDs = append(m.Reactions[i].PeerIDs, peerID)
		return "add", nil
	}
	if len(m.Reactions) >= domain.MaxReactionsPerMessage {
		return "", errors.New("该消息的表情回应已达上限")
	}
	m.Reactions = append(m.Reactions, domain.MessageReaction{
		Emoji:   emoji,
		PeerIDs: []string{peerID},
	})
	return "add", nil
}

func applyMessageReactionAction(m *domain.Message, emoji, peerID, action string) {
	for i := range m.Reactions {
		if m.Reactions[i].Emoji != emoji {
			continue
		}
		switch action {
		case "add":
			if !slices.Contains(m.Reactions[i].PeerIDs, peerID) {
				m.Reactions[i].PeerIDs = append(m.Reactions[i].PeerIDs, peerID)
			}
		case "remove":
			m.Reactions[i].PeerIDs = without(m.Reactions[i].PeerIDs, peerID)
			if len(m.Reactions[i].PeerIDs) == 0 {
				m.Reactions = slices.Delete(m.Reactions, i, i+1)
			}
		}
		return
	}
	if action == "add" && len(m.Reactions) < domain.MaxReactionsPerMessage {
		m.Reactions = append(m.Reactions, domain.MessageReaction{
			Emoji:   emoji,
			PeerIDs: []string{peerID},
		})
	}
}

// Persist pending adds before ACK so a restart cannot lose a reaction that
// arrived ahead of its message. A remove cancels its matching add.
type pendingReaction struct {
	ConversationID, MessageID, PeerID, Emoji string
	Expires                                  time.Time
}

const maxPendingReactions = 512

func (p *persisted) deferReaction(r pendingReaction, action string) {
	now := time.Now()
	p.PendingReactions = slices.DeleteFunc(p.PendingReactions, func(old pendingReaction) bool {
		return !old.Expires.After(now) || old.ConversationID == r.ConversationID && old.MessageID == r.MessageID && old.PeerID == r.PeerID && old.Emoji == r.Emoji
	})
	if action != "add" {
		return
	}
	if len(p.PendingReactions) >= maxPendingReactions {
		p.PendingReactions = slices.Delete(p.PendingReactions, 0, len(p.PendingReactions)-maxPendingReactions+1)
	}
	p.PendingReactions = append(p.PendingReactions, r)
}

func (p *persisted) mergePendingReactions(m *domain.Message) {
	now := time.Now()
	p.PendingReactions = slices.DeleteFunc(p.PendingReactions, func(r pendingReaction) bool {
		if !r.Expires.After(now) {
			return true
		}
		if r.MessageID != m.ID || r.ConversationID != m.ConversationID {
			return false
		}
		if conversationAllows(&p.State, m.ConversationID, r.PeerID) && domain.ValidReactionEmoji(r.Emoji) {
			applyMessageReactionAction(m, r.Emoji, r.PeerID, "add")
		}
		return true
	})
}

func (p *persisted) forgetPendingReactions(conv, msg string) {
	p.PendingReactions = slices.DeleteFunc(p.PendingReactions, func(r pendingReaction) bool {
		return r.ConversationID == conv && (msg == "" || r.MessageID == msg)
	})
}

func (p *persisted) normalizeStoredReactions() {
	s := &p.State
	now := time.Now()
	p.PendingReactions = slices.DeleteFunc(p.PendingReactions, func(r pendingReaction) bool { return !r.Expires.After(now) })
	for i := range s.Messages {
		m := &s.Messages[i]
		if len(m.Reactions) == 0 {
			continue
		}
		old := m.Reactions
		m.Reactions = nil
		if m.Deleted || m.Recalled || m.Kind == "system" {
			continue
		}
		c := s.Conversation(m.ConversationID)
		if c.ID == "" || c.Kind == "group" && s.Group(c.GroupID).Transport != domain.TransportGoIM || c.Kind == "direct" && s.Peer(c.PeerID).Transport != domain.TransportGoIM {
			continue
		}
		for _, rx := range old {
			emoji := domain.NormalizeReactionEmoji(rx.Emoji)
			if !domain.ValidReactionEmoji(emoji) {
				continue
			}
			for _, id := range rx.PeerIDs {
				if id == "" {
					continue
				}
				// Group membership is checked at receipt and pending merge. The
				// current roster cannot tell who belonged when this was recorded.
				if id != s.Self.ID && c.Kind != "group" && !(c.Kind == "direct" && c.PeerID == id) {
					continue
				}
				applyMessageReactionAction(m, emoji, id, "add")
			}
		}
	}
}
