package desktop

import "testing"

func TestSidebarConversationAndContactCardsUseCompactHeights(t *testing.T) {
	state := shellTestState(t)
	state.Invitations = nil
	state.Peers = state.Peers[:1]
	state.Groups[0].Members = []string{"self", "peer-a"}
	state.Groups[0].Pending = nil

	h := newShellTestHarnessAtSize(t, state, 1000, 700)
	conversation, ok := h.findHit(h.ui.convRowIDs["conv-group"])
	if !ok {
		t.Fatal("conversation card is not on screen")
	}
	if conversation.Bounds.Height != sidebarConversationHeight {
		t.Fatalf("conversation card height = %.1f, want %.1f",
			conversation.Bounds.Height, sidebarConversationHeight)
	}

	h.clickID(h.ui.ids.navContacts)
	h.settle()
	requireShellLayout(t, h.snapshot())

	self, ok := h.findHit(h.ui.ids.selfRow)
	if !ok {
		t.Fatal("self contact card is not on screen")
	}
	peer, ok := h.findHit(h.ui.peerRowIDs["peer-a"])
	if !ok {
		t.Fatal("contact card is not on screen")
	}
	group, ok := h.findHit(h.ui.convRowIDs["conv-group"])
	if !ok {
		t.Fatal("group contact card is not on screen")
	}
	if self.Bounds.Height != sidebarSelfHeight ||
		peer.Bounds.Height != sidebarContactHeight ||
		group.Bounds.Height != sidebarGroupHeight {
		t.Fatalf("card heights self=%.1f peer=%.1f group=%.1f, want %.1f/%.1f/%.1f",
			self.Bounds.Height, peer.Bounds.Height, group.Bounds.Height,
			sidebarSelfHeight, sidebarContactHeight, sidebarGroupHeight)
	}
}

func TestConversationFiltersNarrowSidebarList(t *testing.T) {
	state := shellTestState(t)
	state.Invitations = nil
	h := newShellTestHarnessAtSize(t, state, 1200, 760)
	h.clickID(h.ui.ids.navMessages)
	h.settle()

	if _, ok := h.findHit(h.ui.convRowIDs["conv-group"]); !ok {
		t.Fatal("expected group conversation under 'all' filter")
	}
	if _, ok := h.findHit(h.ui.convRowIDs["conv-alice"]); !ok {
		t.Fatal("expected direct conversation under 'all' filter")
	}

	h.clickID(h.ui.ids.convFilterUnread)
	h.settle()
	if _, ok := h.findHit(h.ui.convRowIDs["conv-group"]); !ok {
		t.Fatal("unread group conversation missing under 'unread' filter")
	}
	if _, ok := h.findHit(h.ui.convRowIDs["conv-alice"]); ok {
		t.Fatal("read conversation should be hidden under 'unread' filter")
	}

	h.clickID(h.ui.ids.convFilterDirect)
	h.settle()
	if _, ok := h.findHit(h.ui.convRowIDs["conv-group"]); ok {
		t.Fatal("group conversation should be hidden under 'direct' filter")
	}
	if _, ok := h.findHit(h.ui.convRowIDs["conv-alice"]); !ok {
		t.Fatal("direct conversation missing under 'direct' filter")
	}

	h.clickID(h.ui.ids.convFilterGroup)
	h.settle()
	if _, ok := h.findHit(h.ui.convRowIDs["conv-group"]); !ok {
		t.Fatal("group conversation missing under 'group' filter")
	}
	if _, ok := h.findHit(h.ui.convRowIDs["conv-alice"]); ok {
		t.Fatal("direct conversation should be hidden under 'group' filter")
	}

	h.clickID(h.ui.ids.convFilterAll)
	h.settle()
	if _, ok := h.findHit(h.ui.convRowIDs["conv-group"]); !ok {
		t.Fatal("group conversation should return under 'all' filter")
	}
	if _, ok := h.findHit(h.ui.convRowIDs["conv-alice"]); !ok {
		t.Fatal("direct conversation should return under 'all' filter")
	}
}
