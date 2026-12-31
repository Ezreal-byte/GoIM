package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func (u *UI) drawChat(canvas *gfx.Canvas, bounds ui.Rect) {
	conversation := u.state.Conversation(u.selected)
	u.surface.filesPane = ui.Rect{}
	u.chatMoreBounds = ui.Rect{}
	if u.drawer != "" && conversation.ID == "" {
		u.closeDrawer()
	}
	if u.drawer != "" {
		panel := bounds
		// On compact windows the inspector occupies the workspace, with a clear
		// close action. Keep hidden chat controls out of the hit tree entirely.
		if bounds.Width >= 800 {
			panel.Width = min(u.theme.Metrics.ScaledText(324), bounds.Width*.38)
			panel.X = bounds.Right() - panel.Width
			bounds.Width -= panel.Width
			u.drawChatSurface(canvas, bounds, conversation)
		}
		if u.drawer == "members" {
			u.drawMemberPane(canvas, panel)
		} else {
			u.drawChatFilesPane(canvas, panel)
		}
	} else {
		u.drawChatSurface(canvas, bounds, conversation)
	}
	// The image viewer is a shell-level overlay so it stays above menus and
	// dialogs; the shell paints drawChatImageViewer after drawOverlays.
}

// chatTimeline records the last layout for unread handling and search. Viva
// owns the live scroll state and can reuse it when a scroll area disappears.
type chatTimeline struct {
	conversation string
	offset       float32
	maxOffset    float32
	atEnd        bool
}

type chatUnreadBannerState struct {
	conversation string
	count        int
	firstID      string
}

type fileCardClickState struct {
	fileID    string
	path      string
	directory bool
	at        time.Time
	bounds    ui.Rect
}

type chatImageVisibility struct {
	path string
	box  ui.Box
}

func (u *UI) captureUnreadBanner(conversationID string) {
	u.chatUnreadBanner = chatUnreadBannerState{}
	if conversationID == "" {
		return
	}
	conv := u.state.Conversation(conversationID)
	if conv.ID == "" || conv.Unread <= 0 {
		return
	}
	msgs := u.state.ChatMessages(conversationID)
	seen := 0
	firstID := ""
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.SenderID == u.state.Self.ID || m.Kind == "system" || m.Recalled {
			continue
		}
		seen++
		firstID = m.ID
		if seen >= conv.Unread {
			break
		}
	}
	if firstID == "" {
		return
	}
	u.chatUnreadBanner = chatUnreadBannerState{
		conversation: conversationID,
		count:        conv.Unread,
		firstID:      firstID,
	}
}

func (u *UI) drawChatSurface(canvas *gfx.Canvas, bounds ui.Rect, conversation domain.Conversation) {
	canvas.Fill(bounds, u.palette.chat)
	if u.drawChatBackground(canvas, bounds) {
		// Viva composites images after shapes in each layer. Move the tint,
		// message cards, and controls above the wallpaper as one surface.
		canvas.PushLayer(1)
		defer canvas.PopLayer()
		canvas.Fill(bounds, u.palette.chat.WithAlpha(float32(u.state.Settings.BackgroundTransparency)/100))
	}
	if conversation.ID == "" {
		u.timeline = chatTimeline{}
		clear(u.hoverBar.targets)
		u.hoverBar.targets = u.hoverBar.targets[:0]
		u.clearHoverBar()
		u.chatPage.Draw(canvas, bounds, func() {
			ui.Column().Fill().Children(func() {
				u.drawChatEmpty()
			})
		})
		return
	}
	surface := u.surface
	readOnlyReason := u.chatReadOnlyReason(conversation)
	composerMinimum := chatComposerMinHeight
	if readOnlyReason != "" {
		composerMinimum = chatReadOnlyMinHeight
	} else if u.hasActiveQuote(conversation.ID) {
		composerMinimum += u.composerQuoteBarHeight()
	}
	var timeline, moreButton, pinAnchor ui.Box
	u.locateMessageBox = ui.Box{}
	u.unreadAnchorBox = ui.Box{}
	u.chatImageBoxes = u.chatImageBoxes[:0]
	clear(u.hoverBar.targets)
	u.hoverBar.targets = u.hoverBar.targets[:0]
	wasScrollingToEnd := u.chatScrollToEnd
	stickyHeight := u.groupCollabStickyHeight(conversation)
	u.chatPage.Draw(canvas, bounds, func() {
		ui.Column().Fill().Children(func() {
			moreButton = u.drawChatHeader(conversation)
			searchVisible := u.chatFind.open
			if searchVisible {
				u.drawChatSearchBar()
			}
			pinAnchor = u.drawGroupCollabStickyBars(conversation)
			surface.layoutHistory(bounds.Height-(u.textExtent(chatHeaderExtent, 32)-chatHeaderExtent)-stickyHeight, composerMinimum, searchVisible)
			ui.Column().Height(surface.history.Pos).Children(func() {
				timeline = u.drawChatTimeline(conversation)
			})
			ui.Splitter(&surface.history).
				Mins(chatHistoryMinHeight, composerMinimum).
				Label(i18n.T("调整聊天记录和输入框高度"))
			ui.Row().Grow(1).Basis(0).Children(func() {
				if readOnlyReason != "" {
					u.drawChatReadOnly(conversation, readOnlyReason)
				} else {
					u.drawComposer()
				}
			})
		})
	})
	if moreButton.Valid() {
		u.chatMoreBounds = moreButton.Rect()
	}
	if pinAnchor.Valid() {
		u.groupPinList.anchor = pinAnchor.Rect()
	} else {
		u.groupPinList.anchor = ui.Rect{}
	}
	u.timeline = chatTimeline{conversation: conversation.ID, atEnd: true}
	if timeline.Valid() {
		scroll := timeline.ScrollState()
		if u.chatFind.restorePending && !u.chatFind.savedAtEnd {
			// The full history has been measured again. Resume following from
			// the restored position, so it stays put if it is above the end.
			scroll.Follow(true)
			scroll.ScrollTo(scroll.Offset)
		}
		u.timeline.offset, u.timeline.maxOffset, u.timeline.atEnd = scroll.Offset, scroll.Max(), scroll.AtEnd()
		if u.locateMessageID != "" && u.locateMessageBox.Valid() {
			rect := u.locateMessageBox.Rect()
			scroll.ScrollTo(scroll.Offset + rect.Y - timeline.Rect().Y - max((timeline.Rect().Height-rect.Height)/2, 0))
			u.locateMessageID = ""
			canvas.RequestFrame()
		}
		u.scheduleVisibleChatGIFs(canvas, timeline.Rect())
		u.drawChatJumpPills(canvas, timeline.Rect(), conversation, wasScrollingToEnd)
		u.resolveHoverBarTargets(timeline.Rect())
		u.drawMessageHoverBar(canvas, timeline.Rect(), conversation)
	} else {
		u.clearHoverBar()
	}
	u.chatFind.restorePending = false
	if u.dragging && u.composerBox.Valid() {
		region := u.composerBox.Rect()
		overlay := ui.Rect{
			X: region.X + chatContentInset, Y: region.Y + 8,
			Width: max(region.Width-2*chatContentInset, 0), Height: max(region.Height-16, 0),
		}
		canvas.PushLayer(10)
		defer canvas.PopLayer()
		canvas.Rounded(overlay, radiusControl, u.palette.chat.WithAlpha(0.96))
		canvas.DashedRoundedOutline(overlay, radiusControl, 1.5, u.theme.MutedForeground)
		canvas.LabelCenter(i18n.T("松开以添加到草稿"), overlay, gfx.TextStyle{
			Size: u.theme.Metrics.ScaledText(16), Weight: gfx.WeightMedium, Color: u.theme.Foreground,
		})
	}
}

func (u *UI) drawChatEmpty() {
	ui.Column().Fill().Items(ui.Center).Justify(ui.Center).Pad(42).Gap(12).Children(func() {
		ui.Row().Size(62, 62).Radius(18).Background(u.palette.mutedAvatar).Items(ui.Center).
			Justify(ui.Center).Children(func() {
			ui.Icon(u.iconMessage).Size(28, 28).Color(u.palette.secondaryText)
		})
		ui.Text(i18n.T("选择一段会话开始聊天")).FontSize(textSize(16)).Weight(gfx.WeightMedium)
		ui.Paragraph(i18n.T("消息只在局域网内直连。联系人上线后会自动出现，也可以手动输入地址连接。"), 3).
			MaxWidth(430).FontSize(textSize(13)).Muted().TextCenter().LineHeight(textSize(20))
		ui.Row().Gap(10).Justify(ui.Center).Children(func() {
			connect := namedButton(u.ids.chatEmptyConnect, i18n.T("手动连接")).Outline()
			if connect.Clicked() {
				u.openConnect()
			}
			compose := namedButton(u.ids.chatEmptyCompose, i18n.T("创建群聊"))
			if compose.Clicked() {
				u.openCompose("create", "")
			}
		})
		ui.Row().Height(10)
	})
}

