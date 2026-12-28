package desktop

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

var collabIconMegaphone = viewerLineIcon(
	gfx.MoveTo(3, 11), gfx.LineTo(3, 13), gfx.QuadTo(3, 15, 5, 15),
	gfx.LineTo(7, 15), gfx.LineTo(18, 19), gfx.LineTo(18, 5),
	gfx.LineTo(7, 9), gfx.LineTo(5, 9), gfx.QuadTo(3, 9, 3, 11), gfx.ClosePath(),
	gfx.MoveTo(18, 9), gfx.QuadTo(21, 10, 21, 12), gfx.QuadTo(21, 14, 18, 15),
	gfx.MoveTo(7, 15), gfx.LineTo(8.5, 20),
)

var collabIconPinOff = viewerLineIcon(
	gfx.MoveTo(2, 2), gfx.LineTo(22, 22),
	gfx.MoveTo(12, 17), gfx.LineTo(12, 22),
	gfx.MoveTo(9, 9), gfx.LineTo(5, 13), gfx.LineTo(5, 15), gfx.LineTo(15, 15),
	gfx.MoveTo(15, 9.3), gfx.LineTo(15, 6), gfx.LineTo(17, 4), gfx.LineTo(9, 4),
)

type groupCollabIDs struct {
	annBar         gfx.ID
	annDrawerEntry gfx.ID
	annScope       gfx.ID
	annDismiss     gfx.ID
	annClose       gfx.ID
	annField       gfx.ID
	annNotify      gfx.ID
	annCopy        gfx.ID
	annClear       gfx.ID
	annSave        gfx.ID
	annCancel      gfx.ID
	pinBarJump     gfx.ID
	pinBarToggle   gfx.ID
	pinBarUnpin    gfx.ID
	pinListScope   gfx.ID
	pinListDismiss gfx.ID
	pinJumpIDs     [domain.MaxGroupPinnedMessages]gfx.ID
	pinUnpinIDs    [domain.MaxGroupPinnedMessages]gfx.ID
	hoverBarPin    gfx.ID
	hoverBarReact  [len(domain.QuickReactionEmojis)]gfx.ID
	messageMenuPin gfx.ID
}

type groupAnnouncementModalState struct {
	open       bool
	groupID    string
	field      ui.Field
	notifyChat bool
	err        string
}

type groupPinListState struct {
	open    bool
	groupID string
	anchor  ui.Rect
}

func (u *UI) initGroupCollabIDs() {
	sub := u.tree.Sub(u.ids.chat, u.tree.Name("group-collab"))
	dsub := u.tree.Sub(u.ids.dialog, u.tree.Name("group-collab-dialog"))
	ids := groupCollabIDs{
		annBar:         u.tree.ID(sub, "ann-bar"),
		annDrawerEntry: u.tree.ID(u.ids.dialog, "member-announcement"),
		annScope:       u.tree.ID(dsub, "ann-scope"),
		annDismiss:     u.tree.ID(dsub, "ann-dismiss"),
		annClose:       u.tree.ID(dsub, "ann-close"),
		annField:       u.tree.ID(dsub, "ann-field"),
		annNotify:      u.tree.ID(dsub, "ann-notify"),
		annCopy:        u.tree.ID(dsub, "ann-copy"),
		annClear:       u.tree.ID(dsub, "ann-clear"),
		annSave:        u.tree.ID(dsub, "ann-save"),
		annCancel:      u.tree.ID(dsub, "ann-cancel"),
		pinBarJump:     u.tree.ID(sub, "pin-bar-jump"),
		pinBarToggle:   u.tree.ID(sub, "pin-bar-toggle"),
		pinBarUnpin:    u.tree.ID(sub, "pin-bar-unpin"),
		pinListScope:   u.tree.ID(dsub, "pin-list-scope"),
		pinListDismiss: u.tree.ID(dsub, "pin-list-dismiss"),
		hoverBarPin:    u.tree.ID(sub, "hover-bar-pin"),
		messageMenuPin: u.tree.ID(u.ids.menu, "message-pin"),
	}
	for i := range ids.pinJumpIDs {
		ids.pinJumpIDs[i] = u.tree.ID(dsub, "pin-jump-"+intString(i))
		ids.pinUnpinIDs[i] = u.tree.ID(dsub, "pin-unpin-"+intString(i))
	}
	for i, meta := range quickReactionMetas {
		ids.hoverBarReact[i] = u.tree.ID(sub, "hover-react-"+meta.assetName)
	}
	u.ids.collab = ids
}

