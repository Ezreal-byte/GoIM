package desktop

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

const (
	hoverBarHeight     = float32(28)
	hoverBarGap        = float32(4)
	hoverBarBridge     = float32(36)
	hoverBarButtonSize = float32(24)
)

type messageHoverTarget struct {
	messageID string
	own       bool
	box       ui.Box
	bounds    ui.Rect
}

type messageHoverBarState struct {
	messageID    string
	pointer      gfx.Point
	pointerIn    bool
	timelineRect ui.Rect
	barRect      ui.Rect
	targets      []messageHoverTarget
}

func (u *UI) recordMessageHoverTarget(msg domain.Message, own bool, box ui.Box) {
	if msg.ID == "" || msg.Recalled || (msg.Kind == "system" && !isRecordMessage(msg)) {
		return
	}
	u.hoverBar.targets = append(u.hoverBar.targets, messageHoverTarget{
		messageID: msg.ID, own: own, box: box,
	})
}

func (u *UI) resolveHoverBarTargets(timelineRect ui.Rect) {
	u.hoverBar.timelineRect = timelineRect
	visible := u.hoverBar.targets[:0]
	for _, t := range u.hoverBar.targets {
		if !t.box.Valid() {
			continue
		}
		t.bounds = t.box.Rect()
		t.box = ui.Box{}
		if t.bounds.Width > 0 && t.bounds.Height > 0 && t.bounds.Bottom() >= timelineRect.Y && t.bounds.Y <= timelineRect.Bottom() {
			visible = append(visible, t)
		}
	}
	clear(u.hoverBar.targets[len(visible):])
	u.hoverBar.targets = visible
}

func (u *UI) clearHoverBar() {
	u.hoverBar.messageID = ""
	u.hoverBar.barRect = ui.Rect{}
}

func (u *UI) hoverBarSuppressed() bool {
	return u.lockVisible() || u.modalOpen() || u.shellMenu.open || u.moreOpen ||
		u.emojiOpen || u.mention.open || u.imageViewerOpen() || u.dragging ||
		u.textSelection.selected() != ""
}

// updateHoverBarPointer updates which message bubble is hovered and returns
// whether the frame needs a repaint (only when hovered message changes).
func (u *UI) updateHoverBarPointer(event gfx.PointerEvent) bool {
	hb := &u.hoverBar
	if event.Kind == gfx.PointerExit {
		hb.pointerIn = false
		if hb.messageID != "" {
			u.clearHoverBar()
			return true
		}
		return false
	}
	if event.Kind != gfx.PointerMove {
		return false
	}
	hb.pointer = gfx.Point{X: event.X, Y: event.Y}
	hb.pointerIn = true

	if u.hoverBarSuppressed() || hb.timelineRect.Width <= 0 || hb.timelineRect.Height <= 0 {
		if hb.messageID != "" {
			u.clearHoverBar()
			return true
		}
		return false
	}

	// Keep current toolbar alive while cursor is over the bar itself (with small forgiveness margin).
	if hb.messageID != "" && hb.barRect.Width > 0 {
		barZone := ui.Rect{
			X:      hb.barRect.X - 3,
			Y:      hb.barRect.Y - 3,
			Width:  hb.barRect.Width + 6,
			Height: hb.barRect.Height + 6,
		}
		if pointInside(event.X, event.Y, barZone) {
			return false
		}
	}

	if !pointInside(event.X, event.Y, hb.timelineRect) {
		if hb.messageID != "" {
			u.clearHoverBar()
			return true
		}
		return false
	}

	// Keep current target when cursor travels through the narrow vertical gap
	// connecting the hovered bubble and its floating toolbar (above or below).
	if hb.messageID != "" && hb.barRect.Width > 0 {
		for _, t := range hb.targets {
			if t.messageID != hb.messageID || t.bounds.Width <= 0 {
				continue
			}
			top := min(t.bounds.Y, hb.barRect.Y)
			bottom := max(t.bounds.Bottom(), hb.barRect.Bottom())
			corridor := ui.Rect{
				X:      hb.barRect.X - 4,
				Y:      top,
				Width:  hb.barRect.Width + 8,
				Height: bottom - top,
			}
			if pointInside(event.X, event.Y, corridor) {
				// Still switch immediately if pointer entered a *different* bubble directly.
				otherBubble := false
				for i := len(hb.targets) - 1; i >= 0; i-- {
					o := hb.targets[i]
					if o.messageID != hb.messageID && o.bounds.Width > 0 && o.bounds.Height > 0 && pointInside(event.X, event.Y, o.bounds) {
						otherBubble = true
						break
					}
				}
				if !otherBubble {
					return false
				}
			}
			break
		}
	}

	nextID := ""
	for i := len(hb.targets) - 1; i >= 0; i-- {
		t := hb.targets[i]
		if t.bounds.Width <= 0 || t.bounds.Height <= 0 {
			continue
		}
		if pointInside(event.X, event.Y, t.bounds) {
			nextID = t.messageID
			break
		}
	}
	if nextID == hb.messageID {
		return false
	}
	hb.messageID = nextID
	if nextID == "" {
		hb.barRect = ui.Rect{}
	}
	return true
}