func (u *UI) drawChatHeader(conversation domain.Conversation) ui.Box {
	title := u.conversationTitle(conversation)
	avatarName := title
	avatar := ""
	online := false
	subtitle := i18n.T("离线")
	var group domain.Group
	if conversation.Kind == "group" {
		group = u.state.Group(conversation.GroupID)
		avatar = group.Avatar
		total, active := u.groupCounts(group)
		if total > 0 {
			title += " (" + intString(total) + ")"
		}
		online = active > 0
		subtitle = intString(active) + i18n.T(" 人在线")
		switch {
		case group.Dissolved:
			online = false
			subtitle = i18n.T("群聊已解散 · 仅可查看历史")
		case group.Left:
			online = false
			subtitle = i18n.T("已退出群聊 · 仅可查看历史")
		}
	} else if peer := u.state.Peer(conversation.PeerID); peer.ID != "" {
		online = peer.VisibleOnline()
		if online {
			subtitle = peerPresenceLabel(peer)
			if peer.Address != "" {
				subtitle += " · " + peer.Address
			}
		} else if !peer.LastSeen.IsZero() {
			subtitle = i18n.T("上次在线 ") + relativeTime(peer.LastSeen)
		}
	}

	var searchButton, fileButton, memberButton, moreButton ui.Box
	memberShown := false
	headerHeight := u.textExtent(chatHeaderExtent, 32)
	ui.Column().Height(headerHeight).FillWidth().Children(func() {
		ui.Row().Grow(1).FillWidth().PadX(chatContentInset).Items(ui.Center).Gap(10).Children(func() {
			if conversation.Kind == "direct" {
				peer := u.state.Peer(conversation.PeerID)
				avatar = peer.Avatar
				if peer.Name != "" {
					avatarName = peer.Name
				}
			}
			u.withAnimatedAvatar(func() {
				if conversation.Kind == "direct" {
					u.chatPeerAvatar(u.ids.chatHeaderAvatar, conversation.PeerID, avatarName, avatar, 34)
				} else {
					u.drawGroupAvatar(group, 34, online, false, u.palette.chat)
				}
			})
			ui.Column().Grow(1).Basis(0).MinWidth(0).Gap(1).Justify(ui.Center).Children(func() {
				if conversation.Kind == "direct" && conversation.PeerID != "" {
					username := remarkUsername(u.state.Peer(conversation.PeerID))
					ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Children(func() {
						nameBox := ui.Row().MinWidth(0).PadSides(1, 5, 1, 3).Radius(6).Items(ui.Center).Gap(6).
							Hover(ui.Look{}.Background(u.palette.hover)).
							HitWith(u.ids.chatHeaderName, i18n.T("查看资料")+" · "+title, gfx.HitOptions{
								Role:      gfx.RoleButton,
								Cursor:    gfx.PointerCursorHand,
								SkipFocus: true,
								Hint:      i18n.T("查看联系人资料"),
							}).Children(func() {
							ui.Text(title).Color(u.theme.Foreground).FontSize(textSize(15)).Weight(gfx.WeightSemibold).Ellipsis()
							if username != "" {
								ui.Text(username).FontSize(textSize(13)).Muted().MaxWidth(140).Ellipsis()
							}
						})
						if nameBox.Clicked() {
							u.openMemberProfileFromBox(conversation.PeerID, nameBox)
						}
					})
				} else {
					u.peerNameLine(title, "", 15)
				}
				ui.Row().Items(ui.Center).Gap(6).Children(func() {
					typing := conversation.Kind == "direct" && u.state.IsPeerTyping(conversation.PeerID)
					if typing {
						ui.Row().Size(6, 6).Radius(3).Background(u.palette.success)
						ui.Text(i18n.T("对方正在输入…")).FontSize(textSize(11.5)).Weight(gfx.WeightMedium).Color(u.palette.successText).Ellipsis()
					} else {
						if online && conversation.Kind == "direct" {
							ui.Row().Size(6, 6).Radius(3).Background(u.palette.success)
						}
						ui.Text(subtitle).FontSize(textSize(11.5)).Muted().Ellipsis()
					}
				})
			})
			ui.Row().Items(ui.Center).Gap(3).Children(func() {
				searchButton = u.chatHeaderIconButton(u.ids.chatHeaderSearch, u.iconSearch, i18n.T("搜索当前会话"), u.chatFind.open)
				fileButton = u.chatHeaderIconButton(u.ids.chatHeaderFile, u.iconFolder, i18n.T("聊天文件"), u.drawer == "files")
				if conversation.Kind == "group" {
					group := u.state.Group(conversation.GroupID)
					if group.ID == "" || (!group.Left && !group.Dissolved) {
						memberButton = u.chatHeaderIconButton(u.ids.chatHeaderMembers, u.iconUsers, i18n.T("群聊成员"), u.drawer == "members")
						memberShown = true
					}
				}
				moreButton = u.chatHeaderIconButton(u.ids.chatHeaderMore, u.iconMore, i18n.T("更多会话操作"), u.moreOpen)
			})
		})
		ui.Row().FillWidth().Height(1).Background(u.palette.border)
	})
	if searchButton.Clicked() {
		u.moreOpen = false
		u.openChatSearch()
	}
	if fileButton.Clicked() {
		u.toggleFilesPane()
	}
	if memberShown && memberButton.Clicked() {
		u.closeChatPickers()
		if u.drawer == "members" {
			u.requestCloseDrawer()
			return moreButton
		}
		u.drawer = "members"
		u.memberSearch.SetText("")
		u.activeFileID = ""
		u.memberMenu = ""
		u.moreOpen = false
	}
	if moreButton.Clicked() {
		u.moreOpen = !u.moreOpen
	}
	return moreButton
}

func (u *UI) chatHeaderIconButton(id gfx.ID, icon gfx.Icon, label string, active bool) ui.Box {
	background := ui.Color{}
	iconColor := u.palette.icon
	if active {
		background = u.palette.selected
		iconColor = u.palette.selectedText
	}
	return ui.Row().Size(32, 32).Radius(7).Center().
		Background(background).
		Hover(ui.Look{}.Background(u.palette.hover)).
		Focus(ui.Look{}.Ring(1.5, u.theme.Ring)).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Selected: active, Hint: label}).
		Children(func() {
			ui.Icon(icon).Size(18, 18).Color(iconColor)
		})
}

func (u *UI) drawChatTimeline(conversation domain.Conversation) ui.Box {
	messages := u.visibleChatMessages()
	if len(messages) == 0 {
		ui.Column().Grow(1).Items(ui.Center).Justify(ui.Center).Gap(10).Children(func() {
			ui.Row().Size(50, 50).Radius(15).Background(u.palette.mutedAvatar).Items(ui.Center).
				Justify(ui.Center).Children(func() {
				icon := u.iconMessageSquare
				if u.chatFind.open && u.chatFind.query != "" {
					icon = u.iconSearch
				}
				ui.Icon(icon).Size(23, 23).Color(u.palette.secondaryText)
			})
			if u.chatFind.open && u.chatFind.query != "" {
				ui.Text(i18n.T("没有匹配的消息")).FontSize(textSize(16)).Weight(gfx.WeightMedium)
				ui.Text(i18n.T("换一个关键词，搜索消息文字或文件名。")).FontSize(textSize(12)).Muted().TextCenter()
			} else {
				ui.Text(i18n.T("还没有消息")).FontSize(textSize(16)).Weight(gfx.WeightMedium)
				hint := i18n.T("发送一条消息开始聊天。")
				if conversation.Kind == "group" {
					hint = i18n.T("发送第一条群消息，邀请会在成员确认后生效。")
				}
				ui.Text(hint).FontSize(textSize(12)).Muted().TextCenter()
			}
		})
		return ui.Box{}
	}

	restoreOffset := u.chatFind.restorePending && !u.chatFind.savedAtEnd
	ui.Part("message-history")
	area := ui.Scroll().Grow(1).Follow(!restoreOffset).Scrollbars().MarginBottom(12)
	if !u.chatFind.open {
		area.Justify(ui.End)
	}
	scroll := area.ScrollState()
	if restoreOffset {
		scroll.ScrollTo(u.chatFind.savedOffset)
	} else if u.chatFind.restorePending {
		scroll.ScrollToEnd()
	}
	area.Children(func() {
		ui.Column().FillWidth().PadSides(14, chatContentInset, 6, chatContentInset).Gap(16).Children(func() {
			lastDay := ""
			for _, message := range messages {
				day := message.CreatedAt.Local().Format("2006-01-02")
				if message.CreatedAt.IsZero() {
					day = ""
				}
				if day != lastDay {
					if day != "" {
						u.drawDateSeparator(message.CreatedAt)
					}
					lastDay = day
				}
				ui.Key(message.ID)
				box := ui.Column().FillWidth()
				if u.highlightMessageID == message.ID {
					box.Background(u.palette.selected).Radius(10).PadY(6)
				}
				u.avatarTimelineMode = true
				box.Children(func() { u.drawMessage(conversation, message) })
				u.avatarTimelineMode = false
				if message.Kind == "image" && message.FileID != "" && !message.Recalled {
					if imgPath := u.fileLocalPath[message.FileID]; imgPath != "" {
						u.chatImageBoxes = append(u.chatImageBoxes, chatImageVisibility{path: imgPath, box: box})
					}
				}
				if message.SenderID != "" && message.Kind != "system" && !message.Recalled {
					avatarPath := ""
					if message.SenderID == u.state.Self.ID {
						avatarPath = u.selfAvatarPath()
					} else {
						avatarPath = u.state.Peer(message.SenderID).Avatar
					}
					if avatarPath != "" && (len(u.gifCache[avatarPath].frames) > 1 || u.gifEvicted[avatarPath]) {
						u.chatImageBoxes = append(u.chatImageBoxes, chatImageVisibility{path: avatarPath, box: box})
					}
				}
				if u.locateMessageID == message.ID {
					u.locateMessageBox = box
				}
				if u.chatUnreadBanner.conversation == conversation.ID && u.chatUnreadBanner.firstID == message.ID {
					u.unreadAnchorBox = box
				}
			}
		})
	})
	if u.chatScrollToEnd {
		scroll.ScrollToEnd()
		u.chatScrollToEnd = false
	}
	return area
}