func (u *UI) canEditGroupAnnouncement(group domain.Group) bool {
	return group.ID != "" && !group.Left && !group.Dissolved &&
		group.OwnerID == u.state.Self.ID && group.Transport != domain.TransportIPMSG
}

func (u *UI) canPinInGroup(conv domain.Conversation) (allowed bool, localOnly bool) {
	if conv.Kind != "group" {
		return false, false
	}
	group := u.state.Group(conv.GroupID)
	if group.ID == "" || group.Left || group.Dissolved || !slices.Contains(group.Members, u.state.Self.ID) {
		return false, false
	}
	if group.Transport != domain.TransportGoIM {
		return true, true
	}
	return group.OwnerID == u.state.Self.ID, false
}

func (u *UI) isMessagePinnedInGroup(groupID, msgID string) bool {
	if groupID == "" || msgID == "" {
		return false
	}
	for _, p := range u.state.GroupCollabFor(groupID).Pins {
		if p.MessageID == msgID {
			return true
		}
	}
	return false
}

func (u *UI) openGroupAnnouncementModal(groupID string) {
	group := u.state.Group(groupID)
	if group.ID == "" || group.Transport == domain.TransportIPMSG {
		return
	}
	u.closeChatPickers()
	u.closeShellMenu()
	u.groupPinList.open = false
	u.moreOpen = false
	content := ""
	if ann := u.state.GroupCollabFor(group.ID).Announcement; ann != nil {
		content = normalizeDisplayLineBreaks(ann.Content)
	}
	u.groupAnnModal = groupAnnouncementModalState{
		open:       true,
		groupID:    group.ID,
		notifyChat: true,
	}
	u.groupAnnModal.field.SetText(content)
}

func (u *UI) closeGroupAnnouncementModal() {
	u.groupAnnModal = groupAnnouncementModalState{}
}

func (u *UI) groupCollabStickyHeight(conv domain.Conversation) float32 {
	if conv.Kind != "group" {
		return 0
	}
	collab := u.state.GroupCollabFor(conv.GroupID)
	barH := u.textExtent(33, 12)
	total := float32(0)
	if collab.Announcement != nil && strings.TrimSpace(collab.Announcement.Content) != "" {
		total += barH
	}
	if len(collab.Pins) > 0 {
		total += barH
	}
	return total
}

