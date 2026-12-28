package core

import (
	"slices"
	"testing"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

func TestRemovedMemberHistoricalReactionSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	a := testNodeAt(t, "owner", dir)
	b := testNode(t, "member")
	c := testNode(t, "third")
	id := createTestGroup(t, a, b, c)
	conv := "group:" + id
	if err := a.sendText(conv, "release"); err != nil {
		t.Fatal(err)
	}
	mid := a.Snapshot().ChatMessages(conv)[0].ID
	eventually(t, "text", func() bool { return len(b.Snapshot().ChatMessages(conv)) > 0 })
	if err := b.toggleMessageReaction(conv, mid, "👍"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "reaction", func() bool { return len(a.Snapshot().ChatMessages(conv)[0].Reactions) == 1 })
	if err := a.manageGroup(domain.Command{Kind: domain.RemoveMember, GroupID: id, PeerID: b.Snapshot().Self.ID}); err != nil {
		t.Fatal(err)
	}
	before := a.Snapshot().ChatMessages(conv)[0].Reactions
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	n := testNodeAt(t, "owner", dir)
	after := n.Snapshot().ChatMessages(conv)[0].Reactions
	if len(before) != 1 || len(after) != 1 || !slices.Equal(after[0].PeerIDs, []string{b.Snapshot().Self.ID}) {
		t.Errorf("before=%d after=%d", len(before), len(after))
	}
}
func TestHiddenConversationKeepsEarlyReaction(t *testing.T) {
	a, b, c, gid := setupThreePeerRobotGroup(t)
	conv := "group:" + gid
	if err := a.deleteConversation(conv); err != nil {
		t.Fatal(err)
	}
	mid := newID()
	bid, cid := b.Snapshot().Self.ID, c.Snapshot().Self.ID
	e := envelope{ID: newID(), Type: "message_reaction", Reaction: &wireMessageReaction{ConversationID: conv, MessageID: mid, Emoji: "👍", Action: "add"}}
	if err := a.receive(cid, e); err != nil {
		t.Fatal(err)
	}
	if err := a.receiveMessage(bid, envelope{Message: domain.Message{ID: mid, SenderID: bid, Kind: "text", Text: "hello", ConversationID: conv}}); err != nil {
		t.Fatal(err)
	}
	if err := a.receive(cid, e); err != nil {
		t.Fatal(err)
	}
	s := a.Snapshot()
	if len(s.ChatMessages(conv)[0].Reactions) != 1 || s.Conversation(conv).Hidden {
		t.Errorf("missing reaction, hidden=%v", s.Conversation(conv).Hidden)
	}
}

func TestNativePendingInviteVersions(t *testing.T) {
	const owner = "10000000000000000000000000000001"
	for _, scenario := range []string{"invite", "roster", "clear", "decline", "unversioned", "kick", "auto", "kickBeforeRoster"} {
		t.Run(scenario, func(t *testing.T) {
			n := testNode(t, "member")
			n.receiveNeiwangtongPeer(neiwangtong.Peer{ID: owner, Name: "owner", Online: true, Version: "3.4.3055"})
			self := keyIDFromNative(nativeIDForGoIM(n.Snapshot().Self.ID))
			r := neiwangtong.GroupRoster{ID: newID(), OwnerID: owner, MembersVersion: 2, InfoVersion: 3, Name: "group",
				Members: []neiwangtong.GroupMember{{ID: owner, Name: "owner"}, {ID: self, Name: "member"}}, Announcement: "notice", AnnouncementPresent: true}
			id := nativeGroupID(r.ID)
			if scenario == "unversioned" {
				r.MembersVersion = 0
			}
			if scenario == "roster" {
				n.receiveNeiwangtongGroupRoster(owner, r)
			} else {
				n.receiveNeiwangtongGroupInvite(owner, r.InviteInfo())
			}
			if scenario != "unversioned" && scenario != "kickBeforeRoster" {
				r.MembersVersion++
				r.InfoVersion++
				r.Announcement, r.AnnouncementPresent = "", false
				n.receiveNeiwangtongGroupRoster(owner, r)
			}
			switch scenario {
			case "decline", "unversioned":
				var invID string
				for _, inv := range n.Snapshot().Invitations {
					if inv.GroupID == id {
						invID = inv.ID
					}
				}
				if invID == "" {
					t.Fatal("missing invite")
				}
				if err := n.answerInvite(invID, false); err != nil {
					t.Fatal(err)
				}
			case "kick", "auto", "kickBeforeRoster":
				acceptPendingNativeGroupInvite(t, n, id)
				n.receiveNeiwangtongGroupDeparture(owner, r.ID, neiwangtong.CmdGroupKick)
				if !n.Snapshot().Group(id).Left {
					t.Fatal("kick ignored")
				}
				if scenario == "auto" {
					if err := n.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: true}); err != nil {
						t.Fatal(err)
					}
				}
			default:
				if scenario == "clear" {
					r.InfoVersion++
					r.AnnouncementPresent = true
					n.receiveNeiwangtongGroupInfo(owner, r.InviteInfo())
				}
				if n.Snapshot().GroupCollabFor(id).Announcement != nil {
					t.Fatal("published before consent")
				}
				acceptPendingNativeGroupInvite(t, n, id)
				ann := n.Snapshot().GroupCollabFor(id).Announcement
				if scenario == "clear" {
					if ann != nil {
						t.Fatal("explicit clear lost")
					}
				} else if ann == nil || ann.Content != "notice" {
					t.Fatalf("announcement lost: %+v", ann)
				}
				return
			}
			n.receiveNeiwangtongGroupInvite(owner, r.InviteInfo())
			n.receiveNeiwangtongGroupRoster(owner, r)
			s := n.Snapshot()
			if g := s.Group(id); g.ID != "" && !g.Left {
				t.Fatal("stale invitation restored membership")
			}
			for _, inv := range s.Invitations {
				if inv.GroupID == id && inv.Status == "pending" {
					t.Fatal("old invitation reopened")
				}
			}
			r.MembersVersion++
			n.receiveNeiwangtongGroupRoster(owner, r)
			if scenario != "auto" {
				acceptPendingNativeGroupInvite(t, n, id)
			}
			if g := n.Snapshot().Group(id); g.ID == "" || g.Left {
				t.Fatal("new invitation blocked")
			}
		})
	}
}