func (u *UI) drawChatJumpPills(canvas *gfx.Canvas, area ui.Rect, conversation domain.Conversation, wasScrollingToEnd bool) {
	if u.chatFind.open || area.Width <= 0 || area.Height <= 0 {
		return
	}
	// Evaluate top unread banner visibility once the initial scroll-to-end settles.
	showTop := false
	if u.chatUnreadBanner.conversation != conversation.ID {
		u.chatUnreadBanner = chatUnreadBannerState{}
	} else if u.chatUnreadBanner.count > 0 {
		if wasScrollingToEnd {
			canvas.RequestFrame()
		} else if u.timeline.maxOffset <= 0 || !u.unreadAnchorBox.Valid() {
			u.chatUnreadBanner = chatUnreadBannerState{}
		} else if u.unreadAnchorBox.Rect().Y >= area.Y-4 {
			u.chatUnreadBanner = chatUnreadBannerState{}
		} else {
			showTop = true
		}
	}

	showBottom := u.timeline.maxOffset > 0 && !u.timeline.atEnd &&
		(conversation.Unread > 0 || u.timeline.maxOffset-u.timeline.offset > 36)
	if !showTop && !showBottom {
		return
	}

	canvas.PushLayer(8)
	defer canvas.PopLayer()

	pillHeight := max(float32(32), u.textExtent(32, 14))
	maxPillWidth := min(max(area.Width-32, 120), float32(240))
	rightEdge := area.Right() - 16

	if showTop {
		label := formatUnreadPillCount(u.chatUnreadBanner.count) + i18n.T(" 条未读消息")
		topRect := ui.Rect{
			X:      rightEdge - maxPillWidth,
			Y:      area.Y + 12,
			Width:  maxPillWidth,
			Height: pillHeight,
		}
		var clicked bool
		u.chatJumpTopPage.Draw(canvas, topRect, func() {
			ui.Row().Fill().Justify(ui.End).Items(ui.Center).Children(func() {
				pill := ui.Row().Height(pillHeight).PadSides(0, 13, 0, 11).Radius(pillHeight/2).
					Gap(6).Items(ui.Center).
					Background(u.theme.Popover).Border(1, u.palette.border).Shadow(gfx.ShadowSM).
					Hover(ui.Look{}.Background(u.palette.hover)).
					Focus(ui.Look{}.Ring(1.5, u.theme.Ring)).
					HitWith(u.ids.chatJumpUnread, label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Hint: i18n.T("跳转到最早未读消息")}).
					Children(func() {
						ui.Icon(ChevronUp).Size(15, 15).Color(u.theme.Primary)
						ui.Text(label).FontSize(textSize(12)).Weight(gfx.WeightMedium).Color(u.theme.Primary)
					})
				clicked = pill.Clicked()
			})
		})
		if clicked {
			u.locateMessageID = u.chatUnreadBanner.firstID
			u.highlightMessageID = u.chatUnreadBanner.firstID
			u.chatUnreadBanner = chatUnreadBannerState{}
			canvas.RequestFrame()
		}
	}

	if showBottom {
		hasUnread := conversation.Unread > 0
		label := i18n.T("回到底部")
		bg := u.theme.Popover
		fg := u.theme.Foreground
		border := u.palette.border
		hoverBg := u.palette.hover
		if hasUnread {
			label = formatUnreadPillCount(conversation.Unread) + i18n.T(" 条新消息")
			bg = u.theme.Primary
			fg = u.theme.PrimaryForeground
			border = u.theme.Primary
			hoverBg = bg.Mix(fg, 0.1)
		}
		bottomRect := ui.Rect{
			X:      rightEdge - maxPillWidth,
			Y:      area.Bottom() - pillHeight - 12,
			Width:  maxPillWidth,
			Height: pillHeight,
		}
		var clicked bool
		u.chatJumpBottomPage.Draw(canvas, bottomRect, func() {
			ui.Row().Fill().Justify(ui.End).Items(ui.Center).Children(func() {
				pill := ui.Row().Height(pillHeight).PadSides(0, 13, 0, 11).Radius(pillHeight/2).
					Gap(6).Items(ui.Center).
					Background(bg).Border(1, border).Shadow(gfx.ShadowSM).
					Hover(ui.Look{}.Background(hoverBg)).
					Focus(ui.Look{}.Ring(1.5, u.theme.Ring)).
					HitWith(u.ids.chatJumpBottom, label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Hint: label}).
					Children(func() {
						ui.Icon(ChevronDown).Size(15, 15).Color(fg)
						ui.Text(label).FontSize(textSize(12)).Weight(gfx.WeightMedium).Color(fg)
					})
				clicked = pill.Clicked()
			})
		})
		if clicked {
			u.chatScrollToEnd = true
			u.chatUnreadBanner = chatUnreadBannerState{}
			u.highlightMessageID = ""
			canvas.RequestFrame()
		}
	}
}

func formatUnreadPillCount(count int) string {
	if count > 99 {
		return "99+"
	}
	return intString(count)
}

func (u *UI) drawDateSeparator(at time.Time) {
	ui.Row().FillWidth().PadY(2).Items(ui.Center).Justify(ui.Center).Children(func() {
		ui.Row().PadSides(3, 10, 3, 10).Radius(99).Background(u.palette.mutedAvatar).Items(ui.Center).Children(func() {
			ui.Text(friendlyDay(at)).FontSize(textSize(11)).Muted().Ellipsis()
		})
	})
}

func (u *UI) drawMessage(conversation domain.Conversation, message domain.Message) {
	if message.Recalled {
		u.drawRecalledMessage(conversation, message)
		return
	}
	if isVoiceRecord(message) {
		bubbleWidth := min(float32(620), max(float32(250), ui.PageBounds().Width*0.64))
		u.drawVoiceRecord(conversation, message, bubbleWidth)
		return
	}
	if message.RemoteDesktop != nil {
		bubbleWidth := min(float32(620), max(float32(250), ui.PageBounds().Width*0.64))
		u.drawRemoteDesktopRecord(conversation, message, bubbleWidth)
		return
	}
	if message.Kind == "system" {
		ui.Row().FillWidth().Justify(ui.Center).Children(func() {
			ui.Column().MaxWidthPercent(80).PadSides(4, 12, 4, 12).Radius(99).
				Background(u.palette.mutedAvatar).Children(func() {
				ui.Text(message.Text).FontSize(textSize(11)).Muted().TextCenter().MaxLines(3)
			})
		})
		return
	}
	own := message.SenderID == u.state.Self.ID
	if conversation.Kind == "direct" && message.SenderID == "" {
		own = false
	}
	bubbleWidth := min(float32(620), max(float32(250), ui.PageBounds().Width*0.64))

	if message.IsRobot() {
		u.drawRobotMessage(conversation, message, own, bubbleWidth)
		return
	}

	switch message.Kind {
	case "image":
		u.drawImageMessage(conversation, message, own, bubbleWidth)
	case "file":
		u.drawFileMessage(conversation, message, own, bubbleWidth)
	case "print":
		u.drawPrintMessage(conversation, message, own, bubbleWidth)
	default:
		u.drawTextMessage(conversation, message, own, bubbleWidth)
	}
}

func (u *UI) chatLeftAligned() bool {
	return domain.NormalizeChatLayout(u.state.Settings.ChatLayout) == domain.ChatLayoutLeft
}

func (u *UI) messageOnRight(own bool) bool {
	return own && !u.chatLeftAligned()
}

func (u *UI) drawMessageHeader(conversation domain.Conversation, message domain.Message, own bool, maxWidth float32) {
	ui.Row().MaxWidth(maxWidth).Items(ui.Center).Gap(6).Children(func() {
		if own {
			if u.messageOnRight(true) {
				u.messageTime(message, true)
				ui.Text(i18n.T("我")).FontSize(textSize(11.5)).Weight(gfx.WeightMedium).Color(u.palette.secondaryText)
			} else {
				ui.Text(i18n.T("我")).FontSize(textSize(11.5)).Weight(gfx.WeightMedium).Color(u.palette.selectedText)
				u.messageTime(message, true)
			}
			return
		}
		name := u.messageSenderName(conversation, message)
		if name != "" {
			ui.Column().MaxWidth(max(float32(80), maxWidth-72)).MinWidth(0).Children(func() {
				ui.Text(name).FontSize(textSize(11.5)).Weight(gfx.WeightMedium).Color(u.palette.secondaryText).Ellipsis()
			})
		}
		u.messageTime(message, false)
	})
}

func (u *UI) drawTextMessage(conversation domain.Conversation, message domain.Message, own bool, maxWidth float32) {
	if u.messageOnRight(own) {
		ui.Row().FillWidth().Justify(ui.End).Items(ui.Start).Gap(10).Children(func() {
			ui.Column().MaxWidth(maxWidth).Gap(4).Items(ui.End).Children(func() {
				u.drawMessageHeader(conversation, message, true, maxWidth)
				u.messageBubble(conversation, message, true, maxWidth)
				u.drawMessageReactions(conversation, message, true, maxWidth)
			})
			u.ownMessageAvatar()
		})
		return
	}
	ui.Row().FillWidth().Justify(ui.Start).Items(ui.Start).Gap(10).Children(func() {
		if own {
			u.ownMessageAvatar()
		} else {
			peer := u.state.Peer(message.SenderID)
			name := u.messageSenderName(conversation, message)
			u.chatPeerAvatar(u.messageAvatarIDs[message.ID], peer.ID, name, peer.Avatar, 32)
		}
		ui.Column().MaxWidth(maxWidth).Gap(4).Items(ui.Start).Children(func() {
			u.drawMessageHeader(conversation, message, own, maxWidth)
			u.messageBubble(conversation, message, own, maxWidth)
			u.drawMessageReactions(conversation, message, own, maxWidth)
		})
	})
}

func (u *UI) messageBubble(conversation domain.Conversation, message domain.Message, own bool, maxWidth float32) ui.Box {
	background := u.palette.incoming
	borderColor := u.palette.bubbleBorder
	if own {
		background = u.palette.own
		borderColor = u.theme.Primary.WithAlpha(0.18)
	}
	bubble := ui.Column().MaxWidth(maxWidth).PadSides(9, 13, 9, 13).Radius(radiusBubble).
		HitWith(u.messageIDs[message.ID], i18n.T("聊天消息"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true}).
		Background(background).Border(1, borderColor).Gap(6).Children(func() {
		if message.Quote != nil {
			u.drawMessageQuote(conversation, message, own, maxWidth)
		}
		if message.Text != "" {
			size, height := u.chatText(14), u.chatText(21)
			if message.Quote == nil && emojiOnly(message.Text) {
				size, height = u.chatText(jumboEmojiSize), u.chatText(jumboEmojiHeight)
			}
			u.messageParagraph(message, 60, size, height)
		}
		if message.Kind == "text" && message.Text == "" {
			ui.Text(i18n.T("（空消息）")).FontSize(textSize(13)).Muted()
		}
	})
	u.messageContextPointer(ui.Canvas(), u.messageIDs[message.ID], message)
	u.recordMessageHoverTarget(message, own, bubble)
	return bubble
}