func (u *UI) drawGroupCollabStickyBars(conv domain.Conversation) ui.Box {
	if conv.Kind != "group" {
		return ui.Box{}
	}
	group := u.state.Group(conv.GroupID)
	collab := u.state.GroupCollabFor(conv.GroupID)
	barH := u.textExtent(33, 12)
	var pinAnchor ui.Box

	// 1. Group Announcement sticky bar
	if collab.Announcement != nil && strings.TrimSpace(collab.Announcement.Content) != "" {
		preview := compactSingleLine(collab.Announcement.Content)
		actionText := i18n.T("查看详情")
		if u.canEditGroupAnnouncement(group) {
			actionText = i18n.T("查看 / 编辑")
		}
		amber := ui.RGB(217, 119, 6)
		if u.isDark() {
			amber = ui.RGB(251, 191, 36)
		}
		ui.Column().FillWidth().Height(barH).Children(func() {
			row := ui.Row().FillWidth().Grow(1).PadX(chatContentInset).Items(ui.Center).Gap(8).
				Background(u.palette.fileCard).
				Hover(ui.Look{}.Background(u.palette.hover)).
				HitWith(u.ids.collab.annBar, i18n.T("群公告")+" · "+preview, gfx.HitOptions{
					Role:      gfx.RoleButton,
					Cursor:    gfx.PointerCursorHand,
					SkipFocus: true,
					Hint:      i18n.T("点击查看完整群公告"),
				}).Children(func() {
				ui.Icon(collabIconMegaphone).Size(14, 14).Color(amber).Shrink(0)
				ui.Text(i18n.T("群公告")).FontSize(textSize(11.5)).Weight(gfx.WeightSemibold).Color(u.theme.Foreground).Shrink(0)
				ui.Text(preview).FontSize(textSize(11.5)).Muted().Grow(1).Basis(0).Ellipsis()
				ui.Text(actionText).FontSize(textSize(11)).Color(u.palette.selectedText).Shrink(0)
			})
			ui.Row().FillWidth().Height(1).Background(u.palette.border)
			if row.Clicked() {
				u.openGroupAnnouncementModal(group.ID)
			}
		})
	}

	// 2. Group Pinned Messages sticky bar
	if len(collab.Pins) > 0 {
		first := collab.Pins[0]
		sender := strings.TrimSpace(first.SenderName)
		if sender == "" {
			sender = i18n.T("成员")
		}
		preview := strings.TrimSpace(first.Preview)
		if preview == "" {
			preview = i18n.T("[消息]")
		}
		canPin, _ := u.canPinInGroup(conv)
		ui.Column().FillWidth().Height(barH).Children(func() {
			pinAnchor = ui.Row().FillWidth().Grow(1).PadX(chatContentInset).Items(ui.Center).Gap(8).
				Background(u.palette.fileCard).Children(func() {
				jump := ui.Row().Grow(1).Basis(0).MinWidth(0).Height(barH-6).PadX(4).Radius(6).Items(ui.Center).Gap(6).
					Hover(ui.Look{}.Background(u.palette.hover)).
					HitWith(u.ids.collab.pinBarJump, i18n.T("定位置顶消息")+" · "+preview, gfx.HitOptions{
						Role:      gfx.RoleButton,
						Cursor:    gfx.PointerCursorHand,
						SkipFocus: true,
						Hint:      i18n.T("点击定位到该置顶消息"),
					}).Children(func() {
					ui.Icon(Pin).Size(13, 13).Color(u.theme.Primary).Shrink(0)
					if first.LocalOnly {
						ui.Row().PadSides(1, 5, 1, 5).Radius(4).Background(u.palette.mutedAvatar).Shrink(0).Children(func() {
							ui.Text(i18n.T("本机")).FontSize(textSize(10)).Weight(gfx.WeightMedium).Muted()
						})
					}
					ui.Text(sender + ":").FontSize(textSize(11.5)).Weight(gfx.WeightMedium).Color(u.theme.Foreground).Shrink(0)
					ui.Text(preview).FontSize(textSize(11.5)).Muted().Grow(1).Basis(0).Ellipsis()
				})
				if jump.Clicked() {
					u.jumpToPinnedMessage(conv.ID, first.MessageID)
				}
				if len(collab.Pins) > 1 {
					countLabel := i18n.T("置顶 ") + intString(len(collab.Pins))
					toggle := ui.Row().Height(22).PadSides(0, 7, 0, 8).Radius(6).Gap(3).Items(ui.Center).Shrink(0).
						Background(u.palette.incoming).Border(1, u.palette.border).
						Hover(ui.Look{}.Background(u.palette.hover)).
						HitWith(u.ids.collab.pinBarToggle, countLabel, gfx.HitOptions{
							Role:      gfx.RoleButton,
							Cursor:    gfx.PointerCursorHand,
							Selected:  u.groupPinList.open && u.groupPinList.groupID == group.ID,
							SkipFocus: true,
							Hint:      i18n.T("展开全部置顶消息"),
						}).Children(func() {
						ui.Text(countLabel).FontSize(textSize(10.5)).Weight(gfx.WeightMedium).Color(u.palette.selectedText)
						ui.Icon(ChevronDown).Size(12, 12).Color(u.palette.selectedText)
					})
					if toggle.Clicked() {
						if u.groupPinList.open && u.groupPinList.groupID == group.ID {
							u.groupPinList.open = false
						} else {
							u.closeChatPickers()
							u.moreOpen = false
							u.groupPinList = groupPinListState{open: true, groupID: group.ID}
						}
					}
				} else if canPin {
					unpin := ui.Row().Size(22, 22).Radius(5).Center().Shrink(0).
						Hover(ui.Look{}.Background(u.palette.danger.WithAlpha(0.12))).
						HitWith(u.ids.collab.pinBarUnpin, i18n.T("取消置顶"), gfx.HitOptions{
							Role:      gfx.RoleButton,
							Cursor:    gfx.PointerCursorHand,
							SkipFocus: true,
							Hint:      i18n.T("取消置顶"),
						}).Tooltip(i18n.T("取消置顶")).Children(func() {
						ui.Icon(u.iconX).Size(12.5, 12.5).Color(u.palette.secondaryText)
					})
					if unpin.Clicked() {
						u.submit(domain.Command{Kind: domain.UnpinGroupMessage, ConversationID: conv.ID, MessageID: first.MessageID})
					}
				}
			})
			ui.Row().FillWidth().Height(1).Background(u.palette.border)
		})
	}
	return pinAnchor
}

