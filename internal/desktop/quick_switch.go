package desktop

import (
	"net"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
	"goim/internal/pinyin"
)

// quickSwitchLimit caps each section of the Ctrl+K results so the dialog stays
// one screen tall on a LAN with hundreds of peers.
const quickSwitchLimit = 8

type quickSwitchMessageHit struct {
	conversationID string
	messageID      string
	title          string
	sender         string
	snippet        string
	when           string
	isGroup        bool
	group          domain.Group
	peer           domain.Peer
}

// quickSwitchState is the Ctrl+K dialog that jumps to a contact, group chat, or
// matching chat message. Its results are rebuilt when the query or the backend
// state changes, never in a paint that has neither.
type quickSwitchState struct {
	index         []quickSearchText
	indexRevision uint64
	build         *quickIndexBuild
	conversations map[string]domain.Conversation
	open          bool
	query         ui.Field
	filtered      string
	peers         []domain.Peer
	details       []string
	groups        []domain.Conversation
	messages      []quickSwitchMessageHit
	selected      int
	// reveal asks the next paint to scroll the selected row into view after the
	// keyboard moved it.
	reveal bool
	// keys and keycaps cache the titlebar button's shortcut split into keys.
	keys    string
	keycaps []string

	scope, dismiss, close, field     gfx.ID
	peerRows, groupRows, messageRows gfx.Scope
}

func (q *quickSwitchState) init(tree *gfx.Tree, dialogs gfx.Scope) {
	q.scope = tree.ID(dialogs, "quick-switch-scope")
	q.dismiss = tree.ID(dialogs, "quick-switch-dismiss")
	q.close = tree.ID(dialogs, "quick-switch-close")
	q.field = tree.ID(dialogs, "quick-switch-query")
	q.peerRows = tree.Sub(dialogs, tree.Name("quick-switch-peer"))
	q.groupRows = tree.Sub(dialogs, tree.Name("quick-switch-group"))
	q.messageRows = tree.Sub(dialogs, tree.Name("quick-switch-message"))
}

func (q *quickSwitchState) count() int { return len(q.peers) + len(q.groups) + len(q.messages) }

func (u *UI) openQuickSwitch() {
	u.closeShellMenu()
	u.closeChatPickers()
	u.moreOpen = false
	q := &u.quickSwitch
	q.open = true
	q.query.SetText("")
	u.filterQuickSwitch(true)
}

func (u *UI) closeQuickSwitch() {
	q := &u.quickSwitch
	q.open = false
	q.query.SetText("")
	q.filtered = ""
	q.cancelIndex()
	q.index, q.conversations = nil, nil
	q.peers, q.details, q.groups, q.messages = nil, nil, nil, nil
}

// peerMatches reports whether query finds peer by nickname, remark, contact
// group, their pinyin initials or IP address. The IP is matched without its
// port, so "18.49" finds 18.49.0.7:47842 and a trailing colon does not match
// every address.
func peerMatches(peer domain.Peer, query string) bool {
	return nameMatches(peer.Name, query) || nameMatches(peer.Remark, query) ||
		nameMatches(peer.ContactGroup, query) || strings.Contains(peerHost(peer.Address), query)
}

// nameMatches finds query in a name as typed or as the name's pinyin initials,
// so "zs" finds 张三.
func nameMatches(name, query string) bool {
	return containsFold(name, query) || pinyin.Matches(name, query)
}

func peerHost(address string) string {
	if host, _, err := net.SplitHostPort(address); err == nil {
		return host
	}
	return address
}