func (u *UI) messageTime(message domain.Message, own bool) {
	status := ""
	if own {
		// Keep actionable pending/error states; ordinary sends need no receipt text.
		switch message.Status {
		case "sent", "delivered":
		default:
			status = messageStatus(message.Status)
		}
	}
	label := shortTime(message.CreatedAt)
	if status != "" {
		if label != "" {
			label = status + " · " + label
		} else {
			label = status
		}
	}
	if label == "" {
		return
	}
	t := ui.Text(label).FontSize(textSize(10.5))
	if own && message.Status == "failed" {
		t.Color(u.palette.danger)
	} else {
		t.Muted()
	}
}

func (u *UI) ownMessageAvatar() {
	self := u.state.Self
	u.avatarPresence(self.Name, self.Avatar, 32, self.Presence, true, u.palette.chat)
}

func (u *UI) drawImageMessage(conversation domain.Conversation, message domain.Message, own bool, maxWidth float32) {
	file := u.state.File(message.FileID)
	path := u.fileLocalPath[file.ID]
	bitmap := u.cachedAnimatedFrame(path)
	if !bitmapReady(bitmap) {
		u.drawFileMessage(conversation, message, own, maxWidth)
		return
	}
	width, height := chatImageThumbnail(bitmap, maxWidth)
	right := u.messageOnRight(own)
	justify := ui.Start
	align := ui.Start
	if right {
		justify, align = ui.End, ui.End
	}
	ui.Row().FillWidth().Justify(justify).Items(ui.Start).Gap(10).Children(func() {
		if !right {
			if own {
				u.ownMessageAvatar()
			} else {
				peer := u.state.Peer(message.SenderID)
				u.chatPeerAvatar(u.messageAvatarIDs[message.ID], peer.ID, u.messageSenderName(conversation, message), peer.Avatar, 32)
			}
		}
		ui.Column().MaxWidth(maxWidth).Gap(4).Items(align).Children(func() {
			u.drawMessageHeader(conversation, message, own, maxWidth)
			picture := ui.Stack().Width(width).Height(height).Radius(radiusBubble).Clip().
				Background(u.palette.mutedAvatar).Border(1, u.palette.border)
			if file.ID != "" {
				picture = picture.HitWith(u.fileButtonIDs[file.ID], i18n.T("查看图片 ")+displayFileName(file, message),
					gfx.HitOptions{Role: gfx.RoleButton, Hint: i18n.T("打开图片查看器")})
			}
			picture.Children(func() {
				ui.Image(bitmap).Fill()
			})
			u.messageContextPointer(ui.Canvas(), u.fileButtonIDs[file.ID], message)
			u.recordMessageHoverTarget(message, own, picture)
			if picture.Clicked() {
				u.openImageViewer(file.ID)
			}
			if u.hasImageCaption(message, file) {
				ui.Column().MaxWidth(width).PadSides(8, 12, 7, 12).Radius(radiusBubble).
					Background(u.palette.incoming).Border(1, u.palette.bubbleBorder).Children(func() {
					u.messageParagraph(message, 4, u.chatText(13), u.chatText(19))
				})
			}
			if own {
				if shared, ok := sharedPreparingTransfer(u.transfersFor[file.ID]); ok {
					ui.Column().Width(width).Gap(4).Children(func() {
						ui.Progress(transferFraction(shared)).Height(5)
						ui.Text(preparingProgressLabel(shared)).FontSize(textSize(11.5)).Muted().Ellipsis()
					})
				} else {
					for _, transfer := range u.transfersFor[file.ID] {
						if transfer.Revoked || transfer.Status != "preparing" {
							continue
						}
						ui.Column().Width(width).Gap(4).Children(func() {
							ui.Progress(transferFraction(transfer)).Height(5)
							ui.Text(u.transferProgressLabel(transfer)).FontSize(textSize(11.5)).Muted().Ellipsis()
						})
					}
				}
			}
			u.drawMessageReactions(conversation, message, own, maxWidth)
		})
		if right {
			u.ownMessageAvatar()
		}
	})
}

func (u *UI) hasImageCaption(message domain.Message, file domain.File) bool {
	if message.Text == "" || message.Text == file.Name {
		return false
	}
	if message.Text == "[图片]" {
		for _, t := range u.transfersFor[file.ID] {
			if t.RemoteImageMD5 != "" {
				return false // Stock inline images use this text for the conversation preview.
			}
		}
	}
	return true
}

func chatImageThumbnail(bitmap gfx.Bitmap, maxWidth float32) (float32, float32) {
	if bitmap.Width <= 0 || bitmap.Height <= 0 {
		return 0, 0
	}
	maxW := min(float32(330), maxWidth)
	maxH := float32(250)
	if maxW <= 0 || maxH <= 0 {
		return 0, 0
	}
	scale := min(maxW/float32(bitmap.Width), maxH/float32(bitmap.Height))
	return max(1, float32(bitmap.Width)*scale), max(1, float32(bitmap.Height)*scale)
}

func (u *UI) drawFileMessage(conversation domain.Conversation, message domain.Message, own bool, maxWidth float32) {
	file := u.state.File(message.FileID)
	if file.Video() {
		u.drawVideoMessage(conversation, message, file, own, maxWidth)
		return
	}
	if file.Name == "" {
		file.Name = displayFileName(file, message)
	}
	right := u.messageOnRight(own)
	justify, align := ui.Start, ui.Start
	if right {
		justify, align = ui.End, ui.End
	}
	ui.Row().FillWidth().Justify(justify).Items(ui.Start).Gap(10).Children(func() {
		if !right {
			if own {
				u.ownMessageAvatar()
			} else {
				peer := u.state.Peer(message.SenderID)
				u.chatPeerAvatar(u.messageAvatarIDs[message.ID], peer.ID, u.messageSenderName(conversation, message), peer.Avatar, 32)
			}
		}
		ui.Column().MaxWidth(maxWidth).Gap(4).Items(align).Children(func() {
			u.drawMessageHeader(conversation, message, own, maxWidth)
			action := "查看详情"
			cardWidth := min(float32(340), maxWidth)
			cardBorder := u.palette.fileBorder
			if own && u.chatLeftAligned() {
				cardBorder = u.theme.Primary.WithAlpha(0.32)
			}
			card := ui.Column().Width(cardWidth).Pad(13).Radius(radiusBubble).
				Background(u.palette.fileCard).Border(1, cardBorder).Gap(9).
				HitWith(u.fileButtonIDs[file.ID], i18n.T("查看 ")+displayFileName(file, message)+i18n.T(" 详情"),
					gfx.HitOptions{Role: gfx.RoleButton, Hint: i18n.T("查看文件详情")}).
				Children(func() {
					ui.Row().Items(ui.Center).Gap(11).Children(func() {
						drawFileIcon(u.theme, fileTypeIcon(file), 38, 20)
						ui.Column().Grow(1).Gap(2).Children(func() {
							ui.Text(displayFileName(file, message)).FontSize(textSize(13.5)).
								Weight(gfx.WeightSemibold).MaxLines(2)
							ui.Text(fileMeta(file, message)).FontSize(textSize(11.5)).Muted().Ellipsis()
						})
					})
					if len(u.transfersFor[file.ID]) > 1 {
						ui.Text(u.transferSummary(file)).FontSize(textSize(11.5)).Muted().Ellipsis()
					}
					activeShown := false
					if shared, ok := sharedPreparingTransfer(u.transfersFor[file.ID]); ok {
						activeShown = true
						ui.Progress(transferFraction(shared)).Height(5)
						ui.Row().Items(ui.Center).Children(func() {
							ui.Text(preparingProgressLabel(shared)).FontSize(textSize(11.5)).Muted().Ellipsis()
							ui.Spacer()
							ui.Text(i18n.T(action)).FontSize(textSize(11)).Weight(gfx.WeightMedium).
								Color(u.palette.selectedText)
						})
					} else {
						for _, transfer := range u.transfersFor[file.ID] {
							if !transferNeedsAttention(transfer) {
								continue
							}
							activeShown = true
							if transfer.Status == "preparing" || transfer.Status == "transferring" || transfer.Status == "verifying" {
								ui.Progress(transferFraction(transfer)).Height(5)
							}
							ui.Row().Items(ui.Center).Children(func() {
								ui.Text(u.transferProgressLabel(transfer)).FontSize(textSize(11.5)).Muted().Ellipsis()
								ui.Spacer()
								ui.Text(i18n.T(action)).FontSize(textSize(11)).Weight(gfx.WeightMedium).
									Color(u.palette.selectedText)
							})
						}
					}
					if !activeShown {
						statusText := fileAvailability(u, file)
						failedSend := false
						if own && message.Status == "failed" {
							for _, transfer := range u.transfersFor[file.ID] {
								if transfer.Direction == "send" && transfer.Status == "failed" {
									statusText = transferStatusText(transfer)
									failedSend = true
									break
								}
							}
						}
						ui.Row().Items(ui.Center).Children(func() {
							label := ui.Text(statusText).FontSize(textSize(11.5)).Ellipsis()
							if failedSend {
								label.Color(u.palette.danger)
							} else {
								label.Muted()
							}
							ui.Spacer()
							ui.Text(i18n.T(action)).FontSize(textSize(11)).Weight(gfx.WeightMedium).
								Color(u.palette.selectedText)
						})
					}
					if own {
						for _, transfer := range u.transfersFor[file.ID] {
							u.drawDirectSend(transfer, file)
						}
					} else {
						for _, transfer := range u.transfersFor[file.ID] {
							if !transfer.Revoked && transfer.Direction == "receive" && (transfer.Status == "offered" || transfer.Status == "waiting") {
								ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
									if namedButton(u.fileAcceptIDs[transfer.ID], i18n.T("接收文件")).Height(u.textExtent(30, 12)).FontSize(textSize(12)).Clicked() {
										u.submit(domain.Command{Kind: domain.AcceptTransfer, TransferID: transfer.ID})
									}
									u.messageContextPointer(ui.Canvas(), u.fileAcceptIDs[transfer.ID], message)
									ui.Text(i18n.T("更多操作 ›")).FontSize(textSize(11.5)).Color(u.palette.selectedText)
								})
								break
							}
						}
						if t := u.redownloadCandidate(file); t.ID != "" {
							if namedButton(u.fileRetryIDs[t.ID], i18n.T("重新下载")).Height(u.textExtent(30, 12)).FontSize(textSize(12)).Outline().Clicked() {
								u.submit(domain.Command{Kind: domain.RetryTransfer, TransferID: t.ID})
							}
							u.messageContextPointer(ui.Canvas(), u.fileRetryIDs[t.ID], message)
						}
					}
				})
			u.messageContextPointer(ui.Canvas(), u.fileButtonIDs[file.ID], message)
			u.recordMessageHoverTarget(message, own, card)
			localPath := u.fileLocalPath[file.ID]
			localAvailable := localPath != "" && u.fileAvailable[file.ID]
			if card.DoubleClicked() && localAvailable {
				directory := file.Folder || file.ShareFolder
				u.lastFileCardClick = fileCardClickState{}
				u.closeDrawer()
				ui.Canvas().AfterPaint(func() { u.openChatFile(localPath, false, directory) })
			} else if card.Clicked() {
				if localAvailable {
					u.lastFileCardClick = fileCardClickState{
						fileID:    file.ID,
						path:      localPath,
						directory: file.Folder || file.ShareFolder,
						at:        time.Now(),
						bounds:    card.Rect(),
					}
				} else {
					u.lastFileCardClick = fileCardClickState{}
				}
				u.openFileDetail(file.ID, "chat")
			}
			u.drawMessageReactions(conversation, message, own, maxWidth)
		})
		if right {
			u.ownMessageAvatar()
		}
	})
}