func (u *UI) jumpToPinnedMessage(convID, messageID string) {
	u.groupPinList.open = false
	for _, m := range u.messages {
		if m.ID == messageID && !m.Deleted {
			u.locateMessageID = messageID
			u.highlightMessageID = messageID
			u.invalidator.Invalidate()
			return
		}
	}
	u.showToast(i18n.T("该置顶消息不在本机历史记录中"), "", components.ToastWarning)
}

func (u *UI) drawGroupPinListPopover(canvas *gfx.Canvas, viewport ui.Rect) {
	if !u.groupPinList.open {
		return
	}
	conv := u.state.Conversation(u.selected)
	if conv.Kind != "group" || conv.GroupID != u.groupPinList.groupID {
		u.groupPinList.open = false
		return
	}
	pins := u.state.GroupCollabFor(conv.GroupID).Pins
	if len(pins) == 0 {
		u.groupPinList.open = false
		return
	}
	anchor := u.groupPinList.anchor
	if anchor.Width <= 0 || anchor.Height <= 0 {
		u.groupPinList.open = false
		return
	}
	canPin, _ := u.canPinInGroup(conv)
	width := min(max(anchor.Width-chatContentInset*2, 300), float32(460))
	rowH := u.textExtent(54, 18)
	listH := min(float32(len(pins))*rowH+12, float32(340))
	headerH := float32(34)
	cardH := headerH + listH
	x := min(max(anchor.Right()-width-chatContentInset, viewport.X+12), viewport.Right()-width-12)
	y := min(anchor.Bottom()+4, viewport.Bottom()-cardH-12)
	cardRect := ui.Rect{X: x, Y: y, Width: width, Height: cardH}

	canvas.PushLayer(66)
	defer canvas.PopLayer()
	canvas.PushFocusScope(u.ids.collab.pinListScope)
	defer canvas.PopFocusScope()
	canvas.HitWithOptions(u.ids.collab.pinListDismiss, viewport, i18n.T("关闭置顶列表"), gfx.HitOptions{
		Role: gfx.RoleButton, SkipFocus: true, Backdrop: true,
	})
	canvas.Block(cardRect)

	var jumpID, unpinID string
	u.dialogPage.Draw(canvas, cardRect, func() {
		ui.Part("group-pin-list")
		ui.Column().Fill().Radius(radiusCard).Clip().
			Background(u.palette.fileCard).Border(1, u.palette.border).Shadow(gfx.ShadowLG).Children(func() {
			ui.Row().FillWidth().Height(headerH).PadSides(0, 12, 0, 14).Items(ui.Center).Gap(6).Children(func() {
				ui.Icon(Pin).Size(13, 13).Color(u.theme.Primary)
				ui.Text(i18n.T("群置顶消息") + " (" + intString(len(pins)) + ")").FontSize(textSize(12)).Weight(gfx.WeightSemibold).Grow(1)
			})
			ui.Row().FillWidth().Height(1).Background(u.palette.border)
			ui.Scroll().Grow(1).FillWidth().Scrollbars().Pad(6).Gap(4).Children(func() {
				for i, pin := range pins {
					if i >= len(u.ids.collab.pinJumpIDs) {
						break
					}
					sender := strings.TrimSpace(pin.SenderName)
					if sender == "" {
						sender = i18n.T("成员")
					}
					preview := strings.TrimSpace(pin.Preview)
					if preview == "" {
						preview = i18n.T("[消息]")
					}
					meta := ""
					if pin.LocalOnly {
						meta = i18n.T("仅本机置顶")
					} else {
						by := i18n.T("群主")
						if pin.PinnedBy == u.state.Self.ID {
							by = i18n.T("我")
						} else if pin.PinnedBy != "" {
							if name := u.groupMemberName(conv.GroupID, pin.PinnedBy); name != "" {
								by = name
							}
						}
						meta = i18n.T("由 ") + by + i18n.T(" 置顶")
					}
					if !pin.PinnedAt.IsZero() {
						meta += " · " + shortFileDate(pin.PinnedAt)
					}
					ui.Row().FillWidth().PadSides(6, 8, 6, 8).Radius(8).Items(ui.Center).Gap(6).
						Background(u.palette.incoming).Children(func() {
						btn := ui.Column().Grow(1).Basis(0).MinWidth(0).Gap(3).Radius(6).PadSides(2, 4, 2, 4).
							Hover(ui.Look{}.Background(u.palette.hover)).
							HitWith(u.ids.collab.pinJumpIDs[i], sender+": "+preview, gfx.HitOptions{
								Role:      gfx.RoleButton,
								Cursor:    gfx.PointerCursorHand,
								SkipFocus: true,
								Hint:      i18n.T("点击定位到该置顶消息"),
							}).Children(func() {
							ui.Row().FillWidth().Items(ui.Center).Gap(5).Children(func() {
								ui.Text("#" + intString(i+1)).FontSize(textSize(10.5)).Muted().Shrink(0)
								if pin.LocalOnly {
									ui.Row().PadSides(1, 5, 1, 5).Radius(4).Background(u.palette.mutedAvatar).Shrink(0).Children(func() {
										ui.Text(i18n.T("本机")).FontSize(textSize(9.5)).Muted()
									})
								}
								ui.Text(sender).FontSize(textSize(12)).Weight(gfx.WeightMedium).Shrink(0)
								ui.Text(preview).FontSize(textSize(12)).Muted().Grow(1).Basis(0).Ellipsis()
							})
							ui.Text(meta).FontSize(textSize(10.5)).Muted().Ellipsis()
						})
						if btn.Clicked() {
							jumpID = pin.MessageID
						}
						if canPin {
							rm := ui.Row().Size(24, 24).Radius(6).Center().Shrink(0).
								Hover(ui.Look{}.Background(u.palette.danger.WithAlpha(0.14))).
								HitWith(u.ids.collab.pinUnpinIDs[i], i18n.T("取消置顶"), gfx.HitOptions{
									Role:      gfx.RoleButton,
									Cursor:    gfx.PointerCursorHand,
									SkipFocus: true,
									Hint:      i18n.T("取消置顶"),
								}).Tooltip(i18n.T("取消置顶")).Children(func() {
								ui.Icon(u.iconX).Size(13, 13).Color(u.palette.danger)
							})
							if rm.Clicked() {
								unpinID = pin.MessageID
							}
						}
					})
				}
			})
		})
	})

	switch {
	case canvas.Clicked(u.ids.collab.pinListDismiss):
		u.groupPinList.open = false
	case jumpID != "":
		u.jumpToPinnedMessage(conv.ID, jumpID)
	case unpinID != "":
		u.submit(domain.Command{Kind: domain.UnpinGroupMessage, ConversationID: conv.ID, MessageID: unpinID})
	}
}

