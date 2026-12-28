package core

import (
	"errors"
	"slices"
	"strings"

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

		action, applyErr := applyMessageReactionToggle(m, emoji, s.Self.ID)
		if applyErr != nil {
			rejected = applyErr
			return nil
		}

		targets, err := recipients(*s, conv)
		if err != nil {
			rejected = err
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
		if !conversationAllows(s, convID, peer) {
			return nil
		}
		idx := messageIndex(s, convID, r.MessageID)
		if idx < 0 {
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