func (u *UI) drawDirectSend(transfer domain.Transfer, file domain.File) {
	if !u.state.CanRequestDirectSend(transfer, file) {
		return
	}
	ui.Key(transfer.ID)
	if ui.Button(i18n.T("主动发送")).Small().Clicked() {
		u.submit(domain.Command{Kind: domain.RequestDirectSend, TransferID: transfer.ID})
	}
}

func (u *UI) drawPrintMessage(conversation domain.Conversation, message domain.Message,
	own bool, maxWidth float32) {
	job := u.state.PrintJob(message.PrintJobID)
	if job.ID == "" {
		u.drawFileMessage(conversation, message, own, maxWidth)
		return
	}
	right := u.messageOnRight(own)
	justify, align := ui.Start, ui.Start
	if right {
		justify, align = ui.End, ui.End
	}
	status, kind := printJobPresentation(job)
	statusColor := u.palette.secondaryText
	switch kind {
	case "completed":
		statusColor = u.palette.success
	case "failed":
		statusColor = u.palette.danger
	case "active", "queued":
		statusColor = u.palette.selectedText
	}
	ui.Row().FillWidth().Justify(justify).Items(ui.Start).Gap(10).Children(func() {
		if !right {
			if own {
				u.ownMessageAvatar()
			} else {
				peer := u.state.Peer(message.SenderID)
				u.chatPeerAvatar(u.messageAvatarIDs[message.ID], peer.ID,
					u.messageSenderName(conversation, message), peer.Avatar, 32)
			}
		}
		ui.Column().MaxWidth(maxWidth).Gap(4).Items(align).Children(func() {
			u.drawMessageHeader(conversation, message, own, maxWidth)
			cardWidth := min(float32(340), maxWidth)
			card := ui.Column().Width(cardWidth).Pad(13).Radius(radiusBubble).
				Background(u.palette.fileCard).Border(1, u.palette.fileBorder).Gap(8).
				HitWith(u.messageIDs[message.ID], i18n.T("打印记录 ")+job.FileName,
					gfx.HitOptions{Role: gfx.RoleButton, Hint: i18n.T("查看打印详情")}).
				Children(func() {
					ui.Row().Items(ui.Center).Gap(11).Children(func() {
						ui.Row().Size(38, 38).Radius(radiusControl).Items(ui.Center).Justify(ui.Center).
							Background(panelTint(u.theme.Primary, .10, u.palette.fileCard)).Children(func() {
							ui.Icon(panelPrintIcon).Size(20, 20).Color(u.theme.Primary)
						})
						ui.Column().Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(job.FileName).FontSize(textSize(13.5)).Weight(gfx.WeightSemibold).Ellipsis()
							ui.Text(i18n.T("打印机 ") + job.PrinterName).FontSize(textSize(11)).Muted().Ellipsis()
						})
						ui.Row().PadSides(3, 8, 3, 8).Radius(99).Gap(5).Items(ui.Center).
							Background(panelTint(statusColor, .12, u.palette.fileCard)).Children(func() {
							ui.Row().Size(6, 6).Radius(3).Background(statusColor)
							ui.Text(status).FontSize(textSize(10.5)).Weight(gfx.WeightMedium).Color(statusColor)
						})
					})
					ui.Row().Items(ui.Center).Gap(7).Children(func() {
						ui.Text(printOptionSummary(job.Options)).FontSize(textSize(11)).Muted().Ellipsis()
						if job.Error != "" {
							ui.Spacer()
							ui.Text(job.Error).FontSize(textSize(10.5)).Color(u.palette.danger).Ellipsis()
						}
					})
				})
			if card.Clicked() {
				u.closeDrawer()
				u.activePrintID = job.ID
				u.activeFileID = ""
				u.drawer = "files"
			}
			u.messageContextPointer(ui.Canvas(), u.messageIDs[message.ID], message)
			u.recordMessageHoverTarget(message, own, card)
			u.drawMessageReactions(conversation, message, own, maxWidth)
		})
		if right {
			u.ownMessageAvatar()
		}
	})
}

// Focus only after an explicit chat navigation and after the composer exists.
// Snapshot updates and ordinary paints must not take focus from other controls.
func (u *UI) focusChatComposer(canvas *gfx.Canvas) {
	if !u.focusChat {
		return
	}
	if (!u.detachedWindow && u.section != sectionMessages) || u.modalOpen() ||
		u.chatFind.open || u.focusSearch || u.chatReadOnlyReason(u.state.Conversation(u.selected)) != "" {
		u.focusChat = false
		return
	}
	// A contact action can change sections while the old page is being drawn.
	// Keep the request until the following frame contains the new composer.
	if !u.mentionEditor.Valid() || u.pendingPeer != "" || u.pendingGroup != "" {
		return
	}
	if u.revealDraftEditor(canvas) {
		return
	}
	u.focusChat = false
	canvas.RequestFocus(u.activeChatFieldID())
}

func (u *UI) drawComposer() {
	u.composerBox = ui.Column().Fill().Children(func() {
		u.drawComposerToolbar()
		u.drawComposerQuoteBar()
		if draft := u.mixedDraft(u.selected); draft != nil {
			u.drawMixedChatComposer(draft)
		} else {
			opts := []ui.Option{ui.WithID(u.ids.chatEditorField)}
			if !ui.Canvas().NativeTextMenu() {
				opts = append(opts, ui.WithoutEditMenu())
			}
			u.mentionEditor = ui.TextArea(&u.chatEditorField, i18n.T("消息输入框"), "", opts...).
				FillWidth().Grow(1).Basis(0).MinHeight(chatEditorMinHeight).FontSize(textSize(u.chatText(14))).
				PadSides(8, chatContentInset, 8, chatContentInset).
				Background(ui.Color{}).Border(0, ui.Color{}).Shadow(gfx.ShadowNone)
			if !ui.Canvas().NativeTextMenu() {
				ui.Part("composer-edit-menu")
				u.attachComposerEditMenu(u.mentionEditor, u.ids.chatEditorField, u.chatEditor, false)
			}
		}
		u.drawComposerFooter()
	})
}

func (u *UI) drawComposerToolbar() {
	ui.Row().FillWidth().Height(chatComposerToolHeight).PadX(14).Items(ui.Center).Gap(2).Children(func() {
		u.emojiButton = u.composerActionButton(u.ids.chatEmoji, u.iconSmile, i18n.T("插入表情"), "")
		if u.emojiButton.Clicked() {
			u.emojiOpen = !u.emojiOpen
			if u.emojiOpen {
				u.closeMention()
			}
		}
		files := u.composerActionButton(u.ids.chatFile, u.iconPaperclip, i18n.T("发送文件"), "")
		if files.Clicked() {
			u.chooseChatFiles(ui.Canvas(), false)
		}
		conversation := u.state.Conversation(u.selected)
		if u.chatFolderAvailable(conversation) && u.composerActionButton(u.ids.chatFolder, u.iconFolder, i18n.T("发送文件夹"), "").Clicked() {
			u.chooseChatFolder(ui.Canvas(), conversation.ID)
		}
		shortcut, _ := u.configuredShortcut(domain.ShortcutScreenshot)
		busy := u.screenshotActive != nil && u.screenshotActive()
		snip := u.composerActionButton(u.ids.chatScreenshot, Scissors, i18n.T("截图标注"), shortcut).Disabled(busy)
		if snip.Clicked() && u.requestScreenshot != nil {
			u.requestScreenshot(u.state.Settings.KeepWindowOnScreenshot)
		}
		options := u.composerActionButton(u.screenshotMenuID, ChevronDown, i18n.T("截图选项"), "").Width(18).Disabled(busy)
		if options.Clicked() {
			u.screenshotMenuOpen = !u.screenshotMenuOpen
		}
		ui.Part("screenshot-menu")
		ui.Menu(options, &u.screenshotMenuOpen, func(menu *ui.MenuItems) {
			label := i18n.T("隐藏窗口截图")
			if !u.state.Settings.KeepWindowOnScreenshot {
				label = i18n.T("保留窗口截图")
			}
			if menu.Item(label).Clicked() && u.requestScreenshot != nil {
				u.requestScreenshot(!u.state.Settings.KeepWindowOnScreenshot)
			}
			menu.Separator()
			if menu.Item(i18n.T("设置")).Clicked() {
				u.setSection(sectionSettings)
				u.panels.settingsTab = panelSettingsChat
				u.panels.search.field.SetText("")
			}
		})
		images := u.composerActionButton(u.ids.chatImage, u.iconImage, i18n.T("发送图片"), "")
		if images.Clicked() {
			u.chooseChatFiles(ui.Canvas(), true)
		}
		if conversation.Kind == "direct" {
			peer := u.state.Peer(conversation.PeerID)
			if peer.ID != "" && peer.NudgeSupported {
				nudge := u.composerActionButton(u.ids.chatHeaderNudge, nudgeIcon, i18n.T("窗口抖动"), "").
					Disabled(!peer.Online)
				if nudge.Clicked() {
					u.sendNudge(conversation.ID, peer.ID)
				}
			}
		}
		ui.Spacer()
		if conversation.Kind == "direct" {
			peer := u.state.Peer(conversation.PeerID)
			call := u.composerActionButton(u.ids.chatHeaderCall, u.iconPhone, i18n.T("语音通话"), "").
				Disabled(peer.ID == "")
			if call.Clicked() {
				u.remoteDesktopMenuOpen = false
				u.startVoiceCall(conversation.PeerID)
			}
			videoReason := profileVideoCallUnavailable(u.state, peer)
			videoCall := u.composerActionButton(u.ids.chatHeaderVideoCall, videoCallIcon, i18n.T("视频通话"), videoReason).
				Disabled(videoReason != "")
			if videoCall.Clicked() {
				u.remoteDesktopMenuOpen = false
				u.startVideoCall(conversation.PeerID)
			}
			u.drawRemoteDesktopButton(peer)
		}
	})
}

