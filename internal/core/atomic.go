package core

import (
	"context"
	"encoding/json"
	"net"
	"time"

	"goim/internal/domain"
)

// durable commits a visible state change and its outbound work together. Network
// writes happen only after the transaction succeeds, so recovery always has an
// outbox for every operation already shown to the user.
func (n *Node) durable(mutator func(*persisted) []pending) error {
	n.lockObserved()
	if n.closing {
		n.mu.Unlock()
		return context.Canceled
	}
	backup, _ := json.Marshal(n.data)
	previousNetwork := n.data.State.Settings.Network
	previousNotice := n.data.State.Notice
	deliveries := mutator(&n.data)
	if n.data.State.Notice != "" && n.data.State.Notice != previousNotice {
		n.data.State.NoticeSeq++
	}
	n.peerIdx = nil
	if next := n.data.State.Settings.PendingNetwork; next != "" {
		active := false
		for _, t := range n.data.State.Transfers {
			if t.Status == "preparing" || t.Status == "transferring" || t.Status == "verifying" {
				active = true
				break
			}
		}
		if !active {
			n.data.State.Settings.Network = next
			n.data.State.Settings.PendingNetwork = ""
			n.data.State.Notice = "已切换局域网接口"
		}
	}
	for i := range deliveries {
		if optionalGroupFrame(deliveries[i].Envelope.Type) {
			n.data.compactCollabQueue(deliveries[i])
		}
		n.data.NextSequence++
		deliveries[i].Sequence = n.data.NextSequence
		e := &deliveries[i].Envelope
		if e.ID == "" {
			e.ID = newID()
		}
		e.Version = protocolVersion
		n.data.Outbox[e.ID] = deliveries[i]
	}
	n.data.State.Revision++
	network := n.data.State.Settings.Network
	err := n.saveObservedLocked()
	if err == nil {
		n.compatDirty = false
		n.compatDirtySince = time.Time{}
		if n.compatSaveTimer != nil {
			n.compatSaveTimer.Stop()
			n.compatSaveTimer = nil
		}
	}
	if err != nil {
		var restored persisted
		_ = json.Unmarshal(backup, &restored)
		n.data = restored
		n.data.State.Error = "保存失败: " + err.Error()
	}
	if err == nil && n.discardIdleReceivePartialsLocked() {
		// The primary transaction already committed. If this housekeeping write
		// fails, startup replays its durable cleanup entries.
		if saveErr := saveStore(n.db, &n.data); saveErr != nil {
			n.data.State.Error = "保存失败: " + saveErr.Error()
		}
	}
	n.mu.Unlock()
	if err == nil && network != previousNetwork && n.listener != nil {
		if bound, ok := n.listener.Addr().(*net.TCPAddr); ok {
			ip := browserIP(bound, network).String()
			n.mu.Lock()
			if n.data.State.Settings.Network == network {
				n.localIP = ip
			}
			n.mu.Unlock()
		}
	}
	n.signal()
	if err != nil {
		return err
	}
	n.kickCompatibility()
	var flushed = make(map[string]bool)
	for _, d := range deliveries {
		if !flushed[d.PeerID] {
			flushed[d.PeerID] = true
			n.flushPeer(d.PeerID, false)
		}
	}
	return nil
}

// Reader and UI transactions both queue network writes after committing.
func (n *Node) durableFromReader(mutator func(*persisted) []pending) error {
	return n.durable(mutator)
}

func addMessageState(s *domain.State, m domain.Message) {
	s.Messages = append(s.Messages, m)
	if i := convIndex(s, m.ConversationID); i >= 0 {
		preview := m.Text
		if m.IsRobot() {
			preview = m.RobotPreview()
		}
		s.Conversations[i].Preview = preview
		s.Conversations[i].Hidden = false
		s.Conversations[i].UpdatedAt = m.CreatedAt
		if m.SenderID == s.Self.ID {
			if !m.IsRobot() && len(s.Conversations[i].DraftParts) == 0 {
				s.Conversations[i].Draft = ""
			}
		} else {
			s.Conversations[i].Unread++
		}
	}
}

// Only the last snapshot or toggled value matters. Bound work for peers that
// have never negotiated capabilities, without pruning normal messages.
func (p *persisted) compactCollabQueue(next pending) {
	e := next.Envelope
	count := 0
	var oldest pending
	for id, old := range p.Outbox {
		if old.PeerID != next.PeerID || old.Envelope.Type != e.Type {
			continue
		}
		if e.Type == "message_reaction" {
			a, b := e.Reaction, old.Envelope.Reaction
			if a != nil && b != nil && a.ConversationID == b.ConversationID && a.MessageID == b.MessageID && a.Emoji == b.Emoji {
				delete(p.Outbox, id)
				continue
			}
		} else if deliveryGroup(p, old) == deliveryGroup(p, next) {
			delete(p.Outbox, id)
			continue
		}
		if count == 0 || old.Sequence < oldest.Sequence {
			oldest = old
		}
		count++
	}
	if count >= maxPendingReactions && !p.CapabilitiesKnown[next.PeerID] {
		delete(p.Outbox, oldest.Envelope.ID)
	}
}
