package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

func TestReactionBeforeMessageSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	n := testNodeAt(t, "receiver", dir)
	sender := testNode(t, "sender")
	connectNodes(t, n, sender)
	peer := sender.Snapshot().Self.ID
	self := n.Snapshot().Self.ID
	conv := directID(self, peer)
	id := newID()
	r := &wireMessageReaction{ConversationID: conv, MessageID: id, Emoji: "👍", Action: "add"}
	if err := n.receive(peer, envelope{ID: newID(), Type: "message_reaction", Reaction: r}); err != nil {
		t.Fatal(err)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	n = testNodeAt(t, "receiver", dir)
	m := domain.Message{ID: id, ConversationID: conv, Kind: "text", SenderID: peer, Text: "原消息",
		Reactions: []domain.MessageReaction{{Emoji: "👍", PeerIDs: []string{self}}, {Emoji: "abc", PeerIDs: []string{peer}}}}
	if err := n.receiveMessage(peer, envelope{Message: m}); err != nil {
		t.Fatal(err)
	}
	got := n.Snapshot().ChatMessages(conv)
	if len(got) != 1 || len(got[0].Reactions) != 1 || !slices.Equal(got[0].Reactions[0].PeerIDs, []string{peer}) {
		t.Fatalf("unexpected reaction attribution: %+v", got)
	}
	for _, bad := range []string{"abc", "❤x", "🐾", "\x01", "👍👍"} {
		r.Emoji = bad
		if n.receiveMessageReaction(peer, envelope{Reaction: r}) == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestPendingReactionLimitExpiryAndRemoval(t *testing.T) {
	var p persisted
	r := pendingReaction{ConversationID: "c", PeerID: "p", Emoji: "👍", Expires: time.Now().Add(time.Hour)}
	for i := range maxPendingReactions + 1 {
		r.MessageID = fmt.Sprint(i)
		p.deferReaction(r, "add")
	}
	if len(p.PendingReactions) != maxPendingReactions || p.PendingReactions[0].MessageID != "1" {
		t.Fatal("queue limit")
	}
	p.PendingReactions[0].Expires = time.Time{}
	p.deferReaction(r, "remove")
	if len(p.PendingReactions) != maxPendingReactions-2 {
		t.Fatal("expiry or cancellation")
	}
	p.forgetPendingReactions("c", "")
	if len(p.PendingReactions) != 0 {
		t.Fatal("pending reactions survived clear")
	}
}

func TestRelayReactionWithUnknownCapabilitiesAndFollowingText(t *testing.T) {
	hub, a, b, id := relayTestGroup(t)
	conv := "group:" + id
	aid, bid := a.Snapshot().Self.ID, b.Snapshot().Self.ID
	if err := a.change(func(s *domain.State) { s.Peers[peerIndex(s, bid)].ReactionSupported = false }); err != nil {
		t.Fatal(err)
	}
	if err := a.sendText(conv, "before"); err != nil {
		t.Fatal(err)
	}
	mid := a.Snapshot().ChatMessages(conv)[0].ID
	if err := a.toggleMessageReaction(conv, mid, "👍"); err != nil {
		t.Fatal(err)
	}
	if err := a.sendText(conv, "after"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "relay delivers reaction and later text", func() bool {
		got := b.Snapshot().ChatMessages(conv)
		return len(got) == 2 && len(got[0].Reactions) == 1 && got[1].Text == "after"
	})
	eventually(t, "relay acknowledgements", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, p := range a.data.Outbox {
			if p.PeerID == bid {
				return false
			}
		}
		return true
	})
	for _, other := range []string{"group:another", directID(aid, bid)} {
		if relayGroupAllows(hub.Snapshot(), aid, bid, envelope{Type: "message_reaction", Reaction: &wireMessageReaction{ConversationID: other}}) {
			t.Fatal("unrelated relay permitted")
		}
	}
}

func TestOwnershipHandoffCarriesCollabAndClearedHistoryRecall(t *testing.T) {
	owner, next, c, id := setupThreePeerRobotGroup(t)
	conv := "group:" + id
	if err := owner.execute(domain.Command{Kind: domain.SaveDraft, ConversationID: conv, Text: "draft"}); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"first", "second"} {
		if err := owner.setGroupAnnouncement(id, content, content == "second"); err != nil {
			t.Fatal(err)
		}
	}
	if owner.Snapshot().Conversation(conv).Draft != "draft" {
		t.Fatal("announcement erased draft")
	}
	mid := owner.Snapshot().ChatMessages(conv)[0].ID
	if err := owner.pinGroupMessage(conv, mid); err != nil {
		t.Fatal(err)
	}
	old := owner.Snapshot()
	stale := owner.buildSignedGroupCollab(old.Group(id), old.GroupCollabFor(id))
	if err := owner.manageGroup(domain.Command{Kind: domain.TransferOwner, GroupID: id, PeerID: next.Snapshot().Self.ID}); err != nil {
		t.Fatal(err)
	}
	if owner.setGroupAnnouncement(id, "during transfer", false) == nil {
		t.Fatal("edit during handoff")
	}
	var invite string
	eventually(t, "ownership invitation", func() bool {
		for _, inv := range next.Snapshot().Invitations {
			if inv.Kind == "ownership" && inv.Status == "pending" {
				invite = inv.ID
				return true
			}
		}
		return false
	})
	if err := next.answerInvite(invite, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "new owner reissues collaboration state", func() bool {
		for _, node := range []*Node{owner, next, c} {
			s := node.Snapshot()
			entry := s.GroupCollabFor(id)
			if s.Group(id).OwnerID != next.Snapshot().Self.ID || entry.Revision != 1 || entry.Announcement == nil || entry.Announcement.Content != "second" || len(entry.Pins) != 1 {
				return false
			}
		}
		return true
	})
	if err := c.receiveGroupCollab(old.Self.ID, envelope{GroupCollab: stale}); err == nil {
		t.Fatal("stale owner snapshot accepted")
	}
	if err := next.clearConversationHistory(conv); err != nil {
		t.Fatal(err)
	}
	if len(next.Snapshot().GroupCollabFor(id).Pins) != 1 {
		t.Fatal("clearing local history removed a global pin")
	}
	recall := envelope{ID: newID(), Message: domain.Message{ID: mid, ConversationID: conv, SenderID: c.Snapshot().Self.ID}}
	if err := next.receiveMessageRecall(recall.Message.SenderID, recall); err != nil {
		t.Fatal(err)
	}
	if len(next.Snapshot().GroupCollabFor(id).Pins) != 1 {
		t.Fatal("another sender removed pin")
	}
	recall.Message.SenderID = old.Self.ID
	if err := next.receiveMessageRecall(old.Self.ID, recall); err != nil {
		t.Fatal(err)
	}
	eventually(t, "recall propagated after history wipe", func() bool { return len(c.Snapshot().GroupCollabFor(id).Pins) == 0 })
}