func (u *UI) drawComposerFooter() {
	ui.Row().FillWidth().Height(chatComposerFooterHeight).PadX(chatContentInset).
		Items(ui.Center).Gap(12).Children(func() {
		ui.Text(u.composerSendHint()).FontSize(textSize(11.5)).Muted().Grow(1).Basis(0).Ellipsis()
		label := i18n.T("发送")
		hasText := u.mixedDraft(u.selected) != nil || u.chatEditor != nil && strings.TrimSpace(u.chatEditor.String()) != ""
		background := u.palette.chat.Mix(u.theme.Foreground, 0.08)
		foreground := u.theme.MutedForeground
		_, waiting := u.pendingTexts[u.selected]
		send := ui.ButtonBase(label).Hit(u.ids.chatSend, label).Size(76, 30).Radius(radiusControl).Disabled(!hasText || waiting || u.chatDraftPending())
		if hasText {
			background, foreground = u.theme.Primary, u.theme.PrimaryForeground
			send.Hover(ui.Look{}.Background(background.Mix(foreground, 0.1))).
				Pressed(ui.Look{}.Background(background.Mix(u.palette.chat, 0.18))).
				Focus(ui.Look{}.Ring(1.5, u.theme.Ring))
		}
		send.Background(background).Children(func() {
			ui.Text(label).FontSize(textSize(12.5)).Weight(gfx.WeightSemibold).Color(foreground)
		})
		if send.Clicked() {
			u.sendChatText()
		}
	})
}

func (u *UI) composerActionButton(id gfx.ID, icon gfx.Icon, label, shortcut string) ui.Box {
	hint := label
	if shortcut != "" {
		hint += "  " + shortcut
	}
	background := ui.Color{}
	if id == u.ids.chatEmoji && u.emojiOpen {
		background = u.palette.selected
	}
	return ui.Row().Size(34, 34).Radius(7).Background(background).Center().
		Hover(ui.Look{}.Background(u.palette.chat.Mix(u.theme.Foreground, 0.08))).
		Focus(ui.Look{}.Ring(1.5, u.theme.Ring)).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Selected: background.Alpha > 0, Hint: hint}).
		Children(func() {
			ui.Icon(icon).Size(18, 18).Color(u.theme.MutedForeground)
		})
}

func (u *UI) composerSendHint() string {
	if u.state.Settings.SendKey == "Ctrl+Enter" {
		return i18n.T("Ctrl+Enter 发送，Enter 换行")
	}
	return i18n.T("Enter 发送，Shift+Enter 换行")
}

func (u *UI) drawChatReadOnly(conversation domain.Conversation, reason string) {
	title := i18n.T("该群聊已关闭")
	if conversation.Kind == "direct" {
		title = i18n.T("历史会话")
	} else if group := u.state.Group(conversation.GroupID); !group.Left && !group.Dissolved {
		title = i18n.T("正在等待成员加入")
	}
	ui.Column().Fill().PadX(chatContentInset).
		Justify(ui.Center).Children(func() {
		ui.Row().FillWidth().PadSides(10, 14, 10, 14).Radius(radiusControl).Background(u.palette.incoming).
			Items(ui.Center).Gap(10).Children(func() {
			ui.Row().Size(30, 30).Radius(8).Items(ui.Center).Justify(ui.Center).
				Background(u.palette.mutedAvatar).Children(func() {
				ui.Icon(u.iconLock).Size(15, 15).Color(u.palette.secondaryText)
			})
			ui.Column().Grow(1).Gap(2).Children(func() {
				ui.Text(title).FontSize(textSize(12.5)).Weight(gfx.WeightMedium)
				ui.Text(reason).FontSize(textSize(10.5)).Muted().Ellipsis()
			})
			if conversation.Kind == "direct" {
				peer := u.state.Peer(conversation.PeerID)
				label := i18n.T("查看联系人")
				if peer.CompatibilityAliasOf != "" {
					label = i18n.T("打开当前会话")
				}
				if namedButton(u.ids.chatCurrentContact, label).Small().Outline().Clicked() {
					ui.
						Canvas().AfterPaint(func() { u.openArchiveTarget(peer.CompatibilityAliasOf) })
				}
			}
		})
	})
}

func (u *UI) openArchiveTarget(peerID string) {
	if u.presentArchiveTarget != nil {
		u.presentArchiveTarget(peerID)
		return
	}
	if peerID == "" {
		u.setSection(sectionContacts)
		return
	}
	u.startDirectFromMembers(peerID)
}

func (u *UI) chatReadOnlyReason(conversation domain.Conversation) string {
	if conversation.Kind == "direct" {
		return i18n.T(u.state.DirectReadOnlyReason(u.state.Peer(conversation.PeerID)))
	}
	if conversation.Kind != "group" {
		return ""
	}
	group := u.state.Group(conversation.GroupID)
	switch {
	case group.ID == "":
		return ""
	case group.Dissolved:
		return i18n.T("群聊已解散，本机历史仍可查看。")
	case group.Left:
		return i18n.T("你已退出该群聊，本机历史仍可查看。")
	case len(group.Members) < 2:
		return i18n.T("等待成员确认邀请后即可发送消息或文件。")
	default:
		return ""
	}
}

func (u *UI) chatTextInput() *app.TextInput {
	if u.chatInput.OnEvent == nil {
		u.chatInput.OnEvent = u.onChatTextEvent
	}
	u.syncChatInput(false)
	return &u.chatInput
}

// attachComposerEditMenu renders the non-native (Linux) right-click menu for a
// chat composer field so Paste/Cut/Copy/SelectAll route through onChatTextEvent
// and support pasting files and images into the mixed draft just like Ctrl+V.
func (u *UI) attachComposerEditMenu(box ui.Box, id gfx.ID, targetEditor *text.Editor, disabled bool) {
	if !box.Valid() || disabled {
		return
	}
	labels := u.textMenu.WithDefaults()
	ui.ContextMenu(box, func(menu *ui.MenuItems) {
		composing := false
		if targetEditor != nil {
			_, composing = targetEditor.Composition()
		}
		var selectedText string
		hasSelection := false
		if draft := u.mixedDraft(u.selected); draft != nil && draft.selected != nil {
			selectedText = u.selectedDraftCopyText()
			hasSelection = selectedText != ""
		} else if targetEditor != nil {
			sel := targetEditor.Selection()
			if sel.Start != sel.End && targetEditor.SelectionCount() == 1 {
				selectedText = targetEditor.String()[targetEditor.ByteOffset(sel.Start):targetEditor.ByteOffset(sel.End)]
				hasSelection = true
			}
		}
		hasContent := u.mixedDraft(u.selected) != nil || (targetEditor != nil && targetEditor.RuneCount() > 0)
		chosen := func() bool {
			if targetEditor != nil {
				u.matchDraftEditor(targetEditor)
			}
			u.focusChat = true
			ui.
				Canvas().RequestFocusOnce(id)
			return true
		}
		if menu.Item(labels.Cut).Keys(ui.Primary, "x").Disabled(!hasSelection || composing).Clicked() && chosen() {
			if selectedText != "" && app.SetClipboardText(selectedText) == nil {
				_, _ = u.onChatTextEvent(app.TextEvent{Kind: app.TextPaste})
			}
		}
		if menu.Item(labels.Copy).Keys(ui.Primary, "c").Disabled(!hasSelection || composing).Clicked() && chosen() {
			if selectedText != "" {
				_ = app.SetClipboardText(selectedText)
			}
		}
		if menu.Item(labels.Paste).Keys(ui.Primary, "v").Disabled(composing).Clicked() && chosen() {
			if value, err := app.ClipboardText(); err == nil && value != "" {
				_, _ = u.onChatTextEvent(app.TextEvent{Kind: app.TextPaste, Text: value})
			} else if err == nil || !strings.Contains(err.Error(), "did not respond") {
				_, _ = u.onChatTextEvent(app.TextEvent{Kind: app.TextPasteNoText})
			}
		}
		menu.Separator()
		if menu.Item(labels.SelectAll).Keys(ui.Primary, "a").Disabled(composing || !hasContent).Clicked() && chosen() {
			_, _ = u.onChatTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll})
		}
	})
}

func (u *UI) syncChatInput(redraw bool) {
	if u.chatEditor == nil {
		return
	}
	u.chatInput.State = app.TextStateOf(u.chatEditor)
	u.chatInput.CopyOverride = false
	u.chatInput.CopyText = nil
	u.chatInput.HideNativeOverlays = false
	if draft := u.mixedDraft(u.selected); draft != nil && draft.selected != nil {
		u.chatInput.CopyOverride = true
		u.chatInput.CopyText = u.selectedDraftCopyText
		if draft.selectedFile() >= 0 {
			u.chatInput.State = app.TextState{}
			u.chatInput.HideNativeOverlays = true
		}
		if draft.preedit != nil {
			u.chatInput.State = app.TextStateOf(draft.preedit.editor)
			u.chatInput.HideNativeOverlays = false
		}
	}
	u.chatInput.State.Redraw = redraw
}

