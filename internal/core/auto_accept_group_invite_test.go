package core

import (
	"testing"
	"time"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

func TestAutoAcceptGroupInvitesDefaultRequiresConfirmationAndPersists(t *testing.T) {
	dir := t.TempDir()
	n := testNodeAt(t, "甲", dir)
	if n.Snapshot().Settings.AutoAcceptGroupInvites {
		t.Fatal("AutoAcceptGroupInvites should default to false")
	}
	if err := n.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: true}); err != nil {
		t.Fatal(err)
	}
	if !n.Snapshot().Settings.AutoAcceptGroupInvites {
		t.Fatal("AutoAcceptGroupInvites did not persist to state")
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := testNodeAt(t, "甲", dir)
	if !reopened.Snapshot().Settings.AutoAcceptGroupInvites {
		t.Fatal("AutoAcceptGroupInvites did not survive restart")
	}
}

func TestAutoAcceptGroupInvitesJoinsGoIMGroupAndKeepsOwnershipManual(t *testing.T) {
	a, b, c := testNode(t, "甲"), testNode(t, "乙"), testNode(t, "丙")
	connectNodes(t, a, b)
	connectNodes(t, a, c)

	// 1. Default (disabled): invite remains pending until B confirms.
	if err := a.execute(domain.Command{Kind: domain.CreateGroup, Name: "默认确认群", IDs: []string{b.Snapshot().Self.ID, c.Snapshot().Self.ID}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "default invite stays pending", func() bool {
		for _, v := range b.Snapshot().Invitations {
			if v.GroupName == "默认确认群" && v.Kind == "join" && v.Status == "pending" {
				return true
			}
		}
		return false
	})
	for _, g := range b.Snapshot().Groups {
		if g.Name == "默认确认群" && contains(g.Members, b.Snapshot().Self.ID) {
			t.Fatal("default setting should not auto-join invited group")
		}
	}

	// 2. Enable AutoAcceptGroupInvites on B: new invite auto-joins without confirmation.
	if err := b.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: true}); err != nil {
		t.Fatal(err)
	}
	if err := a.execute(domain.Command{Kind: domain.CreateGroup, Name: "自动入群测试", IDs: []string{b.Snapshot().Self.ID, c.Snapshot().Self.ID}}); err != nil {
		t.Fatal(err)
	}
	var autoGroupID string
	eventually(t, "B automatically joins group on both nodes", func() bool {
		for _, g := range a.Snapshot().Groups {
			if g.Name == "自动入群测试" && contains(g.Members, b.Snapshot().Self.ID) {
				autoGroupID = g.ID
				bg := b.Snapshot().Group(g.ID)
				return contains(bg.Members, b.Snapshot().Self.ID) && b.Snapshot().Conversation("group:"+g.ID).ID != ""
			}
		}
		return false
	})
	for _, v := range b.Snapshot().Invitations {
		if v.GroupID == autoGroupID && v.Kind == "join" && v.Status == "pending" {
			t.Fatalf("auto-accepted join invitation remained pending: %+v", v)
		}
	}

	// 3. Ownership transfer MUST still require manual confirmation even when AutoAcceptGroupInvites is on.
	if err := a.manageGroup(domain.Command{Kind: domain.TransferOwner, GroupID: autoGroupID, PeerID: b.Snapshot().Self.ID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "ownership offer stays pending", func() bool {
		for _, v := range b.Snapshot().Invitations {
			if v.GroupID == autoGroupID && v.Kind == "ownership" && v.Status == "pending" {
				return true
			}
		}
		return false
	})
	time.Sleep(150 * time.Millisecond)
	if a.Snapshot().Group(autoGroupID).OwnerID != a.Snapshot().Self.ID {
		t.Fatal("ownership transfer must not auto-accept")
	}
}

func TestAutoAcceptGroupInvitesJoinsNativeNeiwangtongGroup(t *testing.T) {
	n := testNode(t, "乙")
	const ownerWire = "10000000000000000000000000000001"
	n.receiveNeiwangtongPeer(neiwangtong.Peer{ID: ownerWire, Name: "内网通群主", Online: true})
	if err := n.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: true}); err != nil {
		t.Fatal(err)
	}

	selfNative := keyIDFromNative(nativeIDForGoIM(n.Snapshot().Self.ID))
	// Explicit 3000 invite auto-joins immediately.
	n.receiveNeiwangtongGroupInvite(ownerWire, neiwangtong.GroupInviteInfo{
		ID:      "wire-grp-explicit",
		Name:    "内网通直邀群",
		OwnerID: ownerWire,
	})
	expID := nativeGroupID("wire-grp-explicit")
	snap := n.Snapshot()
	if g := snap.Group(expID); g.ID == "" || !contains(g.Members, snap.Self.ID) || snap.Conversation("group:"+expID).ID == "" {
		t.Fatalf("explicit native group invite did not auto-join: %+v", g)
	}
	for _, inv := range snap.Invitations {
		if inv.GroupID == expID && inv.Status == "pending" {
			t.Fatalf("explicit native invite left pending entry: %+v", inv)
		}
	}

	// Roster-based invite auto-joins immediately.
	n.receiveNeiwangtongGroupRoster(ownerWire, neiwangtong.GroupRoster{
		ID:             "wire-grp-roster",
		Name:           "内网通名册群",
		OwnerID:        ownerWire,
		InfoVersion:    2,
		MembersVersion: 2,
		Members: []neiwangtong.GroupMember{
			{ID: ownerWire, Name: "内网通群主"},
			{ID: selfNative, Name: "乙"},
		},
	})
	rosID := nativeGroupID("wire-grp-roster")
	snap = n.Snapshot()
	if g := snap.Group(rosID); g.ID == "" || !contains(g.Members, snap.Self.ID) || snap.Conversation("group:"+rosID).ID == "" {
		t.Fatalf("roster native group invite did not auto-join: %+v", g)
	}
	for _, inv := range snap.Invitations {
		if inv.GroupID == rosID && inv.Status == "pending" {
			t.Fatalf("roster native invite left pending entry: %+v", inv)
		}
	}
}