// filterQuickSwitch rebuilds the results for the current query: contacts with a
// conversation first, in the sidebar's recency order, then the other contacts,
// then the group chats. An empty query lists the recent contacts and groups. A
// new query selects the first result; a state refresh keeps the selected row.
func (u *UI) filterQuickSwitch(reset bool) {
	q := &u.quickSwitch
	query := strings.TrimSpace(q.query.Text())
	q.filtered = q.query.Text()
	clear(q.messages)
	clear(q.peers)
	clear(q.groups)
	clear(q.details)
	q.peers, q.groups, q.messages = q.peers[:0], q.groups[:0], q.messages[:0]
	if reset {
		q.selected = 0
	}
	listed := func(peer domain.Peer) bool {
		return peer.ID != "" && peer.ID != u.state.Self.ID && peer.ListedContact() && !peer.ContactHidden
	}
	seen := make(map[string]bool, quickSwitchLimit)
	for _, conversation := range u.conversations {
		if len(q.peers) == quickSwitchLimit {
			break
		}
		if conversation.Kind != "direct" {
			continue
		}
		peer := u.state.Peer(conversation.PeerID)
		if !listed(peer) || seen[peer.ID] || query != "" && !peerMatches(peer, query) {
			continue
		}
		seen[peer.ID] = true
		q.peers = append(q.peers, peer)
	}
	if query != "" {
		for _, peer := range u.state.Peers {
			if len(q.peers) == quickSwitchLimit {
				break
			}
			if listed(peer) && !seen[peer.ID] && peerMatches(peer, query) {
				seen[peer.ID] = true
				q.peers = append(q.peers, peer)
			}
		}
	}
	for _, conversation := range u.groupChats {
		if len(q.groups) == quickSwitchLimit {
			break
		}
		if query == "" || nameMatches(u.conversationTitle(conversation), query) {
			q.groups = append(q.groups, conversation)
		}
	}
	if query == "" {
		q.cancelIndex()
		q.index, q.conversations = nil, nil
	} else if u.quickSwitchIndexReady() {
		u.collectQuickSwitchMessages(query)
	}
	q.selected = min(q.selected, max(q.count()-1, 0))
	q.details = q.details[:0]
	for _, peer := range q.peers {
		q.details = append(q.details, quickSwitchPeerDetail(peer))
	}
}

type quickSearchText struct{ raw, text, folded string }

// A worker only reads an immutable backend snapshot. The dialog owns the
// result channel, so a cancelled job can never publish into a later search.
type quickIndexBuild struct {
	cancel chan struct{}
	ready  chan struct{}
	index  []quickSearchText
}

func (q *quickSwitchState) cancelIndex() {
	if q.build != nil {
		close(q.build.cancel)
		q.build = nil
	}
}

const quickSwitchAsyncThreshold = 2048

func (u *UI) quickSwitchIndexReady() bool {
	q := &u.quickSwitch
	if q.indexRevision != u.state.Revision {
		q.cancelIndex()
		q.conversations = nil
	}
	if q.build != nil {
		select {
		case <-q.build.ready:
			q.index = q.build.index
			q.build = nil
		default:
			return false
		}
	}
	if q.conversations == nil || len(q.index) != len(u.state.Messages) {
		u.indexQuickSwitchMessages()
	}
	return q.build == nil
}

func (u *UI) indexQuickSwitchMessages() {
	q := &u.quickSwitch
	q.cancelIndex()
	q.indexRevision = u.state.Revision
	q.conversations = make(map[string]domain.Conversation, len(u.state.Conversations))
	for _, c := range u.state.Conversations {
		if !c.Hidden {
			q.conversations[c.ID] = c
		}
	}
	messages, files, conversations, previous := u.state.Messages, u.state.Files, q.conversations, q.index
	if len(messages) < quickSwitchAsyncThreshold {
		q.index = buildQuickIndex(messages, files, conversations, previous, nil)
		return
	}
	job := &quickIndexBuild{cancel: make(chan struct{}), ready: make(chan struct{})}
	q.build, q.index = job, nil
	wake := u.invalidator.Invalidate
	go func() {
		job.index = buildQuickIndex(messages, files, conversations, previous, job.cancel)
		close(job.ready)
		if job.index != nil {
			wake()
		}
	}()
}