func (u *UI) onChatTextEvent(event app.TextEvent) (app.TextState, error) {
	if u.chatEditor == nil {
		return app.TextState{Value: "", Selection: app.TextRange{}}, nil
	}
	editor := u.chatEditor
	if u.chatDraftPending() {
		return app.TextStateOf(editor), nil
	}
	if event.Kind == app.TextPaste && event.Text != "" || event.Kind == app.TextPasteNoText {
		if u.canStageChatFiles() && !app.TextStateOf(editor).Composing {
			if files, err := app.ClipboardFiles(); err == nil && len(files) > 0 {
				u.stageChatFiles(files)
				state := u.chatTextInput().State
				state.Redraw = true
				return state, nil
			}
		}
		if event.Kind == app.TextPasteNoText {
			u.pasteClipboardImage()
			state := u.chatTextInput().State
			state.Redraw = true
			return state, nil
		}
	}
	state := u.chatTextInput().State
	if event.Kind == app.TextCommandEvent && event.Command == app.TextInsertNewline {
		if state.Composing {
			return state, nil
		}
		if u.mention.open {
			if u.insertMention() {
				next := app.TextStateOf(u.chatEditor)
				next.Redraw = true
				return next, nil
			}
		}
		if u.selected != "" && u.chatReadOnlyReason(u.state.Conversation(u.selected)) == "" &&
			u.state.Settings.SendKey != "Ctrl+Enter" {
			u.sendChatText()
			next := app.TextStateOf(u.chatEditor)
			next.Redraw = true
			return next, nil
		}
	}
	if !state.Composing && event.Kind == app.TextCommandEvent && u.draftUndo(event.Command) {
		next := u.chatTextInput().State
		next.Redraw = true
		return next, nil
	}
	defer u.beginDraftEdit()()
	if draft := u.mixedDraft(u.selected); draft != nil && draft.selected != nil {
		if event.Kind == app.TextSetMarked || draft.preedit != nil {
			if draft.preedit == nil {
				draft.preedit = u.newDraftText("")
			}
			event.Apply(draft.preedit.editor)
			if event.Kind == app.TextCancelComposition {
				draft.preedit = nil
			} else if _, composing := draft.preedit.editor.Composition(); !composing {
				u.replaceDraftSelection(draft.preedit.editor.String())
			}
			next := u.chatTextInput().State
			next.Redraw = true
			return next, nil
		}
		if event.Kind == app.TextSetSelection {
			if draft.selectedFile() >= 0 {
				return u.chatTextInput().State, nil
			}
			u.clearDraftSelection(draft)
		}
	}
	if !state.Composing && event.Kind == app.TextCommandEvent && u.draftBoundaryCommand(event.Command) {
		next := u.chatTextInput().State
		next.Redraw = true
		return next, nil
	}
	if event.Kind == app.TextInsert || event.Kind == app.TextPaste ||
		event.Kind == app.TextCommandEvent && (event.Command == app.TextInsertLineBreak || event.Command == app.TextInsertNewline) {
		if u.replaceDraftSelection("") {
			// Native replacement offsets belonged to the field that was selected.
			event.HasReplacement, event.HasReplacementUTF16 = false, false
		}
	}
	prevValue := u.chatEditor.String()
	event.Apply(u.chatEditor)
	if u.emojiOpen {
		u.emojiOpen = false
	}
	u.syncMention()
	next := app.TextStateOf(u.chatEditor)
	next.Redraw = true
	if u.selected != "" {
		u.drafts[u.selected] = next.Value
		if next.Value != prevValue {
			if conv := u.state.Conversation(u.selected); conv.Kind == "direct" && u.chatReadOnlyReason(conv) == "" {
				u.submit(domain.Command{
					Kind:           domain.ReportTyping,
					ConversationID: u.selected,
					Bool:           strings.TrimSpace(next.Value) != "",
				})
			}
		}
	}
	return next, nil
}

func (u *UI) sendChatText() {
	if u.selected == "" || u.chatEditor == nil ||
		u.chatReadOnlyReason(u.state.Conversation(u.selected)) != "" {
		return
	}
	if _, composing := u.chatEditor.Composition(); composing {
		return
	}
	if draft := u.mixedDraft(u.selected); draft != nil {
		if draft.preedit != nil {
			return
		}
		u.stopTyping(u.selected)
		u.sendMixedChatDraft(draft)
		return
	}
	raw := u.chatEditor.String()
	value := strings.TrimSpace(raw)
	if _, waiting := u.pendingTexts[u.selected]; waiting || value == "" || u.backend == nil {
		return
	}
	u.closeMention()
	u.emojiOpen = false
	if u.state.Conversation(u.selected).Kind == "direct" {
		u.submit(domain.Command{Kind: domain.ReportTyping, ConversationID: u.selected, Bool: false})
	}
	// Store the draft before submission so a rejected command or window closure cannot lose it.
	u.persistDraft(u.selected, raw)
	if u.pendingTexts == nil {
		u.pendingTexts = make(map[string]pendingChatText)
	}
	done := make(chan bool, 1)
	quoteID := u.replyTargets[u.selected]
	u.pendingTexts[u.selected] = pendingChatText{raw: raw, quoteID: quoteID, done: done}
	u.submit(domain.Command{Kind: domain.SendText, ConversationID: u.selected, Text: value, QuoteMessageID: quoteID, OnResult: func(err error) {
		done <- err == nil
		u.invalidator.Invalidate()
	}})
	u.finishChatSubmissions()
}

type pendingChatText struct {
	raw     string
	quoteID string
	done    <-chan bool
}

// Called on the window thread, including when a native dialog or a detached chat is active.
func (u *UI) finishChatSubmissions() {
	u.finishMixedChatSubmissions()
	for id, pending := range u.pendingTexts {
		select {
		case accepted := <-pending.done:
			delete(u.pendingTexts, id)
			if !accepted {
				continue
			}
			if pending.quoteID != "" && u.replyTargets[id] == pending.quoteID {
				u.clearReplyTarget(id)
			}
			delete(u.draftHistory, id)
			if u.mixedDraft(id) != nil {
				continue
			}
			u.draftSaved[id] = ""
			if id == u.selected && u.chatEditor != nil {
				if u.chatEditor.String() == pending.raw {
					u.setChatEditorText("")
					u.drafts[id] = ""
				}
				u.chatScrollToEnd = true
				u.syncChatInput(true)
			} else if u.drafts[id] == pending.raw {
				u.drafts[id] = ""
			} else {
				u.persistDraft(id, u.drafts[id])
			}
		default:
		}
	}
}

func (u *UI) insertChatText(value string) {
	if u.chatEditor == nil || u.selected == "" || u.chatDraftPending() {
		return
	}
	if u.chatTextInput().State.Composing {
		return
	}
	defer u.beginDraftEdit()()
	u.replaceDraftSelection("")
	u.chatEditor.Insert(value)
	u.closeMention()
	u.drafts[u.selected] = u.chatEditor.String()
	u.syncChatInput(true)
}

func (u *UI) setChatEditorText(value string) {
	if u.chatEditor == nil {
		return
	}
	u.chatEditor.SetSelection(text.Range{Start: 0, End: u.chatEditor.RuneCount()})
	u.chatEditor.Insert(value)
	u.closeMention()
	u.emojiOpen = false
	u.syncChatInput(true)
}

func (u *UI) chatFolderAvailable(c domain.Conversation) bool {
	if c.Kind == "direct" {
		peer := u.state.Peer(c.PeerID)
		return peer.ID != "" && (peer.Transport == domain.TransportGoIM || peer.Transport == domain.TransportNeiwangtong || peer.Transport == domain.TransportIPMSG)
	}
	if c.Kind == "group" {
		g := u.state.Group(c.GroupID)
		return g.ID != "" && (g.Transport == domain.TransportGoIM || g.Transport == domain.TransportNeiwangtong)
	}
	return false
}

func (u *UI) chooseChatFolder(canvas *gfx.Canvas, conversationID string) {
	canvas.AfterPaint(func() {
		if u.filePickerOpen {
			return
		}
		u.filePickerOpen = true
		defer func() { u.filePickerOpen = false }()
		path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: i18n.T("发送文件夹")})
		if err != nil {
			if !errors.Is(err, app.ErrCanceled) && !errors.Is(err, app.ErrNoDriverResponse) {
				u.showToast(i18n.T("无法选择文件夹"), filePickerProblem(err), components.ToastError)
			}
			return
		}
		if path != "" && u.selected == conversationID {
			u.stageChatFiles([]string{path})
		}
	})
}
func (u *UI) chooseChatFiles(canvas *gfx.Canvas, imagesOnly bool) {
	if !u.canStageChatFiles() {
		return
	}
	conversationID := u.selected
	options := app.OpenFileOptions{
		Title:         i18n.T("发送文件"),
		AllowMultiple: true,
	}
	if imagesOnly {
		options.Title = i18n.T("发送图片")
		options.Filters = []app.FileFilter{
			{Name: i18n.T("图片"), Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp;*.bmp"},
			{Name: i18n.T("所有文件"), Pattern: "*.*"},
		}
	}
	canvas.AfterPaint(func() {
		paths, err := u.openFilePicker(options)
		if err != nil {
			if errors.Is(err, app.ErrCanceled) || errors.Is(err, app.ErrNoDriverResponse) {
				return
			}
			u.showToast(i18n.T("无法选择文件"), filePickerProblem(err), components.ToastError)
			return
		}
		if u.selected == conversationID {
			u.stageChatFiles(paths)
		}
	})
}

func (u *UI) pasteClipboardImage() {
	if !u.canStageChatFiles() {
		return
	}
	if _, composing := u.chatEditor.Composition(); composing {
		return
	}
	readClipboard := u.clipboardImage
	if readClipboard == nil {
		readClipboard = app.ClipboardImagePNG
	}
	data, err := readClipboard()
	if err != nil {
		u.reportClipboardFailure(i18n.T("无法读取剪贴板中的图片：") + err.Error())
		return
	}
	if len(data) == 0 {
		u.reportClipboardFailure(i18n.T("剪贴板中没有可发送的图片"))
		return
	}
	u.stageChatPNG(data)
}

func (u *UI) stageChatPNG(data []byte) bool {
	if len(data) == 0 || !u.canStageChatFiles() || u.chatEditor == nil {
		return false
	}
	if _, composing := u.chatEditor.Composition(); composing {
		return false
	}
	cacheDir := u.clipboardCacheDir
	if cacheDir == nil {
		cacheDir = os.UserCacheDir
	}
	cache, err := cacheDir()
	if err != nil || cache == "" {
		u.reportClipboardFailure(i18n.T("无法定位剪贴板图片缓存目录"))
		return false
	}
	directory := filepath.Join(cache, "GoIM", "clipboard")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		u.reportClipboardFailure(i18n.T("无法创建剪贴板图片缓存目录：") + err.Error())
		return false
	}
	path := filepath.Join(directory, fmt.Sprintf("clipboard-%d.png", time.Now().UnixNano()))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		u.reportClipboardFailure(i18n.T("无法保存剪贴板图片：") + err.Error())
		return false
	}
	u.stageChatFiles([]string{path})
	return true
}

