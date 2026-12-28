package core

import (
	"sort"
	"time"

	"goim/internal/domain"
)

const (
	typingSendThrottle = 3 * time.Second
	typingReceiveTTL   = 5 * time.Second
)

func (n *Node) reportTyping(conversationID string, active bool) error {
	now := time.Now()
	n.mu.Lock()
	if n.closing || n.data.State.Locked {
		n.mu.Unlock()
		return nil
	}
	conv := n.data.State.Conversation(conversationID)
	if conv.ID == "" || conv.Kind != "direct" || conv.PeerID == "" {
		n.mu.Unlock()
		return nil
	}
	peer := n.data.State.Peer(conv.PeerID)
	if peer.ID == "" || !peer.Online {
		if !active && n.typingSentActive != nil {
			delete(n.typingSentActive, conv.PeerID)
		}
		n.mu.Unlock()
		return nil
	}
	canGoIM := peer.Transport == domain.TransportGoIM && peer.TypingSupported
	canFeiQ := peer.Transport == legacyIPMSG && peer.ClientType == domain.ClientFeiQ
	if !canGoIM && !canFeiQ {
		n.mu.Unlock()
		return nil
	}
	if n.typingSentAt == nil {
		n.typingSentAt = make(map[string]time.Time)
	}
	if n.typingSentActive == nil {
		n.typingSentActive = make(map[string]bool)
	}
	if active {
		if n.typingSentActive[peer.ID] && now.Sub(n.typingSentAt[peer.ID]) < typingSendThrottle {
			n.mu.Unlock()
			return nil
		}
		n.typingSentActive[peer.ID] = true
		n.typingSentAt[peer.ID] = now
	} else {
		if !n.typingSentActive[peer.ID] {
			n.mu.Unlock()
			return nil
		}
		n.typingSentActive[peer.ID] = false
	}
	n.queueTypingLocked(peer, active)
	n.mu.Unlock()
	return nil
}

// Only one writer runs per peer. A pending start can be replaced by a stop
// while a previous write is blocked, without delaying other conversations.
type typingWriter struct{ next func() }

func (n *Node) queueTypingLocked(peer domain.Peer, active bool) {
	if n.closing {
		return
	}
	var send func()
	if peer.Transport == legacyIPMSG {
		legacy, wire := n.legacy, wireCompatibilityID(&n.data, peer.ID, legacyIPMSG)
		if legacy == nil || wire == "" {
			return
		}
		send = func() { _ = legacy.SendTyping(wire, active) }
	} else {
		pc := n.connections[peer.ID]
		if pc == nil {
			return
		}
		status := "stop"
		if active {
			status = "start"
		}
		send = func() { _ = pc.send(envelope{Type: "typing", Status: status}) }
	}
	if n.typingWriters == nil {
		n.typingWriters = make(map[string]*typingWriter)
	}
	if w := n.typingWriters[peer.ID]; w != nil {
		w.next = send
		return
	}
	w := &typingWriter{next: send}
	n.typingWriters[peer.ID] = w
	n.workers.Add(1)
	go n.writeTyping(peer.ID, w)
}

func (n *Node) writeTyping(id string, w *typingWriter) {
	defer n.workers.Done()
	for {
		n.mu.Lock()
		send := w.next
		w.next = nil
		if n.closing || send == nil {
			delete(n.typingWriters, id)
			n.mu.Unlock()
			return
		}
		n.mu.Unlock()
		send()
	}
}

func (n *Node) receiveTyping(peerID string, active bool) {
	n.receiveTypingFrom(peerID, active, nil)
}

func (n *Node) receiveTypingFrom(peerID string, active bool, source *peerConn) {
	n.mu.Lock()
	if source == nil || n.connections[peerID] == source {
		n.updateTypingLocked(peerID, active)
	}
	n.mu.Unlock()
}

// Validate the source and update the timer under the same lock as route changes.
func (n *Node) updateTypingLocked(peerID string, active bool) {
	if peerID == "" || n.closing || n.data.State.Locked || peerID == n.data.State.Self.ID {
		return
	}
	now := time.Now()
	if n.typingIncoming == nil {
		n.typingIncoming = make(map[string]time.Time)
	}
	changed := false
	if active {
		prev, existed := n.typingIncoming[peerID]
		n.typingIncoming[peerID] = now.Add(typingReceiveTTL)
		if !existed || !prev.After(now) {
			changed = true
		}
	} else {
		if _, existed := n.typingIncoming[peerID]; existed {
			delete(n.typingIncoming, peerID)
			changed = true
		}
	}
	n.rescheduleTypingTimerLocked(now)
	if changed {
		n.data.State.Revision++
		n.signal()
	}
}

func (n *Node) clearTypingPeer(peerID string) {
	n.receiveTyping(peerID, false)
}

func (n *Node) resetTypingPeerLocked(id string) {
	if _, ok := n.typingIncoming[id]; ok {
		delete(n.typingIncoming, id)
		n.data.State.Revision++
		n.signal()
		n.rescheduleTypingTimerLocked(time.Now())
	}
	delete(n.typingSentAt, id)
	delete(n.typingSentActive, id)
	if w := n.typingWriters[id]; w != nil {
		w.next = nil
	}
}

func (n *Node) clearAllTypingLocked() {
	for id, active := range n.typingSentActive {
		if active {
			n.queueTypingLocked(n.data.State.Peer(id), false)
		}
	}
	clear(n.typingSentAt)
	clear(n.typingIncoming)
	clear(n.typingSentActive)
	if n.typingExpiryTimer != nil {
		n.typingExpiryTimer.Stop()
		n.typingExpiryTimer = nil
	}
}

func (n *Node) rescheduleTypingTimerLocked(now time.Time) {
	if n.typingExpiryTimer != nil {
		n.typingExpiryTimer.Stop()
		n.typingExpiryTimer = nil
	}
	if n.closing || len(n.typingIncoming) == 0 {
		return
	}
	var earliest time.Time
	for _, exp := range n.typingIncoming {
		if earliest.IsZero() || exp.Before(earliest) {
			earliest = exp
		}
	}
	wait := earliest.Sub(now)
	if wait < 10*time.Millisecond {
		wait = 10 * time.Millisecond
	}
	n.typingExpiryTimer = time.AfterFunc(wait, n.expireTypingPeers)
}

func (n *Node) expireTypingPeers() {
	now := time.Now()
	n.mu.Lock()
	if n.closing {
		n.mu.Unlock()
		return
	}
	changed := false
	for peerID, exp := range n.typingIncoming {
		if !exp.After(now) {
			delete(n.typingIncoming, peerID)
			changed = true
		}
	}
	n.rescheduleTypingTimerLocked(now)
	if changed {
		n.data.State.Revision++
	}
	n.mu.Unlock()
	if changed {
		n.signal()
	}
}

func (n *Node) activeTypingPeersLocked(now time.Time) []string {
	if len(n.typingIncoming) == 0 {
		return nil
	}
	var out []string
	for peerID, exp := range n.typingIncoming {
		if exp.After(now) {
			out = append(out, peerID)
		}
	}
	sort.Strings(out)
	return out
}
