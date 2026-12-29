package desktop

import (
	"sort"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func (u *UI) rebuildContactGroups() {
	u.contactWindow.valid = false
	// Reuse the large peer slices. Sort references, not entire profiles.
	previous := make(map[string][]domain.Peer, len(u.contacts))
	for _, g := range u.contacts {
		previous[g.Name] = g.Peers
	}
	groups := map[string][]*domain.Peer{"未分组": nil}
	for _, name := range u.state.ContactGroups {
		groups[name] = nil
	}
	var hidden []*domain.Peer
	for i := range u.state.Peers {
		peer := &u.state.Peers[i]
		if peer.ID == u.state.Self.ID || !peer.ListedContact() {
			continue
		}
		if peer.ContactHidden {
			hidden = append(hidden, peer)
			continue
		}
		if u.state.Settings.HideOfflineContacts && !peer.VisibleOnline() {
			continue
		}
		name := strings.TrimSpace(peer.ContactGroup)
		if name == "" {
			name = "未分组"
		}
		groups[name] = append(groups[name], peer)
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.SliceStable(names, func(i, j int) bool {
		if (names[i] == "未分组") != (names[j] == "未分组") {
			return names[j] == "未分组"
		}
		return names[i] < names[j]
	})
	u.contacts = u.contacts[:0]
	for _, name := range names {
		u.contacts = append(u.contacts, makeContactGroup(name, groups[name], previous[name]))
	}
	u.hiddenContacts = makeContactGroup("隐藏的联系人", hidden, u.hiddenContacts.Peers)
	if u.hiddenContacts.Total == 0 {
		u.hiddenCollapsed = false
		if u.sidebarFilter == "hidden" {
			u.sidebarFilter = "all"
		}
	}
	u.reconcileContactSelection()
}

func makeContactGroup(name string, peers []*domain.Peer, storage []domain.Peer) contactGroupView {
	sort.SliceStable(peers, func(i, j int) bool {
		if peers[i].VisibleOnline() != peers[j].VisibleOnline() {
			return peers[i].VisibleOnline()
		}
		return peers[i].Name < peers[j].Name
	})
	if len(storage) > len(peers) {
		clear(storage[len(peers):])
	}
	if cap(storage) < len(peers) {
		storage = make([]domain.Peer, len(peers))
	}
	group := contactGroupView{Name: name, Peers: storage[:len(peers)], Total: len(peers)}
	for i, peer := range peers {
		group.Peers[i] = *peer
		if peer.VisibleOnline() {
			group.Online++
		}
	}
	return group
}

// Render in the shell so the preview follows the pointer beyond the list
// without intercepting hits on the group underneath it.
func (u *UI) drawContactDragGhost(canvas *gfx.Canvas, bounds ui.Rect) {
	if u.section != sectionContacts || !u.contactDrag.Dragging() || u.lockVisible() {
		return
	}
	for _, group := range u.contacts {
		for _, peer := range group.Peers {
			if u.peerRowIDs[peer.ID] != u.contactDrag.Source() {
				continue
			}
			at := u.contactDrag.At()
			card := ui.Rect{Width: min(conversationPreviewWidth-8, bounds.Width), Height: conversationPreviewHeight - 9}
			card.X = max(bounds.X, min(at.X+14, bounds.Right()-card.Width))
			card.Y = max(bounds.Y, min(at.Y+12, bounds.Bottom()-card.Height))
			canvas.PushLayer(65)
			u.paintConversationDragCard(canvas, card, conversationCardData{title: peer.DisplayName(), username: remarkUsername(peer), avatarName: peer.Name, avatarPath: peer.Avatar, online: peer.VisibleOnline(), preview: displayContactGroup(group.Name)}, false)
			canvas.PopLayer()
			return
		}
	}
}

func (u *UI) contactDropTarget(box ui.Box, id gfx.ID) {
	box.DropTarget(&u.contactDrag, u.acceptContactDrop, u.moveDroppedContact)
	if u.contactDrag.Target() == id {
		box.Background(u.palette.selected).Hover(ui.Look{}.Background(u.palette.selected))
	}
}

// Keep distant groups reachable without releasing the mouse. Recheck the
// target after scrolling, even if the pointer itself has stayed still.
func (u *UI) scrollDraggedContact(c *gfx.Canvas, list ui.Box) {
	at, bounds := u.contactDrag.At(), u.contactListBounds
	if !u.contactDrag.Dragging() || !pointInside(at.X, at.Y, bounds) {
		u.contactScrollTime = 0
		return
	}
	target := u.contactDrag.Target()
	u.sidebarPage.Pointer(gfx.PointerEvent{Kind: gfx.PointerMove, X: at.X, Y: at.Y})
	if target != u.contactDrag.Target() {
		c.RequestFrame()
	}
	scroll := list.ScrollState()
	edge := min(float32(32), bounds.Height/4)
	direction := float32(0)
	switch {
	case at.Y < bounds.Y+edge && scroll.Offset > 0:
		direction = -1
	case at.Y > bounds.Bottom()-edge && scroll.Offset < scroll.Max():
		direction = 1
	default:
		u.contactScrollTime = 0
		return
	}
	now := c.Now()
	if u.contactScrollTime > 0 {
		elapsed := min(now-u.contactScrollTime, 100*time.Millisecond)
		scroll.ScrollTo(max(0, min(scroll.Max(), scroll.Offset+direction*500*float32(elapsed.Seconds()))))
	}
	u.contactScrollTime = now
	c.RequestFrameIn(16 * time.Millisecond)
}

// Both the group header and its visible members accept a contact. Resolve
// against the current list so a refresh during a drag cannot move a hidden
// or removed contact.
func (u *UI) contactMove(source, target gfx.ID) (peerID, name string, ok bool) {
	var from, to string
	for _, group := range u.contacts {
		if u.groupHeadIDs[group.Name] == target {
			to = group.Name
		}
		for _, peer := range group.Peers {
			switch u.peerRowIDs[peer.ID] {
			case source:
				peerID, from = peer.ID, group.Name
			case target:
				to = group.Name
			}
		}
	}
	if peerID == "" || to == "" || to == from {
		return "", "", false
	}
	if to == "未分组" {
		to = ""
	}
	return peerID, to, true
}

func (u *UI) canDropContact(source, target gfx.ID) bool {
	_, _, ok := u.contactMove(source, target)
	return ok
}

func (u *UI) dropContact(source, target gfx.ID) {
	if peerID, name, ok := u.contactMove(source, target); ok {
		u.submit(domain.Command{Kind: domain.SetContactGroup, PeerID: peerID, Name: name})
	}
}

func (u *UI) reconcileContactSelection() {
	hidden := u.sidebarFilter == "hidden"
	if hidden {
		u.contactGroup = ""
		u.contactPendingInvites = false
	}
	if u.contactPeer != "" {
		peer, ok := u.state.LookupPeer(u.contactPeer)
		if !ok || !peer.ListedContact() || peer.ContactHidden != hidden {
			u.contactPeer = ""
		}
	}
}

type contactWindow struct {
	list            ui.ListState
	rows            []contactItem
	query, filter   string
	valid, dragging bool
	empty           bool
}

type contactItem struct {
	group     *contactGroupView
	peer      *domain.Peer
	collapsed bool
}

// Group headers and peers have different heights. Viva measures only the
// visible rows. Keep the variable-height self/invitation/chat block together.
func (u *UI) drawContacts() ui.Box {
	w := &u.contactWindow
	query := strings.TrimSpace(u.sidebarSearch.Text())
	if !w.valid || w.query != query || w.filter != u.sidebarFilter || w.dragging != u.contactDrag.Dragging() {
		u.indexContacts(query)
	}
	return u.sidebarPage.ListArea(&w.list, len(w.rows), false, func(i int, box ui.Box) {
		item := w.rows[i]
		box.FillWidth().Gap(4).PadSides(0, 0, 4, 0).Children(func() {
			switch {
			case item.peer != nil:
				u.contactRow(*item.peer)
			case item.group != nil:
				u.contactGroupHeader(*item.group, item.collapsed)
			case i == 0:
				u.selfContactRow()
				u.pendingInvitesContactRow()
				u.drawGroupChats()
			case w.empty:
				ui.Row().Height(8)
				u.emptyListMessage(i18n.T("还没有其他联系人"), i18n.T("联系人上线后会自动出现，也可手动连接。"))
			default:
				u.emptyListMessage(i18n.T("没有匹配的联系人"), i18n.T("换一个昵称、分组名称或 IP 试试。"))
			}
		})
	}).Grow(1).HitWith(u.ids.sidebarSurface, i18n.T("侧栏列表"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
}

func (u *UI) indexContacts(query string) {
	w := &u.contactWindow
	clear(w.rows)
	w.rows = w.rows[:0]
	w.query, w.filter, w.dragging, w.valid = query, u.sidebarFilter, u.contactDrag.Dragging(), true
	hidden := w.filter == "hidden"
	total, visible := 0, 0
	add := func(group *contactGroupView, collapsed bool) {
		total += group.Total
		header := len(w.rows)
		w.rows = append(w.rows, contactItem{group: group, collapsed: collapsed})
		matched := 0
		for i := range group.Peers {
			p := &group.Peers[i]
			if w.filter == "online" && !p.VisibleOnline() || query != "" && !peerMatches(*p, query) {
				continue
			}
			matched++
			if !collapsed {
				w.rows = append(w.rows, contactItem{peer: p})
			}
		}
		if !hidden && matched == 0 && (query != "" || group.Name == "未分组") && !w.dragging {
			w.rows = w.rows[:header]
		}
		visible += matched
	}
	if hidden {
		add(&u.hiddenContacts, u.hiddenCollapsed && query == "")
	} else {
		w.rows = append(w.rows, contactItem{})
		for i := range u.contacts {
			g := &u.contacts[i]
			add(g, u.collapsed[g.Name] && query == "")
		}
	}
	hasHeaderMatch := false
	if !hidden && query != "" {
		hasHeaderMatch = containsFold(u.selfDisplayName(), query) ||
			containsFold(i18n.T("我"), query) ||
			containsFold(i18n.T("个人资料"), query) ||
			u.pendingInvitesMatches(query)
		if !hasHeaderMatch {
			for _, conv := range u.groupChats {
				if containsFold(u.conversationTitle(conv), query) {
					hasHeaderMatch = true
					break
				}
			}
		}
	}
	w.empty = !hidden && total == 0
	if w.empty || visible == 0 && query != "" && (hidden || !hasHeaderMatch) {
		w.rows = append(w.rows, contactItem{})
	}
}