func buildQuickIndex(messages []domain.Message, files []domain.File, conversations map[string]domain.Conversation, previous []quickSearchText, cancel <-chan struct{}) []quickSearchText {
	names := make(map[string]string, len(files))
	for _, file := range files {
		names[file.ID] = file.Name
	}
	index := make([]quickSearchText, len(messages))
	for i := range messages {
		if i%128 == 0 {
			select {
			case <-cancel:
				return nil
			default:
			}
		}
		m := &messages[i]
		e := &index[i]
		if m.Deleted || m.Recalled || (m.Kind == "system" && !isRecordMessage(*m)) || conversations[m.ConversationID].ID == "" {
			continue
		}
		plain := m.Kind == "text" && !m.IsRobot() && m.FileID == "" && m.RemoteDesktop == nil && !isVoiceRecord(*m)
		if plain && i < len(previous) && m.Text != "" && previous[i].raw == m.Text {
			*e = previous[i]
			continue
		}
		text := quickSwitchMessageText(*m, names[m.FileID])
		*e = quickSearchText{text: text, folded: strings.ToLower(text)}
		if plain {
			e.raw = m.Text
		}
	}
	return index
}

func (u *UI) collectQuickSwitchMessages(query string) {
	q := &u.quickSwitch
	folded := strings.ToLower(query)
	for i := len(q.index) - 1; i >= 0 && len(q.messages) < quickSwitchLimit; i-- {
		e := &q.index[i]
		if e.folded == "" || !strings.Contains(e.folded, folded) {
			continue
		}
		m := u.state.Messages[i]
		conv := q.conversations[m.ConversationID]
		haystack := e.text
		sender := i18n.T("我")
		if m.SenderID != u.state.Self.ID {
			sender = u.messageSenderName(conv, m)
			if sender == "" {
				sender = u.state.Peer(m.SenderID).DisplayName()
			}
		}
		hit := quickSwitchMessageHit{
			conversationID: conv.ID,
			messageID:      m.ID,
			title:          u.conversationTitle(conv),
			sender:         sender,
			snippet:        quickSwitchSnippet(haystack, query, 48),
			when:           shortFileDate(m.CreatedAt),
			isGroup:        conv.Kind == "group",
		}
		if hit.isGroup {
			hit.group = u.state.Group(conv.GroupID)
		} else {
			hit.peer = u.state.Peer(conv.PeerID)
		}
		q.messages = append(q.messages, hit)
	}
}

func quickSwitchMessageText(m domain.Message, name string) string {
	switch {
	case m.IsRobot():
		return compactSingleLine(m.RobotSearchText())
	case isVoiceRecord(m):
		return voiceRecordLabel(m)
	case m.RemoteDesktop != nil:
		return remoteDesktopRecordLabel(*m.RemoteDesktop)
	case m.FileID != "":
		if name != "" && m.Text != "" && m.Text != name {
			return compactSingleLine(name + " " + m.Text)
		}
		if name != "" {
			return compactSingleLine(name)
		}
		return compactSingleLine(m.Text)
	default:
		return compactSingleLine(m.Text)
	}
}

func quickSwitchSnippet(text, query string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	lower := strings.ToLower(text)
	qLower := strings.ToLower(query)
	idx := strings.Index(lower, qLower)
	if idx < 0 {
		return string(runes[:maxRunes-1]) + "…"
	}
	runePos := utf8.RuneCountInString(lower[:idx])
	start := max(0, runePos-maxRunes/3)
	end := min(len(runes), start+maxRunes)
	if end-start < maxRunes {
		start = max(0, end-maxRunes)
	}
	var out strings.Builder
	if start > 0 {
		out.WriteString("…")
	}
	out.WriteString(string(runes[start:end]))
	if end < len(runes) {
		out.WriteString("…")
	}
	return out.String()
}