func TestCollabVersionNegotiationAfterHandoff(t *testing.T) {
	a, b, c, id := setupThreePeerRobotGroup(t)
	bid, cid := b.Snapshot().Self.ID, c.Snapshot().Self.ID
	if a.Snapshot().Peer(bid).GroupCollabVersion != groupCollabVersion {
		t.Fatal("missing negotiated version")
	}
	setVersion := func(n *Node, peer string, version uint8) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.data.State.Peers[peerIndex(&n.data.State, peer)].GroupCollabVersion = version
	}
	setVersion(a, bid, 0)
	if err := a.setGroupAnnouncement(id, "first", false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "v1 initial announcement", func() bool { return b.Snapshot().GroupCollabFor(id).Announcement != nil })
	transfer := domain.Command{Kind: domain.TransferOwner, GroupID: id, PeerID: bid}
	if err := a.manageGroup(transfer); err == nil {
		t.Fatal("offered handoff to unversioned collaborator")
	}
	setVersion(a, bid, groupCollabVersion)
	setVersion(b, cid, 0)
	if err := a.manageGroup(transfer); err != nil {
		t.Fatal(err)
	}
	var invite string
	eventually(t, "ownership invite", func() bool {
		for _, v := range b.Snapshot().Invitations {
			if v.Kind == "ownership" && v.Status == "pending" {
				invite = v.ID
				return true
			}
		}
		return false
	})
	if err := b.answerInvite(invite, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "new owner", func() bool { return c.Snapshot().Group(id).OwnerID == bid })
	if err := b.setGroupAnnouncement(id, "second", false); err != nil {
		t.Fatal(err)
	}
	if err := b.sendText("group:"+id, "next"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "old peer sees chat and incompatible frames retire", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, p := range b.data.Outbox {
			if p.PeerID == cid && p.Envelope.Type == "group_collab" {
				return false
			}
		}
		return len(c.Snapshot().ChatMessages("group:"+id)) > 0
	})
	if entry := c.Snapshot().GroupCollabFor(id); entry.Announcement != nil && entry.Announcement.Content == "second" {
		t.Fatal("sent incompatible snapshot")
	}
	setVersion(c, bid, 0)
	legacy := envelope{Type: "group_collab", ID: newID(), GroupCollab: &wireGroupCollab{GroupID: id, OwnerID: bid, Revision: 77}}
	if err := c.receive(bid, legacy); err != nil {
		t.Fatal(err)
	}
	if s := c.Snapshot(); s.GroupCollabFor(id).Revision == 77 || s.Notice != collabUpgradeNotice {
		t.Fatal("legacy frame must only prompt upgrade")
	}
	setVersion(c, bid, groupCollabVersion)
	setVersion(b, cid, groupCollabVersion)
	b.sendOwnedGroupCollabToPeer(cid)
	eventually(t, "catch up after upgrade", func() bool {
		a := c.Snapshot().GroupCollabFor(id).Announcement
		return a != nil && a.Content == "second"
	})
}