func (u *UI) reportClipboardFailure(message string) {
	u.submit(domain.Command{Kind: domain.ReportError, Text: message})
}

func (u *UI) groupCounts(group domain.Group) (total, online int) {
	if group.ID == "" {
		return 0, 0
	}
	total = len(group.Members)
	for _, id := range group.Members {
		if peerOnline(u, id) {
			online++
		}
	}
	if u.state.Self.ID != "" && !containsString(group.Members, u.state.Self.ID) {
		total++
		online++
	}
	return total, online
}

func displayFileName(file domain.File, message domain.Message) string {
	if file.Name != "" {
		return file.Name
	}
	if message.Text != "" {
		return message.Text
	}
	return i18n.T("未命名文件")
}

func fileMeta(file domain.File, message domain.Message) string {
	size := formatBytes(file.Size)
	if size != "" {
		return size + fileTypeSuffix(file)
	}
	if message.Text != "" {
		return message.Text
	}
	return i18n.T("文件")
}

func transferFraction(transfer domain.Transfer) float32 {
	if transfer.Size <= 0 {
		return 0
	}
	return min(max(float32(transfer.Done)/float32(transfer.Size), 0), 1)
}

func transferNeedsAttention(transfer domain.Transfer) bool {
	if transfer.Revoked {
		return false
	}
	if transfer.RedownloadPending {
		return true
	}
	switch transfer.Status {
	case "preparing", "transferring", "verifying", "offered", "waiting", "retry_requested":
		return true
	}
	return false
}

func sharedPreparingTransfer(transfers []domain.Transfer) (domain.Transfer, bool) {
	var first domain.Transfer
	count := 0
	for _, transfer := range transfers {
		if !transferNeedsAttention(transfer) {
			continue
		}
		if transfer.Status != "preparing" {
			return domain.Transfer{}, false
		}
		if count == 0 {
			first = transfer
		}
		count++
	}
	return first, count > 1
}

func transferRateLabel(t domain.Transfer) string {
	if (t.Status == "transferring" || t.Status == "preparing") && t.Speed > 0 {
		return panelFormatBytes(int64(t.Speed)) + "/s"
	}
	return ""
}

func preparingProgressLabel(transfer domain.Transfer) string {
	label := intString(int(transferFraction(transfer)*100)) + "%"
	if rate := transferRateLabel(transfer); rate != "" {
		label += " · " + rate
	}
	return i18n.T("正在校验文件 · ") + label
}

func (u *UI) transferProgressLabel(transfer domain.Transfer) string {
	if transfer.RedownloadPending {
		return transferPeerLabel(u, transfer) + " · " + i18n.T("正在请求重新下载")
	}
	fraction := transferFraction(transfer)
	label := intString(int(fraction*100)) + "%"
	if rate := transferRateLabel(transfer); rate != "" {
		label += " · " + rate
	}
	prefix := transferPeerLabel(u, transfer) + " · "
	if transfer.Status == "preparing" {
		return prefix + i18n.T("正在校验文件 · ") + label
	}
	if transfer.Status == "verifying" {
		return prefix + i18n.T("校验中 · ") + label
	}
	if transfer.Status == "offered" {
		return prefix + i18n.T("等待接收")
	}
	if transfer.Status == "waiting" {
		return prefix + i18n.T("等待连接 · ") + label
	}
	if transfer.Status == "retry_requested" {
		return prefix + i18n.T("等待对方确认重试")
	}
	if transfer.Direction == "receive" {
		return prefix + i18n.T("接收中 · ") + label
	}
	return prefix + i18n.T("发送中 · ") + label
}

func (u *UI) transferSummary(file domain.File) string {
	return u.fileSummaries[file.ID]
}

func summarizeFileTransfers(transfers []domain.Transfer) string {
	if len(transfers) == 0 {
		return i18n.T("文件邀请 · 等待状态同步")
	}
	preparing, received, transferring, waiting, failed := 0, 0, 0, 0, 0
	latest := make(map[string]domain.Transfer, len(transfers))
	for _, transfer := range transfers {
		if old, ok := latest[transfer.PeerID]; !ok || !old.UpdatedAt.After(transfer.UpdatedAt) {
			latest[transfer.PeerID] = transfer
		}
	}
	for _, transfer := range latest {
		switch transfer.Status {
		case "preparing":
			preparing++
		case "completed":
			received++
		case "transferring", "verifying":
			transferring++
		case "waiting", "offered", "retry_requested":
			waiting++
		case "failed":
			failed++
		}
	}
	if preparing > 0 && received == 0 && transferring == 0 && waiting == 0 && failed == 0 {
		return i18n.T("正在校验文件")
	}
	parts := make([]string, 0, 5)
	if preparing > 0 {
		parts = append(parts, intString(preparing)+i18n.T(" 人校验中"))
	}
	if received > 0 {
		parts = append(parts, intString(received)+i18n.T(" 人已接收"))
	}
	if transferring > 0 {
		parts = append(parts, intString(transferring)+i18n.T(" 人传输中"))
	}
	if waiting > 0 {
		parts = append(parts, intString(waiting)+i18n.T(" 人等待中"))
	}
	if failed > 0 {
		parts = append(parts, intString(failed)+i18n.T(" 人失败"))
	}
	if len(parts) == 0 {
		return i18n.T("暂无可用接收者")
	}
	return strings.Join(parts, " · ")
}

func fileAvailability(u *UI, file domain.File) string {
	if path := u.fileLocalPath[file.ID]; path != "" {
		if u.fileAvailable[file.ID] {
			return i18n.T("本机可用")
		}
		return i18n.T("本机文件不可用")
	}
	if file.ID == "" {
		return i18n.T("文件记录尚未同步")
	}
	for _, transfer := range u.transfersFor[file.ID] {
		if transfer.Direction == "receive" {
			return transferStatusText(transfer)
		}
	}
	if peerOnline(u, file.SenderID) {
		return i18n.T("尚未接收")
	}
	return i18n.T("等待发送方上线")
}

func sendKeyHint(value string) string {
	if value == "Ctrl+Enter" {
		return i18n.T("Ctrl+Enter 发送 · Enter 换行")
	}
	return i18n.T("Enter 发送 · Shift+Enter 换行")
}

func messageStatus(status string) string {
	switch status {
	case "pending":
		return i18n.T("发送中")
	case "sent":
		return i18n.T("已发送")
	case "delivered":
		return i18n.T("已送达")
	case "failed":
		return i18n.T("发送失败")
	default:
		return ""
	}
}

func formatBytes(size int64) string {
	if size <= 0 {
		return ""
	}
	if size < 1024 {
		return intString(int(size)) + " B"
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value := float64(size)
	unit := ""
	for _, candidate := range units {
		value /= 1024
		unit = candidate
		if value < 1024 {
			break
		}
	}
	if value >= 100 {
		return fmt.Sprintf("%.0f %s", value, unit)
	}
	return fmt.Sprintf("%.1f %s", value, unit)
}

func friendlyDay(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	local := at.Local()
	now := time.Now()
	y, m, d := local.Date()
	nowY, nowM, nowD := now.Date()
	label := ""
	switch {
	case y == nowY && m == nowM && d == nowD:
		label = i18n.T("今天")
	case local.Year() == now.AddDate(0, 0, -1).Year() && local.YearDay() == now.AddDate(0, 0, -1).YearDay():
		label = i18n.T("昨天")
	}
	if i18n.Language() == i18n.English {
		date := local.Format("Mon, Jan 2, 2006")
		if label == "Today" || label == "Yesterday" {
			return label + " · " + date
		}
		return date
	}
	weekdays := [...]string{"日", "一", "二", "三", "四", "五", "六"}
	if label != "" {
		label += " "
	}
	return label + local.Format("2006-01-02") + " 星期" + weekdays[local.Weekday()]
}

func relativeTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	elapsed := time.Since(at)
	switch {
	case elapsed < time.Minute:
		return i18n.T("刚刚")
	case elapsed < time.Hour:
		return intString(int(elapsed/time.Minute)) + i18n.T(" 分钟前")
	case elapsed < 24*time.Hour:
		return intString(int(elapsed/time.Hour)) + i18n.T(" 小时前")
	default:
		return at.Local().Format("01-02 15:04")
	}
}

func (u *UI) toggleFilesPane() {
	if !u.guardGroupRenameNavigation(u.toggleFilesPane) {
		return
	}
	u.resetGroupRename()
	if u.drawer == "files" {
		u.closeDrawer()
		return
	}
	u.closeChatPickers()
	u.drawer = "files"
	u.activeFileID = ""
	u.fileReturn = ""
	u.fileFilter = "all"
	u.moreOpen = false
	u.memberMenu = ""
}

func (u *UI) openFileDetail(fileID, from string) {
	if !u.guardGroupRenameNavigation(func() { u.openFileDetail(fileID, from) }) {
		return
	}
	u.resetGroupRename()
	u.activeVoiceRecord = domain.Message{}
	u.activePrintID = ""
	if fileID == "" {
		return
	}
	u.drawer = "files"
	u.activeFileID = fileID
	u.fileReturn = from
	u.moreOpen = false
	u.memberMenu = ""
}

func (u *UI) ensureChatEditor() *text.Editor {
	if u.chatEditor == nil {
		u.chatEditor = text.NewEditor("")
	}
	return u.chatEditor
}

func (u *UI) stopTyping(id string) {
	if id != "" && u.state.Conversation(id).Kind == "direct" && u.backend != nil {
		u.submit(domain.Command{Kind: domain.ReportTyping, ConversationID: id})
	}
}