// quickSwitchPeerDetail is the line under a contact's name: presence, IP and
// contact group.
func quickSwitchPeerDetail(peer domain.Peer) string {
	detail := peerPresenceLabel(peer)
	if host := peerHost(peer.Address); host != "" {
		detail += " · " + host
	}
	if group := strings.TrimSpace(peer.ContactGroup); group != "" {
		detail += " · " + group
	}
	return detail
}

// chooseQuickSwitch opens the result at index: a contact's direct chat, a group
// chat, or jumps directly to a matched chat message.
func (u *UI) chooseQuickSwitch(index int) {
	q := &u.quickSwitch
	if index < 0 || index >= q.count() {
		return
	}
	var peerID, conversationID, messageID string
	switch {
	case index < len(q.peers):
		peerID = q.peers[index].ID
	case index < len(q.peers)+len(q.groups):
		conversationID = q.groups[index-len(q.peers)].ID
	default:
		hit := q.messages[index-len(q.peers)-len(q.groups)]
		conversationID, messageID = hit.conversationID, hit.messageID
	}
	u.closeQuickSwitch()
	if peerID != "" {
		if conversation := u.directByPeer[peerID]; u.detached[conversation] {
			u.showDetachedConversation(conversation)
			return
		}
		u.setSection(sectionMessages)
		u.startChat(peerID)
		return
	}
	if messageID != "" {
		if u.locateHistory != nil {
			u.locateHistory(conversationID, messageID)
		} else {
			u.locateChatMessage(conversationID, messageID)
		}
		return
	}
	if u.detached[conversationID] {
		u.showDetachedConversation(conversationID)
		return
	}
	u.setSection(sectionMessages)
	u.selectConversation(conversationID)
}

func (u *UI) moveQuickSwitch(delta int) {
	q := &u.quickSwitch
	count := q.count()
	if count == 0 {
		return
	}
	q.selected = (q.selected + delta + count) % count
	q.reveal = true
}

const (
	quickSwitchListHeight = float32(340)
	quickSwitchHeading    = float32(26)
	quickSwitchRowHeight  = float32(42)
	quickSwitchGap        = float32(2)
)

// quickSwitchRowTop is the offset of result index in the list, under the
// section headings above it.
func (q *quickSwitchState) rowTop(index int) float32 {
	step := quickSwitchRowHeight + quickSwitchGap
	top := quickSwitchHeading + quickSwitchGap
	if index < len(q.peers) {
		return top + float32(index)*step
	}
	if len(q.peers) > 0 {
		top += float32(len(q.peers))*step + quickSwitchHeading + quickSwitchGap
	}
	index -= len(q.peers)
	if index < len(q.groups) {
		return top + float32(index)*step
	}
	if len(q.groups) > 0 {
		top += float32(len(q.groups))*step + quickSwitchHeading + quickSwitchGap
	}
	index -= len(q.groups)
	return top + float32(index)*step
}

func (u *UI) quickSwitchKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyDown:
		u.moveQuickSwitch(1)
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyUp:
		u.moveQuickSwitch(-1)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// drawTitleSearch is the titlebar button that opens the Ctrl+K dialog. It shows
// the shortcut the user configured for quick search.
func (u *UI) drawTitleSearch(width float32) bool {
	keys, found := u.configuredShortcut(shortcutActionQuickFind)
	if !found {
		keys = "Ctrl+K"
	}
	keys = strings.TrimSpace(keys)
	q := &u.quickSwitch
	if keys != q.keys {
		q.keys = keys
		q.keycaps = strings.Split(keys, "+")
	}
	label := i18n.T("搜索联系人、群聊或聊天记录")
	button := ui.Row().Width(width).Height(30).PadSides(0, 6, 0, 10).Radius(radiusControl).
		Items(ui.Center).Gap(8).Border(1, u.palette.chromeBorder).Background(u.palette.railActiveBg).
		Hover(ui.Look{}.Background(u.palette.railHoverBg)).
		HitWith(u.ids.titleSearch, i18n.T("快速查找"), gfx.HitOptions{
			Role: gfx.RoleButton, Hint: label, Cursor: gfx.PointerCursorHand, SkipFocus: true,
		}).
		Children(func() {
			ui.Icon(u.iconSearch).Size(14, 14).Color(u.palette.railText)
			ui.Text(label).FontSize(textSize(12)).Color(u.palette.railText).Ellipsis().Grow(1).Basis(0).MinWidth(0)
			if keys != "" {
				ui.Kbd(q.keycaps...)
			}
		})
	return button.Clicked()
}