func (u *UI) drawGroupAnnouncementModal(canvas *gfx.Canvas, viewport ui.Rect) {
	if !u.groupAnnModal.open {
		return
	}
	group := u.state.Group(u.groupAnnModal.groupID)
	if group.ID == "" || group.Transport == domain.TransportIPMSG {
		u.closeGroupAnnouncementModal()
		return
	}
	editable := u.canEditGroupAnnouncement(group)
	collab := u.state.GroupCollabFor(group.ID)
	current := ""
	meta := ""
	if collab.Announcement != nil {
		current = collab.Announcement.Content
		updater := i18n.T("群主")
		if collab.Announcement.UpdatedBy == u.state.Self.ID {
			updater = i18n.T("我")
		} else if collab.Announcement.UpdatedBy != "" {
			if name := u.groupMemberName(group.ID, collab.Announcement.UpdatedBy); name != "" {
				updater = name
			}
		}
		meta = updater
		if !collab.Announcement.UpdatedAt.IsZero() {
			meta += " · " + longDate(collab.Announcement.UpdatedAt)
		}
	}

	desc := i18n.T("群成员均可查看当前群公告。")
	if editable && group.Transport == domain.TransportNeiwangtong {
		desc = i18n.T("发布后将同步至内网通群内所有成员。")
	} else if editable {
		desc = i18n.T("发布后将自动同步至群内所有成员。")
	}
	bodyH := float32(256)
	if !editable {
		bodyH = 220
	}
	initialFocus := u.ids.collab.annClose
	if editable {
		initialFocus = u.ids.collab.annField
	}
	dialog := components.BeginDialog(canvas, u.theme, viewport, components.DialogOptions{
		Layer: 74, Scope: u.ids.collab.annScope, DismissID: u.ids.collab.annDismiss,
		CloseID: u.ids.collab.annClose, InitialFocusID: initialFocus,
		ContentSize: ui.Size{Width: 500}, FitBody: true, BodyHeight: bodyH,
		ButtonSize: dialogActionButtonSize,
	})
	layout := dialog.Begin(i18n.T("群公告"), desc)

	u.dialogPage.Draw(canvas, layout.Body, func() {
		ui.Column().Fill().Gap(10).Children(func() {
			if editable {
				ui.TextArea(&u.groupAnnModal.field, i18n.T("群公告正文"), i18n.T("输入群公告内容，最多 1000 字…"), ui.WithID(u.ids.collab.annField)).
					FillWidth().Grow(1).MinHeight(140)
				charCount := utf8.RuneCountInString(strings.TrimSpace(u.groupAnnModal.field.Text()))
				ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
					cb := ui.Checkbox(&u.groupAnnModal.notifyChat, i18n.T("同步发送群通知消息")).
						Hit(u.ids.collab.annNotify, i18n.T("同步发送群通知消息"))
					_ = cb
					ui.Spacer()
					cntText := intString(charCount) + " / " + intString(domain.MaxGroupAnnouncementRunes)
					t := ui.Text(cntText).FontSize(textSize(11))
					if charCount > domain.MaxGroupAnnouncementRunes {
						t.Color(u.palette.danger)
					} else {
						t.Muted()
					}
				})
				if u.groupAnnModal.err != "" {
					ui.Text(u.groupAnnModal.err).FontSize(textSize(11)).Color(u.palette.danger)
				}
			} else {
				if meta != "" {
					ui.Text(i18n.T("更新于 ") + meta).FontSize(textSize(11)).Muted()
				}
				ui.Part("group-announcement-readonly")
				ui.Scroll().FillWidth().Grow(1).Scrollbars().Pad(12).Radius(radiusControl).
					Background(u.palette.incoming).Border(1, u.palette.border).Children(func() {
					if current == "" {
						ui.Text(i18n.T("暂未设置群公告")).FontSize(textSize(13)).Muted()
					} else {
						ui.Wrap(normalizeDisplayLineBreaks(current)).FillWidth().FontSize(textSize(13.5)).LineHeight(textSize(21))
					}
				})
			}
		})
	})

	if editable {
		actions := make([]components.ButtonAction, 0, 3)
		if current != "" {
			actions = append(actions, components.ButtonAction{
				ID: u.ids.collab.annClear, Label: i18n.T("清空公告"),
				Variant: components.ButtonDanger, Outline: true,
			})
		}
		actions = append(actions,
			components.ButtonAction{ID: u.ids.collab.annCancel, Label: i18n.T("取消"), Outline: true},
			components.ButtonAction{ID: u.ids.collab.annSave, Label: i18n.T("发布公告"), Variant: components.ButtonPrimary},
		)
		paintDialogActions(canvas, u.theme, layout.Footer, actions...)
	} else {
		actions := make([]components.ButtonAction, 0, 2)
		if current != "" {
			actions = append(actions, components.ButtonAction{ID: u.ids.collab.annCopy, Label: i18n.T("复制公告"), Outline: true})
		}
		actions = append(actions, components.ButtonAction{ID: u.ids.collab.annCancel, Label: i18n.T("关闭"), Variant: components.ButtonPrimary})
		paintDialogActions(canvas, u.theme, layout.Footer, actions...)
	}
	dialog.End()

	switch {
	case canvas.Clicked(u.ids.collab.annDismiss), canvas.Clicked(u.ids.collab.annClose), canvas.Clicked(u.ids.collab.annCancel):
		u.closeGroupAnnouncementModal()
	case !editable && current != "" && canvas.Clicked(u.ids.collab.annCopy):
		text := current
		canvas.AfterPaint(func() {
			if err := app.SetClipboardText(text); err != nil {
				u.showToast(i18n.T("复制失败"), err.Error(), components.ToastError)
			} else {
				u.showToast(i18n.T("已复制"), "", components.ToastSuccess)
			}
		})
		u.closeGroupAnnouncementModal()
	case editable && current != "" && canvas.Clicked(u.ids.collab.annClear):
		u.submit(domain.Command{Kind: domain.SetGroupAnnouncement, GroupID: group.ID, Text: "", Bool: false})
		u.closeGroupAnnouncementModal()
	case editable && canvas.Clicked(u.ids.collab.annSave):
		body := strings.TrimSpace(u.groupAnnModal.field.Text())
		if utf8.RuneCountInString(body) > domain.MaxGroupAnnouncementRunes {
			u.groupAnnModal.err = i18n.T("群公告最多 1000 个字符")
			return
		}
		u.submit(domain.Command{
			Kind:    domain.SetGroupAnnouncement,
			GroupID: group.ID,
			Text:    body,
			Bool:    u.groupAnnModal.notifyChat,
		})
		u.closeGroupAnnouncementModal()
	}
}