func TestNativeInvitationAnnouncementVersionAndPresence(t *testing.T) {
	n := testNode(t, "native")
	const peer = "aaaa1111bbbb2222cccc3333dddd4444"
	n.receiveNeiwangtongPeer(neiwangtong.Peer{ID: peer, Name: "peer", Online: true, Version: "3.4.3055"})
	if err := n.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: false}); err != nil {
		t.Fatal(err)
	}
	info := neiwangtong.GroupInviteInfo{ID: newID(), Name: "群", OwnerID: peer, InfoVersion: 3, MembersVersion: 2, AnnouncementPresent: true, Announcement: "A<&>\r\nB\x01"}
	gid := nativeGroupID(info.ID)
	n.receiveNeiwangtongGroupInvite(peer, info)
	if n.Snapshot().GroupCollabFor(gid).Announcement != nil {
		t.Fatal("published before consent")
	}
	for _, inv := range n.Snapshot().Invitations {
		if inv.GroupID == gid {
			if err := n.answerInvite(inv.ID, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func() {
		t.Helper()
		if a := n.Snapshot().GroupCollabFor(gid).Announcement; a == nil || a.Content != "A<&>\nB" {
			t.Fatalf("unexpected announcement %+v", a)
		}
	}
	check()
	info.Announcement, info.AnnouncementPresent, info.InfoVersion = "", false, 4
	n.receiveNeiwangtongGroupInfo(peer, info)
	check()
	info.AnnouncementPresent = true
	info.InfoVersion = 2
	n.receiveNeiwangtongGroupInfo(peer, info)
	check()
	info.InfoVersion = 4
	n.receiveNeiwangtongGroupQueryReply(peer, neiwangtong.GroupQueryReply{Kind: neiwangtong.CmdGroupReqInfoRsp, Ret: neiwangtong.GroupQueryOK, GroupID: info.ID, Info: &info})
	if n.Snapshot().GroupCollabFor(gid).Announcement != nil {
		t.Fatal("explicit clear ignored")
	}
	info.Announcement = "conflict"
	n.receiveNeiwangtongGroupInfo(peer, info)
	if n.Snapshot().GroupCollabFor(gid).Announcement != nil {
		t.Fatal("same version conflict")
	}
	info.InfoVersion++
	info.Announcement = strings.Repeat("\x01中", 1100)
	n.receiveNeiwangtongGroupInfo(peer, info)
	if got := n.Snapshot().GroupCollabFor(gid).Announcement; got == nil || got.Content != strings.Repeat("中", domain.MaxGroupAnnouncementRunes) {
		t.Fatal("native truncation")
	}
}

func TestTypingExpiryRefreshAndLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := &Node{updates: make(chan struct{}, 1)}
		assertTyping := func(want bool) {
			t.Helper()
			synctest.Wait()
			n.mu.Lock()
			defer n.mu.Unlock()
			if (len(n.typingIncoming) == 1) != want || (n.typingExpiryTimer != nil) != want {
				t.Fatalf("active=%d timer=%v, want typing=%v", len(n.typingIncoming), n.typingExpiryTimer != nil, want)
			}
		}
		n.receiveTyping("peer", true)
		time.Sleep(4 * time.Second)
		n.receiveTyping("peer", true)
		time.Sleep(2 * time.Second)
		assertTyping(true)
		time.Sleep(typingReceiveTTL)
		assertTyping(false)
		n.mu.Lock()
		n.data.State.Locked = true
		n.mu.Unlock()
		n.receiveTyping("peer", true)
		assertTyping(false)
	})
}