func (u *UI) drawQuickSwitch(canvas *gfx.Canvas, viewport ui.Rect) {
	q := &u.quickSwitch
	if q.query.Text() != q.filtered {
		u.filterQuickSwitch(true)
	}
	u.dialogPage.Draw(canvas, viewport, func() {
		dialog := ui.Dialog(ui.DialogSpec{
			Title: i18n.T("快速查找"), Description: i18n.T("输入昵称、备注、分组、IP 或聊天记录关键词，回车直达。"),
			Width: 560, Layer: 70, Scope: q.scope, DismissID: q.dismiss, CloseID: q.close,
			InitialFocusID: q.field,
		})
		var chosen = -1

		dialog.Body(func() {
			field := ui.TextField(&q.query, i18n.T("快速查找"), i18n.T("搜索联系人、群聊、聊天记录或 IP"), ui.WithID(q.field)).
				Icon(u.iconSearch).FillWidth().Height(40).OnKey(u.quickSwitchKey)
			if field.Submitted() {
				chosen = q.selected
			}
			ui.Row().Height(8)
			if q.count() == 0 {
				if q.build != nil {
					u.emptyListMessage(i18n.T("正在搜索聊天记录…"), "")
					return
				}
				u.emptyListMessage(i18n.T("无匹配结果"), i18n.T("换一个昵称、分组、IP 或聊天记录关键词试试。"))
				return
			}
			list := ui.Scroll().FillWidth().MaxHeight(quickSwitchListHeight).Gap(quickSwitchGap)
			if q.reveal {
				q.reveal = false
				scroll := list.ScrollState()
				top := q.rowTop(q.selected)
				if q.selected == 0 || q.selected == len(q.peers) || q.selected == len(q.peers)+len(q.groups) {
					top -= quickSwitchHeading + quickSwitchGap
				}
				switch bottom := q.rowTop(q.selected) + quickSwitchRowHeight; {
				case top < scroll.Offset:
					scroll.ScrollTo(top)
				case bottom > scroll.Offset+quickSwitchListHeight:
					scroll.ScrollTo(bottom - quickSwitchListHeight)
				}
			}
			list.Children(func() {
				index := 0
				if len(q.peers) > 0 {
					u.quickSwitchHeading(i18n.T("联系人"))
					for i := range q.peers {
						if u.quickSwitchPeerRow(i, &q.peers[i], index == q.selected) {
							chosen = index
						}
						index++
					}
				}
				if len(q.groups) > 0 {
					u.quickSwitchHeading(i18n.T("群聊"))
					for i := range q.groups {
						if u.quickSwitchGroupRow(i, q.groups[i], index == q.selected) {
							chosen = index
						}
						index++
					}
				}
				if len(q.messages) > 0 {
					u.quickSwitchHeading(i18n.T("聊天记录"))
					for i := range q.messages {
						if u.quickSwitchMessageRow(i, &q.messages[i], index == q.selected) {
							chosen = index
						}
						index++
					}
				}
			})
		})
		dialog.Footer(func() {
			ui.Text(i18n.T("↑↓ 选择 · Enter 打开 · Esc 关闭")).FontSize(textSize(11)).Muted()
		})
		if dialog.Dismissed() {
			u.closeQuickSwitch()
			return
		}
		if chosen >= 0 {
			u.chooseQuickSwitch(chosen)
		}
	})
}

