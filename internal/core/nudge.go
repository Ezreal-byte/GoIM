package core

import (
	"errors"
	"time"

	"goim/internal/domain"
	ipmsgproto "goim/internal/ipmsg"
	"goim/internal/neiwangtong"
)

const nudgeCooldown = 5 * time.Second

func (n *Node) sendNudge(conversationID, peerID string) error {
	s := n.snapshot(false)
	if peerID == "" && conversationID != "" {
		conv := s.Conversation(conversationID)
		if conv.Kind != "direct" {
			return errors.New("仅单聊支持发送窗口抖动")
		}
		peerID = conv.PeerID
	}
	if peerID == "" {
		return errors.New("请选择要发送窗口抖动的联系人")
	}
	peer := s.Peer(peerID)
	if peer.ID == "" {
		return errors.New("未找到该联系人")
	}
	if reason := s.DirectReadOnlyReason(peer); reason != "" {
		return errors.New(reason)
	}
	if !peer.Online {
		return errors.New("对方当前不在线")
	}
	if !peer.NudgeSupported {
		return errors.New("对方暂不支持窗口抖动")
	}

	now := time.Now()
	n.mu.Lock()
	if n.nudgeSentAt == nil {
		n.nudgeSentAt = make(map[string]time.Time)
	}
	if last := n.nudgeSentAt[peer.ID]; !last.IsZero() && now.Sub(last) < nudgeCooldown {
		n.mu.Unlock()
		return errors.New("发送窗口抖动过于频繁，请稍后再试")
	}
	var pc *peerConn
	var wireID string
	var nwt *neiwangtong.Service
	var legacy *ipmsgproto.Service
	if peer.Transport == domain.TransportGoIM {
		pc = n.connections[peer.ID]
	} else if peer.Transport == transportNWT {
		nwt = n.neiwangtong
		wireID = wireCompatibilityID(&n.data, peer.ID, transportNWT)
	} else if peer.Transport == legacyIPMSG {
		legacy = n.legacy
		wireID = wireCompatibilityID(&n.data, peer.ID, legacyIPMSG)
	}
	n.mu.Unlock()

	if conversationID == "" {
		conversationID = directID(s.Self.ID, peer.ID)
	}

	switch peer.Transport {
	case domain.TransportGoIM:
		if pc == nil {
			return errors.New("对方当前不在线")
		}
		if err := pc.send(envelope{ID: newID(), Type: "nudge", Target: conversationID}); err != nil {
			return err
		}
	case transportNWT:
		if nwt == nil || wireID == "" {
			return errors.New("内网通互通服务未连接")
		}
		if err := nwt.SendFlashScreen(wireID); err != nil {
			return err
		}
	case legacyIPMSG:
		if legacy == nil || wireID == "" {
			return errors.New("飞鸽／飞秋互通服务尚未就绪")
		}
		if err := legacy.SendNudge(wireID); err != nil {
			return err
		}
	default:
		return errors.New("对方暂不支持窗口抖动")
	}

	n.mu.Lock()
	n.nudgeSentAt[peer.ID] = now
	n.mu.Unlock()

	return n.durable(func(p *persisted) []pending {
		convID := ensureDirect(&p.State, peer)
		addMessageState(&p.State, domain.Message{
			ID:             newID(),
			ConversationID: convID,
			SenderID:       p.State.Self.ID,
			Kind:           "system",
			Text:           "你发送了一个窗口抖动",
			CreatedAt:      now,
			Status:         "sent",
		})
		return nil
	})
}

func (n *Node) receiveGoIMNudge(peerID string) error {
	return n.recordIncomingNudge(peerID)
}

func (n *Node) receiveNeiwangtongNudge(wirePeerID string) {
	n.mu.Lock()
	peer := n.compatibilitySenderLocked(transportNWT, wirePeerID)
	n.mu.Unlock()
	if peer.ID == "" {
		return
	}
	_ = n.recordIncomingNudge(peer.ID)
}

func (n *Node) receiveLegacyNudge(wirePeerID string) {
	n.mu.Lock()
	peer := n.compatibilitySenderLocked(legacyIPMSG, wirePeerID)
	n.mu.Unlock()
	if peer.ID == "" {
		return
	}
	_ = n.recordIncomingNudge(peer.ID)
}

func (n *Node) recordIncomingNudge(peerID string) error {
	if peerID == "" {
		return nil
	}
	now := time.Now()
	n.mu.Lock()
	if n.nudgeRecvAt == nil {
		n.nudgeRecvAt = make(map[string]time.Time)
	}
	if last := n.nudgeRecvAt[peerID]; !last.IsZero() && now.Sub(last) < nudgeCooldown {
		n.mu.Unlock()
		return nil
	}
	n.nudgeRecvAt[peerID] = now
	n.mu.Unlock()

	var convID string
	var muted bool
	err := n.durableFromReader(func(p *persisted) []pending {
		s := &p.State
		peer, ok := s.LookupPeer(peerID)
		if !ok {
			return nil
		}
		convID = ensureDirect(s, peer)
		muted = s.Conversation(convID).Muted
		addMessageState(s, domain.Message{
			ID:             newID(),
			ConversationID: convID,
			SenderID:       peer.ID,
			Kind:           "system",
			Text:           "对方发送了一个窗口抖动",
			CreatedAt:      now,
			Status:         "delivered",
		})
		return nil
	})
	if err != nil || convID == "" {
		return err
	}
	if !muted {
		n.mu.Lock()
		n.nudgeEventSeq++
		n.nudgeEvent = domain.NudgeEvent{
			Sequence:       n.nudgeEventSeq,
			ConversationID: convID,
			FromID:         peerID,
		}
		n.mu.Unlock()
		n.signal()
	}
	return nil
}