func TestClearHistoryRetainsDeliveriesAndSharedCollab(t *testing.T) {
	p := persisted{
		MessageTargets:   map[string][]string{"mine": {"p"}, "other": {"p"}},
		Outbox:           map[string]pending{"work": {PeerID: "p", Envelope: envelope{Type: "message", Message: domain.Message{ID: "mine"}}}},
		PendingReactions: []pendingReaction{{ConversationID: "group:g", MessageID: "unseen"}},
	}
	s := &p.State
	s.Messages = []domain.Message{{ID: "mine", ConversationID: "group:g"}, {ID: "other", ConversationID: "other"}}
	s.GroupCollab = []domain.GroupCollab{{GroupID: "g", Revision: 5, Announcement: &domain.GroupAnnouncement{Content: "keep"}, Pins: []domain.GroupPinnedMessage{{MessageID: "mine", LocalOnly: true}, {MessageID: "shared"}}}}
	s.Files = []domain.File{{ID: "f"}}
	s.Transfers = []domain.Transfer{{ID: "t", ConversationID: "group:g", Status: "transferring"}}
	clearLocalHistory(&p, "group:g")
	entry := s.GroupCollabFor("g")
	if len(entry.Pins) != 1 || entry.Pins[0].MessageID != "shared" || entry.Announcement == nil || entry.Revision != 5 {
		t.Fatal("collaboration metadata changed")
	}
	if len(p.PendingReactions) != 0 || len(s.Messages) != 1 || s.Messages[0].ID != "other" || len(p.MessageTargets) != 1 || len(p.MessageTargets["other"]) != 1 {
		t.Fatal("wrong history cleanup scope")
	}
	if len(p.Outbox) != 1 || len(s.Files) != 1 || len(s.Transfers) != 1 || s.Transfers[0].Status != "transferring" {
		t.Fatal("pending work lost")
	}
}

func TestUnnegotiatedOutboxCoalescesAndSurvivesUntilHello(t *testing.T) {
	n := testNode(t, "offline")
	peer := "pending"
	next := func(action string) pending {
		return pending{PeerID: peer, Envelope: envelope{Type: "message_reaction", Reaction: &wireMessageReaction{ConversationID: "direct", MessageID: "m", Emoji: "👍", Action: action}}}
	}
	err := n.durable(func(p *persisted) []pending {
		p.State.Peers = append(p.State.Peers, domain.Peer{ID: peer})
		return []pending{next("add"), next("remove")}
	})
	if err != nil {
		t.Fatal(err)
	}
	var seq uint64
	n.deliverPeerOutbox(peer, &seq)
	n.mu.Lock()
	if len(n.data.Outbox) != 1 {
		n.mu.Unlock()
		t.Fatal("unknown support discarded state")
	}
	for _, item := range n.data.Outbox {
		if item.Envelope.Reaction.Action != "remove" {
			n.mu.Unlock()
			t.Fatal("stale toggle")
		}
	}
	n.data.CapabilitiesKnown[peer] = true
	n.mu.Unlock()
	n.deliverPeerOutbox(peer, &seq)
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.data.Outbox) != 0 {
		t.Fatal("confirmed legacy peer retains unsupported frame")
	}
}