func (u *UI) quickSwitchHeading(label string) {
	ui.Row().FillWidth().Height(quickSwitchHeading).PadX(8).Items(ui.End).Children(func() {
		ui.Text(label).FontSize(textSize(11)).Weight(gfx.WeightMedium).Color(u.palette.secondaryText)
	})
}

func (u *UI) quickSwitchRow(id gfx.ID, label string, selected bool) ui.Box {
	background := ui.Color{}
	if selected {
		background = u.palette.selected
	}
	return ui.Row().FillWidth().Height(quickSwitchRowHeight).PadX(8).Radius(radiusControl).Items(ui.Center).Gap(10).
		Background(background).Hover(ui.Look{}.Background(u.palette.hover)).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleOption, Selected: selected, SkipFocus: true})
}

func (u *UI) quickSwitchPeerRow(index int, peer *domain.Peer, selected bool) bool {
	name := peer.DisplayName()
	row := u.quickSwitchRow(u.quickSwitch.peerRows.At(index), name, selected).Children(func() {
		u.peerAvatarStatus(peer.Name, peer.Avatar, 28, *peer, u.theme.Popover)
		ui.Column().Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
			u.peerNameLineColor(name, remarkUsername(*peer), 13, u.theme.Foreground)
			ui.Text(u.quickSwitch.details[index]).FontSize(textSize(11)).Muted().Ellipsis()
		})
		if _, recent := u.directByPeer[peer.ID]; recent {
			ui.Text(i18n.T("最近联系")).FontSize(textSize(10)).Color(u.palette.selectedText).
				Background(u.palette.selected).Radius(4).PadX(5).Height(18).Shrink(0)
		}
		ui.Text(i18n.T("发起会话")).FontSize(textSize(11)).Muted().Shrink(0)
	})
	return row.Clicked()
}

func (u *UI) quickSwitchGroupRow(index int, conversation domain.Conversation, selected bool) bool {
	group := u.state.Group(conversation.GroupID)
	title := u.conversationTitle(conversation)
	row := u.quickSwitchRow(u.quickSwitch.groupRows.At(index), title, selected).Children(func() {
		u.drawGroupAvatar(group, 28, false, false, ui.Color{})
		ui.Row().Grow(1).Basis(0).MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
			ui.Text(title).FontSize(textSize(13)).Weight(gfx.WeightSemibold).Ellipsis()
			ui.Text(intString(len(group.Members)) + " " + i18n.T("位成员")).FontSize(textSize(11)).Muted().Shrink(0)
		})
		ui.Text(i18n.T("进入群聊")).FontSize(textSize(11)).Muted().Shrink(0)
	})
	return row.Clicked()
}

func (u *UI) quickSwitchMessageRow(index int, hit *quickSwitchMessageHit, selected bool) bool {
	row := u.quickSwitchRow(u.quickSwitch.messageRows.At(index), hit.title+" "+hit.snippet, selected).Children(func() {
		if hit.isGroup {
			u.drawGroupAvatar(hit.group, 28, false, false, ui.Color{})
		} else {
			u.peerAvatarStatus(hit.peer.Name, hit.peer.Avatar, 28, hit.peer, u.theme.Popover)
		}
		ui.Column().Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Text(hit.title).FontSize(textSize(12.5)).Weight(gfx.WeightSemibold).Ellipsis().Grow(1).Basis(0)
				if hit.when != "" {
					ui.Text(hit.when).FontSize(textSize(10.5)).Muted().Shrink(0)
				}
			})
			detail := hit.snippet
			if hit.sender != "" {
				detail = hit.sender + ": " + hit.snippet
			}
			ui.Text(detail).FontSize(textSize(11)).Muted().Ellipsis()
		})
		ui.Text(i18n.T("定位消息")).FontSize(textSize(11)).Color(u.palette.selectedText).Shrink(0)
	})
	return row.Clicked()
}