func (u *UI) drawMessageHoverBar(canvas *gfx.Canvas, timelineRect ui.Rect, conversation domain.Conversation) {
	hb := &u.hoverBar
	if hb.messageID == "" || u.hoverBarSuppressed() || timelineRect.Width <= 0 || timelineRect.Height <= 0 {
		hb.barRect = ui.Rect{}
		return
	}
	var target *messageHoverTarget
	for i := range hb.targets {
		if hb.targets[i].messageID == hb.messageID {
			target = &hb.targets[i]
			break
		}
	}
	if target == nil || target.bounds.Width <= 0 || target.bounds.Height <= 0 ||
		target.bounds.Bottom() < timelineRect.Y || target.bounds.Y > timelineRect.Bottom() {
		u.clearHoverBar()
		return
	}

	idx, ok := u.messagePositions[target.messageID]
	if !ok {
		u.clearHoverBar()
		return
	}
	m := u.messages[idx]
	peer := u.state.Peer(conversation.PeerID)
	isVoice := isVoiceRecord(m)
	isRD := m.RemoteDesktop != nil
	canQuote := !m.Recalled && m.Kind != "system" && u.chatReadOnlyReason(conversation) == ""
	canRecall := !m.Recalled && m.Kind != "system" && m.SenderID == u.state.Self.ID && u.canRecallMessage(conversation, peer, m)
	canReact := !m.Recalled && m.Kind != "system" && u.canReactInConversation(conversation)
	canPin, pinLocalOnly := u.canPinInGroup(conversation)
	canPin = canPin && !m.Recalled && m.Kind != "system"
	isPinned := canPin && u.isMessagePinnedInGroup(conversation.GroupID, m.ID)

	f := u.state.File(m.FileID)
	isAttachment := m.Kind == "file" || m.Kind == "image"
	path := u.fileLocalPath[f.ID]
	available := path != "" && u.fileAvailable[f.ID]
	copyText := m.Text
	if m.IsRobot() {
		copyText = m.RobotCopyText()
	} else if isVoice {
		copyText = voiceRecordLabel(m)
	} else if isRD {
		copyText = remoteDesktopRecordLabel(*m.RemoteDesktop)
	}
	canCopy := (isAttachment && available) || (!isAttachment && copyText != "")

	btnCount := 1 // Delete is always available
	if canQuote {
		btnCount++
	}
	if canCopy {
		btnCount++
	}
	if canPin {
		btnCount++
	}
	if canRecall {
		btnCount++
	}

	padX := float32(4)
	gap := float32(2)
	totalBtns := btnCount
	dividerW := float32(0)
	if canReact {
		totalBtns += len(quickReactionMetas)
		dividerW = 7 // 1px divider + horizontal spacing
	}
	barW := padX*2 + float32(totalBtns)*hoverBarButtonSize + float32(max(0, totalBtns-1))*gap + dividerW
	barH := hoverBarHeight

	// Place the floating bar on the side opposite the sender+time header so it never
	// covers the timestamp/name on medium or wide bubbles. For narrow bubbles, lift
	// the bar cleanly above the header row instead.
	headerClearance := float32(84)
	onRight := u.messageOnRight(target.own)
	var x, y float32
	if target.bounds.Width >= barW+headerClearance {
		if onRight {
			x = target.bounds.X
		} else {
			x = target.bounds.Right() - barW
		}
		y = target.bounds.Y - barH - hoverBarGap
	} else {
		if onRight {
			x = target.bounds.Right() - barW
		} else {
			x = target.bounds.X
		}
		y = target.bounds.Y - barH - 22
	}
	x = min(max(x, timelineRect.X+8), max(timelineRect.X+8, timelineRect.Right()-barW-8))
	if y < timelineRect.Y+4 {
		// Flip below the bubble if the bubble is near the top edge of the timeline.
		y = min(target.bounds.Bottom()+hoverBarGap, timelineRect.Bottom()-barH-4)
	}
	barRect := ui.Rect{X: x, Y: y, Width: barW, Height: barH}
	hb.barRect = barRect

	var actQuote, actCopy, actPin, actRecall, actDelete bool
	reactEmoji := ""

	canvas.PushLayer(9)
	defer canvas.PopLayer()
	u.hoverBarPage.Draw(canvas, barRect, func() {
		ui.Part("message-hover-bar")
		ui.Row().Fill().PadSides(2, padX, 2, padX).Gap(gap).Radius(8).Items(ui.Center).Justify(ui.Center).
			Background(u.theme.Popover).Border(1, u.palette.border).Shadow(gfx.ShadowSM).Children(func() {
			if canReact {
				for i, meta := range quickReactionMetas {
					tip := i18n.T(meta.label)
					rbtn := ui.Row().Size(hoverBarButtonSize, hoverBarButtonSize).Radius(6).Center().
						Hover(ui.Look{}.Background(u.palette.hover)).
						HitWith(u.ids.collab.hoverBarReact[i], tip, gfx.HitOptions{
							Role:      gfx.RoleButton,
							Cursor:    gfx.PointerCursorHand,
							SkipFocus: true,
							Hint:      tip,
						}).
						Tooltip(tip).
						Children(func() {
							if bm, ok := reactionEmojiBitmap(meta.emoji); ok {
								ui.Image(bm).Size(15, 15)
							} else {
								ui.Text(meta.emoji).FontSize(textSize(13))
							}
						})
					if rbtn.Clicked() {
						reactEmoji = meta.emoji
					}
				}
				ui.Row().Width(1).Height(14).MarginX(2).Background(u.palette.border)
			}
			if canQuote {
				if u.hoverBarIconButton(u.ids.hoverBarQuote, Reply, i18n.T("引用"), false) {
					actQuote = true
				}
			}
			if canCopy {
				if u.hoverBarIconButton(u.ids.hoverBarCopy, Copy, i18n.T("复制"), false) {
					actCopy = true
				}
			}
			if canPin {
				pinIcon := Pin
				pinLabel := i18n.T("置顶消息")
				if pinLocalOnly {
					pinLabel = i18n.T("本机置顶")
				}
				if isPinned {
					pinIcon = collabIconPinOff
					pinLabel = i18n.T("取消置顶")
					if pinLocalOnly {
						pinLabel = i18n.T("取消本机置顶")
					}
				}
				if u.hoverBarPinButton(u.ids.collab.hoverBarPin, pinIcon, pinLabel, isPinned) {
					actPin = true
				}
			}
			if canRecall {
				if u.hoverBarIconButton(u.ids.hoverBarRecall, RotateCcw, i18n.T("撤回"), false) {
					actRecall = true
				}
			}
			if u.hoverBarIconButton(u.ids.hoverBarDelete, Trash2, i18n.T("删除"), true) {
				actDelete = true
			}
		})
	})

	switch {
	case reactEmoji != "":
		u.clearHoverBar()
		u.submit(domain.Command{
			Kind:           domain.ToggleMessageReaction,
			ConversationID: m.ConversationID,
			MessageID:      m.ID,
			Value:          reactEmoji,
		})
	case actQuote:
		u.clearHoverBar()
		u.setReplyTarget(m.ConversationID, m.ID)
		u.focusChat = true
		canvas.RequestFrame()
	case actCopy:
		u.clearHoverBar()
		var err error
		if isAttachment && available {
			err = app.SetClipboardFiles([]string{path})
		} else {
			err = app.SetClipboardText(copyText)
		}
		if err != nil {
			u.submit(domain.Command{Kind: domain.ReportError, Text: i18n.T("复制失败：") + err.Error()})
		} else {
			u.showToast(i18n.T("已复制"), "", components.ToastSuccess)
		}
	case actPin:
		u.clearHoverBar()
		if isPinned {
			u.submit(domain.Command{Kind: domain.UnpinGroupMessage, ConversationID: m.ConversationID, MessageID: m.ID})
		} else {
			u.submit(domain.Command{Kind: domain.PinGroupMessage, ConversationID: m.ConversationID, MessageID: m.ID})
		}
	case actRecall:
		u.clearHoverBar()
		u.recallOwnMessage(m)
	case actDelete:
		u.clearHoverBar()
		u.requestDeleteMessage(m)
	}
}

