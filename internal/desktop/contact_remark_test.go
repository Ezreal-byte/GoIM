package desktop

import (
	"goim/internal/domain"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestContactAndChatMenusEditTheSameRemark(t *testing.T) {
	for _, contact := range []bool{true, false} {
		h := newShellTestHarnessAtSize(t, shellTestState(t), 1000, 700)
		peer := h.ui.state.Peers[0]
		if contact {
			h.ui.section = sectionContacts
			h.wake()
			h.rightClickID(h.ui.peerRowIDs[peer.ID])
		} else {
			h.rightClickID(h.ui.convRowIDs["conv-alice"])
		}
		h.settle()
		h.clickID(h.ui.ids.shellMenuRemark)
		if h.ui.organize.mode != domain.SetContactRemark || h.ui.organize.peerID != peer.ID {
			t.Fatal("remark menu did not select its peer")
		}
		h.typeInto(h.ui.ids.organizeField, "同事小王")
		h.clickID(h.ui.ids.organizeSave)
		command := h.lastCommand()
		if command.Kind != domain.SetContactRemark || command.PeerID != peer.ID || command.Name != "同事小王" {
			t.Fatalf("command=%+v", command)
		}
	}
}

func TestLongRemarkAndUsernameFitAtFontExtremes(t *testing.T) {
	for _, font := range []int{9, 14, 28} {
		state := shellTestState(t)
		state.Settings.InterfaceFontSize = font
		state.Peers[0].Remark = strings.Repeat("同事", 20)
		state.Peers[0].Name = strings.Repeat("OriginalUsername", 3)
		h := newShellTestHarnessAtSize(t, state, 1000, 700)
		h.ui.selectConversation("conv-alice")
		h.wake()
		requireShellLayout(t, h.snapshot())
		h.ui.section = sectionContacts
		h.ui.showContact(state.Peers[0].ID)
		h.wake()
		requireShellLayout(t, h.snapshot())
	}
}

func TestRemarkIsPrimaryAndUsernameRemainsSearchable(t *testing.T) {
	state := shellTestState(t)
	state.Peers[0].Remark = "同事小王"
	h := newShellTestHarnessAtSize(t, state, 1000, 700)
	peer := h.ui.state.Peers[0]
	conversation := domain.Conversation{Kind: "direct", PeerID: peer.ID, Title: "old name"}
	card := h.ui.conversationCard(conversation)
	if card.title != "同事小王" || card.username != peer.Name {
		t.Fatalf("card=%+v", card)
	}
	for _, query := range []string{peer.Name, peer.Remark} {
		if len(h.ui.filteredPeers([]domain.Peer{peer}, query)) != 1 {
			t.Fatalf("cannot find %q", query)
		}
	}
	h.ui.section = sectionContacts
	h.ui.showContact(peer.ID)
	h.ui.invalidator.Invalidate()
	h.settle()
	if !h.hasText("同事小王") || !h.hasText(peer.Name) {
		t.Fatal("remark or username is missing")
	}
	requireShellLayout(t, h.snapshot())
}

func TestRemarkShownInsideGroupChatAndComposeDialog(t *testing.T) {
	state := shellTestState(t)
	state.Peers[0].Remark = "研发老张"
	state.GroupNicknames = append(state.GroupNicknames, domain.GroupNickname{
		GroupID: "group-1", PeerID: "peer-a", Name: "群昵称A",
	})
	state.Messages[0].Nickname = "历史群昵称A"

	h := newShellTestHarnessAtSize(t, state, 1100, 720)
	groupConv := state.Conversation("conv-group")
	if got := h.ui.groupMemberName("group-1", "peer-a"); got != "研发老张" {
		t.Fatalf("groupMemberName = %q, want 研发老张", got)
	}
	if got := h.ui.messageSenderName(groupConv, state.Messages[0]); got != "研发老张" {
		t.Fatalf("messageSenderName = %q, want 研发老张", got)
	}
	if got := h.ui.authoritativeQuoteSender(groupConv, state.Messages[0]); got != "研发老张" {
		t.Fatalf("authoritativeQuoteSender = %q, want 研发老张", got)
	}
	// Group chat timeline renders remark.
	if !h.hasText("研发老张") {
		t.Fatal("group chat timeline did not render contact remark")
	}

	// Group members drawer shows remark and supports searching by remark.
	h.clickID(h.ui.ids.chatHeaderMembers)
	h.settle()
	if !h.hasText("研发老张") {
		t.Fatal("group member drawer did not render contact remark")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Create-group compose dialog renders remark, searches by remark, and shows remark in selected list.
	h.ui.openCompose("create", "")
	h.settle()
	if !h.hasText("研发老张") {
		t.Fatal("create group dialog did not render contact remark")
	}
	h.ui.compose.search.SetText("研发老张")
	h.wake()
	ids := h.ui.composeSelectableOnlinePeers(true, domain.Group{})
	if len(ids) != 1 || ids[0] != "peer-a" {
		t.Fatalf("compose search by remark returned %v, want [peer-a]", ids)
	}
	h.ui.compose.selected["peer-a"] = true
	h.wake()
	if !h.hasText("研发老张") {
		t.Fatal("selected member list in compose dialog missing contact remark")
	}
	requireShellLayout(t, h.snapshot())
}

func TestEscapeHidesMainWindowToTrayOnlyWhenNoOverlayIsOpen(t *testing.T) {
	state := shellTestState(t)
	h := newShellTestHarnessAtSize(t, state, 1100, 720)
	hidden := 0
	h.ui.hideToTray = func() { hidden++ }
	h.wake()

	pressEsc := func(mods gfx.Modifiers) {
		t.Helper()
		if err := h.driver.Key(gfx.KeyEscape, mods); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}

	// 1. Overlay dialog open -> Esc closes dialog only, does not hide to tray.
	h.ui.openCompose("create", "")
	h.settle()
	pressEsc(0)
	if h.ui.compose.open || hidden != 0 {
		t.Fatalf("after compose Esc: open=%v hidden=%d", h.ui.compose.open, hidden)
	}

	// 2. Emoji picker open -> Esc closes picker only.
	h.clickID(h.ui.ids.chatEmoji)
	h.settle()
	pressEsc(0)
	if h.ui.emojiOpen || hidden != 0 {
		t.Fatalf("after emoji Esc: open=%v hidden=%d", h.ui.emojiOpen, hidden)
	}

	// 3. In-chat search open -> Esc closes search bar only.
	h.ui.openChatSearch()
	h.settle()
	pressEsc(0)
	if h.ui.chatFind.open || hidden != 0 {
		t.Fatalf("after chatFind Esc: open=%v hidden=%d", h.ui.chatFind.open, hidden)
	}

	// 4. Sidebar search non-empty & focused -> Esc clears search text only.
	h.clickID(h.ui.ids.sidebarSearch)
	h.ui.sidebarSearch.SetText("Alice")
	h.wake()
	pressEsc(0)
	if h.ui.sidebarSearch.Text() != "" || hidden != 0 {
		t.Fatalf("after sidebarSearch Esc: text=%q hidden=%d", h.ui.sidebarSearch.Text(), hidden)
	}

	// 5. Modified Esc (Shift+Esc) must not hide to tray.
	pressEsc(gfx.ModifierShift)
	if hidden != 0 {
		t.Fatalf("Shift+Esc unexpectedly hid window: hidden=%d", hidden)
	}

	// 6. Plain Esc with no overlays open -> hides main window to tray!
	pressEsc(0)
	if hidden != 1 {
		t.Fatalf("plain Esc on idle messages page: hidden=%d, want 1", hidden)
	}

	// 7. Plain Esc on idle Settings page -> hides main window to tray!
	h.clickID(h.ui.ids.navSettings)
	h.settle()
	pressEsc(0)
	if hidden != 2 {
		t.Fatalf("plain Esc on idle settings page: hidden=%d, want 2", hidden)
	}

	// 8. When app is locked -> Esc must NOT hide to tray.
	state.Locked = true
	h.backend.setState(state)
	h.wake()
	pressEsc(0)
	if hidden != 2 {
		t.Fatalf("Esc while locked hid window: hidden=%d, want 2", hidden)
	}
}
