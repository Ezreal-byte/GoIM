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
	legacy := n.legacy
	wireID := ""
	if canFeiQ {
		wireID = wireCompatibilityID(&n.data, peer.ID, legacyIPMSG)
	}
	n.mu.Unlock()

	if canGoIM {
		status := "stop"
		if active {
			status = "start"
		}
		peerID := peer.ID
		n.async(func() {
			_ = n.send(peerID, envelope{Type: "typing", Status: status})
		})
		return nil
	}
	if canFeiQ && legacy != nil && wireID != "" {
		n.async(func() {
			_ = legacy.SendTyping(wireID, active)
		})
	}
	return nil
}

func (n *Node) receiveTyping(peerID string, active bool) {
	if peerID == "" {
		return
	}
	now := time.Now()
	n.mu.Lock()
	if n.closing || peerID == n.data.State.Self.ID {
		n.mu.Unlock()
		return
	}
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
	}
	n.mu.Unlock()
	if changed {
		n.signal()
	}
}

func (n *Node) clearTypingPeer(peerID string) {
	n.receiveTyping(peerID, false)
}

func (n *Node) clearAllTypingLocked() {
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