func (u *UI) hoverBarPinButton(id gfx.ID, icon gfx.Icon, label string, active bool) bool {
	fg := u.palette.secondaryText
	if active {
		fg = u.theme.Primary
	}
	btn := ui.Row().Size(hoverBarButtonSize, hoverBarButtonSize).Radius(6).Center().
		Hover(ui.Look{}.Background(u.palette.hover)).
		HitWith(id, label, gfx.HitOptions{
			Role:      gfx.RoleButton,
			Cursor:    gfx.PointerCursorHand,
			Selected:  active,
			SkipFocus: true,
			Hint:      label,
		}).
		Tooltip(label).
		Children(func() {
			ui.Icon(icon).Size(13.5, 13.5).Color(fg)
		})
	return btn.Clicked()
}

func (u *UI) hoverBarIconButton(id gfx.ID, icon gfx.Icon, label string, danger bool) bool {
	fg := u.palette.secondaryText
	hoverBg := u.palette.hover
	if danger {
		fg = u.palette.danger
		hoverBg = u.palette.danger.WithAlpha(0.12)
	}
	btn := ui.Row().Size(hoverBarButtonSize, hoverBarButtonSize).Radius(6).Center().
		Hover(ui.Look{}.Background(hoverBg)).
		HitWith(id, label, gfx.HitOptions{
			Role:      gfx.RoleButton,
			Cursor:    gfx.PointerCursorHand,
			SkipFocus: true,
			Hint:      label,
		}).
		Tooltip(label).
		Children(func() {
			ui.Icon(icon).Size(13.5, 13.5).Color(fg)
		})
	return btn.Clicked()
}
