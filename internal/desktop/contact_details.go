package desktop

import (
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func contactClientLabel(peer domain.Peer) string {
	if peer.ClientType == domain.ClientNeiwangtong || peer.Transport == domain.TransportNeiwangtong {
		return i18n.T("内网通")
	}
	if peer.ClientType == domain.ClientFeiQ {
		return i18n.T("飞秋")
	}
	if peer.Transport == domain.TransportIPMSG {
		return i18n.T("飞鸽／飞秋")
	}
	return "GoIM"
}

func (u *UI) showContact(id string) {
	u.contactPeer, u.contactGroup, u.contactPendingInvites = id, "", false
}

func (u *UI) showPendingInvitations() {
	u.contactPendingInvites, u.contactPeer, u.contactGroup = true, "", ""
}

func (u *UI) invitationSenderName(invitation domain.Invitation) string {
	if peer := u.state.Peer(invitation.FromID); peer.DisplayName() != "" {
		return peer.DisplayName()
	}
	return invitation.FromName
}

func (u *UI) pendingInvitesMatches(query string) bool {
	if query == "" {
		return true
	}
	if containsFold(i18n.T("我的待确认"), query) ||
		containsFold(i18n.T("群聊邀请"), query) ||
		containsFold(i18n.T("群主转让"), query) {
		return true
	}
	for _, inv := range u.invitations {
		if containsFold(inv.GroupName, query) ||
			containsFold(inv.FromName, query) ||
			containsFold(u.invitationSenderName(inv), query) {
			return true
		}
	}
	return false
}

func (u *UI) pendingInvitesContactRow() {
	query := strings.TrimSpace(u.sidebarSearch.Text())
	if !u.pendingInvitesMatches(query) {
		return
	}
	title := i18n.T("我的待确认")
	count := len(u.invitations)
	subtitle := i18n.T("暂无待确认的邀请")
	if count > 0 {
		subtitle = intString(count) + i18n.T(" 条待处理邀请")
	}
	selected := u.contactPendingInvites
	row := u.sidebarRow(selected).Height(u.textExtent(sidebarGroupHeight, 30)).PadSides(8, 7, 8, 7).Items(ui.Center).
		HitWith(u.ids.pendingInvitesRow, title, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).
		Children(func() {
			ui.Row().Size(34, 34).Radius(17).Background(u.theme.Primary.WithAlpha(0.12)).Center().Shrink(0).Children(func() {
				ui.Icon(u.iconUserPlus).Size(17, 17).Color(u.theme.Primary)
			})
			ui.Column().Grow(1).Basis(0).MinWidth(0).Gap(2).Justify(ui.Center).Children(func() {
				ui.Text(title).FontSize(textSize(14)).Weight(gfx.WeightMedium).Ellipsis()
				ui.Text(subtitle).FontSize(textSize(11)).Muted().Ellipsis()
			})
			if count > 0 {
				u.badgeText(compactCount(count), true)
			}
			ui.Icon(u.iconChevronRight).Size(14, 14).Color(u.palette.secondaryText)
		})
	if row.Clicked() {
		u.showPendingInvitations()
	}
	u.drawSidebarDivider()
}

func (u *UI) contactGroupRow(c domain.Conversation) {
	group := u.state.Group(c.GroupID)
	if group.ID == "" {
		return
	}
	selected := u.contactGroup == group.ID
	row := u.sidebarRow(selected).Height(u.textExtent(sidebarGroupHeight, 30)).PadX(8).Items(ui.Center).
		HitWith(u.convRowIDs[c.ID], group.Name, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).
		Children(func() {
			u.drawGroupAvatar(group, 34, false, false, ui.Color{})
			ui.Column().Grow(1).Gap(2).Children(func() {
				ui.Text(group.Name).FontSize(textSize(14)).Weight(gfx.WeightMedium).Ellipsis()
				ui.Text(intString(len(group.Members)) + " " + i18n.T("位成员")).FontSize(textSize(11)).Muted()
			})
		})
	if row.Clicked() {
		u.contactGroup, u.contactPeer, u.contactPendingInvites = group.ID, "", false
	}
	u.drawSidebarDivider()
}

func (u *UI) drawContactDetails(canvas *gfx.Canvas, bounds ui.Rect) {
	canvas.Fill(bounds, u.palette.chat)
	peer := u.state.Peer(u.contactPeer)
	group := u.state.Group(u.contactGroup)
	isGroup := group.ID != "" && !group.Left && !group.Dissolved
	compact := bounds.Width < 450
	surface := u.theme.Background
	if u.isDark() {
		surface = u.palette.sidebar
	}
	u.chatPage.Draw(canvas, bounds, func() {
		if u.contactPendingInvites {
			u.drawPendingInvitationsDetail(bounds, surface, compact)
			return
		}
		if peer.ID == "" && !isGroup {
			u.drawContactEmpty()
			return
		}
		title, selection := i18n.T("联系人资料"), peer.ID
		self := peer.ID == u.state.Self.ID
		if isGroup {
			title, selection = i18n.T("群聊资料"), group.ID
		} else if self {
			title = i18n.T("个人资料")
		}
		ui.Part("contact-details")
		ui.Key(selection)
		ui.Scroll().Fill().Children(func() {
			ui.Row().FillWidth().Justify(ui.Center).PadSides(28, 18, 24, 18).Children(func() {
				ui.Column().FillWidth().MaxWidth(620).Gap(12).Children(func() {
					ui.Text(title).FontSize(textSize(16)).Weight(gfx.WeightSemibold)
					ui.Column().FillWidth().Pad(20).Gap(16).Radius(radiusControl).
						Border(1, u.palette.border).Background(surface).Children(func() {
						if isGroup {
							u.drawContactGroupProfile(group, compact)
							return
						}
						u.contactIdentity(peer, peer.Name, 62, self && !compact)
						if self && compact {
							u.contactEditAction()
						}
						u.contactProfileFacts(peer, domain.Group{}, true, !compact)
					})
					if !isGroup && !self {
						u.contactPeerActions(peer)
					}
				})
			})
		})
	})
}

func (u *UI) drawContactEmpty() {
	ui.Column().Fill().Pad(24).Items(ui.Center).Justify(ui.Center).Gap(12).Children(func() {
		ui.Row().Size(62, 62).Radius(18).Background(u.palette.mutedAvatar).Items(ui.Center).Justify(ui.Center).
			Children(func() {
				ui.Icon(u.iconUsers).Size(28, 28).Color(u.palette.secondaryText)
			})
		ui.Text(i18n.T("选择联系人或群聊")).FontSize(textSize(16)).Weight(gfx.WeightMedium)
		ui.Paragraph(i18n.T("从左侧选择一项，查看资料或开始聊天。"), 2).
			MaxWidth(340).FontSize(textSize(13)).Muted().TextCenter().LineHeight(textSize(20))
	})
}

func (u *UI) drawPendingInvitationsDetail(bounds ui.Rect, surface ui.Color, compact bool) {
	ui.Part("contact-pending-invites")
	if len(u.invitations) == 0 {
		ui.Column().Fill().Pad(24).Items(ui.Center).Justify(ui.Center).Gap(12).Children(func() {
			ui.Row().Size(62, 62).Radius(18).Background(u.palette.mutedAvatar).Center().Children(func() {
				ui.Icon(u.iconUserPlus).Size(28, 28).Color(u.palette.secondaryText)
			})
			ui.Text(i18n.T("暂无待确认事项")).FontSize(textSize(16)).Weight(gfx.WeightMedium)
			ui.Paragraph(i18n.T("收到的群聊邀请和群主转让会集中显示在这里。"), 2).
				MaxWidth(340).FontSize(textSize(13)).Muted().TextCenter().LineHeight(textSize(20))
		})
		return
	}
	joinCount, transferCount := 0, 0
	for _, invitation := range u.invitations {
		if invitationKind(invitation) == "ownership" {
			transferCount++
		} else {
			joinCount++
		}
	}
	stackActions := compact || bounds.Width < u.textExtent(540, 220) || u.theme.Metrics.ScaledText(1) > 1.2
	ui.Scroll().Fill().Scrollbars().Children(func() {
		ui.Row().FillWidth().Justify(ui.Center).PadSides(28, 24, 28, 24).Children(func() {
			ui.Column().FillWidth().MaxWidth(620).Gap(16).Children(func() {
				ui.Column().FillWidth().Gap(4).Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
						ui.Text(i18n.T("我的待确认")).FontSize(textSize(16)).Weight(gfx.WeightSemibold)
						u.badgeText(intString(len(u.invitations)), true)
					})
					ui.Text(i18n.T("收到的群聊邀请与群主转让")).FontSize(textSize(12.5)).Muted()
				})
				if joinCount > 0 {
					u.drawPendingInviteSection(i18n.T("群聊邀请"), joinCount, false, surface, stackActions)
				}
				if transferCount > 0 {
					u.drawPendingInviteSection(i18n.T("群主转让"), transferCount, true, surface, stackActions)
				}
			})
		})
	})
}

func (u *UI) drawPendingInviteSection(heading string, count int, ownership bool, surface ui.Color, stackActions bool) {
	ui.Column().FillWidth().Gap(10).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			ui.Text(heading).FontSize(textSize(13)).Weight(gfx.WeightSemibold).Muted()
			u.badgeText(intString(count), false)
		})
		for _, invitation := range u.invitations {
			if (invitationKind(invitation) == "ownership") != ownership {
				continue
			}
			u.drawPendingInviteCard(invitation, ownership, surface, stackActions)
		}
	})
}

func (u *UI) drawPendingInviteCard(invitation domain.Invitation, ownership bool, surface ui.Color, stackActions bool) {
	name := invitation.GroupName
	if name == "" {
		name = i18n.T("群聊")
	}
	from := u.invitationSenderName(invitation)
	description := from + i18n.T(" 邀请你加入")
	if ownership {
		description = from + i18n.T(" 提议将群主转让给你")
	}
	reject := u.inviteRejectIDs[invitation.ID]
	accept := u.inviteAcceptIDs[invitation.ID]
	rejectLabel := i18n.T("拒绝")
	acceptLabel := i18n.T("加入")
	if ownership {
		rejectLabel = i18n.T("拒绝转让")
		acceptLabel = i18n.T("接受转让")
	}
	drawButtons := func() {
		if namedButton(reject, rejectLabel).Small().Outline().Clicked() {
			u.submit(domain.Command{Kind: domain.RejectInvite, InvitationID: invitation.ID})
		}
		if namedButton(accept, acceptLabel).Small().Primary().Clicked() {
			u.submit(domain.Command{Kind: domain.AcceptInvite, InvitationID: invitation.ID})
		}
	}
	ui.Column().FillWidth().Pad(16).Radius(radiusCard).Background(surface).
		Border(1, u.palette.border).Gap(12).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
			u.initialsAvatar(name, 40)
			ui.Column().Grow(1).Basis(0).MinWidth(0).Gap(3).Children(func() {
				ui.Text(name).FontSize(textSize(14.5)).Weight(gfx.WeightSemibold).Ellipsis()
				ui.Text(description).FontSize(textSize(12.5)).Muted().Ellipsis()
				if !ownership {
					ui.Text(u.invitationMemberLine(invitation)).FontSize(textSize(11.5)).Muted().MaxLines(2)
				}
			})
			if !stackActions {
				ui.Row().Items(ui.Center).Gap(8).Shrink(0).Children(drawButtons)
			}
		})
		if stackActions {
			ui.Flow().FillWidth().Justify(ui.End).Gap(8).Children(drawButtons)
		}
	})
}

func (u *UI) contactPeerActions(peer domain.Peer) {
	height := u.textExtent(40, 16)
	button := func(id gfx.ID, icon gfx.Icon, label, disabledReason string) ui.Box {
		tip := label
		if disabledReason != "" {
			tip = disabledReason
		}
		return ui.Button(label).Icon(icon).MinWidth(116).Height(height).
			PadX(14).Gap(6).Radius(height/2).
			HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: tip})
	}
	isGoIM := peer.Transport == domain.TransportGoIM
	ui.Flow().FillWidth().Justify(ui.Center).PadTop(4).Gap(10).Children(func() {
		if isGoIM && peer.VoiceSupported {
			reason := profileVoiceCallUnavailable(u.state, peer)
			if button(u.ids.contactCall, u.iconPhone, i18n.T("语音通话"), reason).
				Outline().Disabled(reason != "").Clicked() && reason == "" {
				u.startVoiceCall(peer.ID)
			}
		}
		if peer.SupportsVideoCall() {
			reason := profileVideoCallUnavailable(u.state, peer)
			if button(u.ids.contactVideoCall, videoCallIcon, i18n.T("视频通话"), reason).
				Outline().Disabled(reason != "").Clicked() && reason == "" {
				u.startVideoCall(peer.ID)
			}
		}
		if isGoIM && peer.RemoteDesktopSupported {
			reason := remoteDesktopUnavailable(u.state, peer)
			if button(u.ids.contactRemoteDesktop, remoteDesktopIcon, i18n.T("远程桌面"), reason).
				Outline().Disabled(reason != "").Clicked() && reason == "" {
				u.submit(domain.Command{Kind: domain.StartRemoteDesktop, PeerID: peer.ID})
			}
		}
		if button(u.ids.contactTalk, u.iconMessage, i18n.T("发消息"), "").Clicked() {
			u.startDirectFromMembers(peer.ID)
		}
	})
}

func (u *UI) contactEditAction() {
	if namedButton(u.ids.contactTalk, i18n.T("编辑资料")).MinWidth(88).Height(36).PadX(14).Clicked() {
		u.openProfile()
	}
}

func (u *UI) contactIdentity(peer domain.Peer, name string, avatarSize float32, showEdit bool) {
	statusColor := u.palette.secondaryText
	if peer.VisibleOnline() {
		switch peer.Presence {
		case domain.PresenceBusy:
			statusColor = u.palette.danger
		case domain.PresenceAway:
			statusColor = u.palette.icon
		default:
			statusColor = u.palette.success
		}
	}
	ui.Row().FillWidth().Items(ui.Center).Gap(13).Children(func() {
		u.withAnimatedAvatar(func() {
			u.avatarWithPresence(name, peer.Avatar, avatarSize, peer.VisibleOnline(), false, u.theme.Background)
		})
		ui.Column().Grow(1).Basis(0).MinWidth(0).Gap(5).Children(func() {
			if peer.Remark != "" {
				name = peer.Remark
			}
			u.peerNameLine(name, remarkUsername(peer), 22)
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				ui.Row().Size(7, 7).Radius(3.5).Background(statusColor)
				ui.Text(peerPresenceLabel(peer)).FontSize(textSize(12)).Muted()
				ui.Row().Height(21).PadX(7).Items(ui.Center).Radius(6).
					Background(u.palette.selected).Children(func() {
					ui.Text(contactClientLabel(peer)).FontSize(textSize(11)).Color(u.palette.selectedText)
				})
			})
			if peer.Signature != "" {
				ui.Paragraph(normalizeDisplayLineBreaks(peer.Signature), 2).FillWidth().FontSize(textSize(13)).Muted().LineHeight(textSize(19))
			}
		})
		if showEdit {
			u.contactEditAction()
		}
	})
}

func (u *UI) drawContactProfile(peer domain.Peer, group domain.Group, avatarSize float32) {
	name := peer.Name
	if group.ID != "" && slices.Contains(group.Members, peer.ID) {
		name = u.groupMemberName(group.ID, peer.ID)
	}
	u.contactIdentity(peer, name, avatarSize, false)
	u.contactProfileFacts(peer, group, false, false)
}

func (u *UI) contactFact(label, value string) {
	if value == "" {
		return
	}
	ui.Row().FillWidth().MinHeight(28).Gap(12).Items(ui.Center).Children(func() {
		ui.Text(i18n.T(label)).Width(83).FontSize(textSize(12)).Muted()
		ui.Text(value).FontSize(textSize(13)).Grow(1).Ellipsis()
	})
}

type contactValue struct{ label, value string }

func (u *UI) contactValues(fields []contactValue, wide bool) {
	if !wide {
		for _, field := range fields {
			u.contactFact(field.label, field.value)
		}
		return
	}
	for len(fields) > 0 {
		if fields[0].value == "" {
			fields = fields[1:]
			continue
		}
		left, right := fields[0], contactValue{}
		fields = fields[1:]
		for len(fields) > 0 && fields[0].value == "" {
			fields = fields[1:]
		}
		if len(fields) > 0 {
			right, fields = fields[0], fields[1:]
		}
		ui.Row().FillWidth().Gap(18).Children(func() {
			for _, field := range [2]contactValue{left, right} {
				ui.Column().Grow(1).Basis(0).Gap(3).Children(func() {
					if field.value != "" {
						ui.Text(i18n.T(field.label)).FontSize(textSize(12)).Muted().Ellipsis()
						ui.Text(field.value).FontSize(textSize(13)).Ellipsis()
					}
				})
			}
		})
	}
}

func (u *UI) contactProfileFacts(peer domain.Peer, group domain.Group, allowRefresh, wide bool) {
	inGroup := group.ID != "" && slices.Contains(group.Members, peer.ID)
	gender := slices.Index(profileGenderValues[:], peer.Details.Gender)
	values := profileDetailValues(peer.Details)
	hasDetails := inGroup || peer.ContactGroup != "" || gender > 0
	for _, value := range values {
		hasDetails = hasDetails || value != ""
	}
	if hasDetails {
		ui.Divider()
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Text(i18n.T("联系资料")).FontSize(textSize(14)).Weight(gfx.WeightSemibold)
			var facts [9]contactValue
			count := 0
			if inGroup {
				role := i18n.T("群成员")
				if group.OwnerID == peer.ID {
					role = i18n.T("群主")
				}
				facts[0], facts[1], count = contactValue{"群聊", group.Name}, contactValue{"群内角色", role}, 2
			}
			facts[count] = contactValue{"联系人分组", peer.ContactGroup}
			count++
			if gender > 0 {
				facts[count] = contactValue{"性别", i18n.T(profileGenderLabels[gender])}
				count++
			}
			for i, value := range values {
				facts[count] = contactValue{profileDetailLabels[i], value}
				count++
			}
			u.contactValues(facts[:count], wide)
		})
	}
	refresh := allowRefresh && peer.Transport == domain.TransportNeiwangtong && peer.VisibleOnline()
	address := displayPeerAddress(u.state, peer)
	selfOnline := ""
	if peer.ID == u.state.Self.ID {
		if sessionText, totalText, ok := u.selfOnlineDurationSummary(time.Now()); ok {
			selfOnline = i18n.T("本次 ") + sessionText + " · " + i18n.T("累计 ") + totalText + i18n.T("（仅自己可见）")
			if c := ui.Canvas(); c != nil {
				c.RequestFrameIn(30 * time.Second)
			}
		}
	}
	if address != "" || peer.Version != "" || refresh || selfOnline != "" {
		ui.Divider()
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Row().FillWidth().MinHeight(26).Gap(8).Items(ui.Center).Children(func() {
				ui.Text(i18n.T("设备信息")).FontSize(textSize(14)).Weight(gfx.WeightSemibold).Grow(1)
				if refresh && namedButton(u.ids.contactRefreshAvatar, i18n.T("刷新头像")).Small().Outline().Clicked() {
					u.submit(domain.Command{Kind: domain.RefreshPeerAvatar, PeerID: peer.ID})
				}
			})
			facts := []contactValue{{"设备地址", address}, {"版本", peer.Version}}
			if selfOnline != "" {
				facts = append(facts, contactValue{"在线时长", selfOnline})
			}
			u.contactValues(facts, wide)
		})
	}
}

func displayPeerAddress(state domain.State, peer domain.Peer) string {
	if peer.ID != state.Self.ID {
		return peer.Address
	}
	if endpoint := displayLANEndpoint(state); endpoint != "" {
		return endpoint
	}
	host, port, err := net.SplitHostPort(peer.Address)
	if err != nil || port == "" || port == "0" {
		return ""
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || ip.IsUnspecified() {
		return ""
	}
	return net.JoinHostPort(ip.Unmap().String(), port)
}

func (u *UI) drawContactGroupProfile(group domain.Group, compact bool) {
	ui.Row().FillWidth().Items(ui.Center).Gap(13).Children(func() {
		u.drawGroupAvatar(group, 62, false, false, ui.Color{})
		ui.Column().Grow(1).Gap(5).Children(func() {
			ui.Text(group.Name).FontSize(textSize(22)).Weight(gfx.WeightSemibold).Ellipsis()
			ui.Text(intString(len(group.Members)) + " " + i18n.T("位成员")).FontSize(textSize(12)).Muted()
		})
		if !compact {
			u.contactGroupAction(group.ID)
		}
	})
	if compact {
		u.contactGroupAction(group.ID)
	}
	ui.Divider()
	ui.Column().FillWidth().Gap(3).Children(func() {
		u.contactFact("群主", u.groupMemberName(group.ID, group.OwnerID))
		role := i18n.T("群成员")
		if group.OwnerID == u.state.Self.ID {
			role = i18n.T("群主")
		}
		u.contactFact("我的角色", role)
	})
	ui.Divider()
	ui.Column().FillWidth().Gap(4).Children(func() {
		ui.Text(i18n.T("群成员")).FontSize(textSize(14)).Weight(gfx.WeightSemibold)
		for _, id := range group.Members {
			peer := u.state.Peer(id)
			name := u.groupMemberName(group.ID, id)
			var avatarAnchor ui.Box
			row := ui.Row().FillWidth().Height(40).PadX(5).Radius(radiusControl).Items(ui.Center).Gap(9).
				Hover(ui.Look{}.Background(u.palette.hover)).
				HitWith(u.contactMemberIDs[id], name, gfx.HitOptions{Role: gfx.RoleButton}).
				Children(func() {
					avatarAnchor = ui.Row().Size(30, 30).Shrink(0).Children(func() {
						u.avatarStatus(name, peer.Avatar, 30, peer.VisibleOnline())
					})
					ui.Text(name).Ellipsis()
				})
			if row.Clicked() && peer.ID != "" {
				u.openMemberProfileFromBox(id, avatarAnchor)
			}
		}
	})
}

func (u *UI) contactGroupAction(groupID string) {
	if !namedButton(u.ids.contactTalk, i18n.T("进入群聊")).Height(36).PadX(14).Clicked() {
		return
	}
	u.setSection(sectionMessages)
	for _, conversation := range u.groupChats {
		if conversation.GroupID == groupID {
			u.selectConversation(conversation.ID)
			return
		}
	}
}

func (u *UI) chatPeerAvatar(hit gfx.ID, peerID, name, path string, size float32) {
	if peerID == "" {
		u.avatarWithPresence(name, path, size, false, false, u.palette.chat)
		return
	}
	avatarBox := ui.Stack().Size(size, size).Radius(size/2).
		Hover(ui.Look{}.Ring(2, u.theme.Primary.WithAlpha(0.35))).
		HitWith(hit, i18n.T("查看资料")+" · "+name, gfx.HitOptions{
			Role:      gfx.RoleButton,
			Cursor:    gfx.PointerCursorHand,
			SkipFocus: true,
		}).
		Children(func() { u.peerAvatarStatus(name, path, size, u.state.Peer(peerID), u.palette.chat) })
	if avatarBox.Clicked() {
		u.openMemberProfileFromBox(peerID, avatarBox)
		return
	}
	if event, ok := ui.Canvas().PointerOn(hit); ok && event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary {
		u.openShellMenu(shellMenuAvatar, peerID, event.X, event.Y)
		ui.Canvas().Consume()
	}
}

func (u *UI) drawAvatarContextMenu(canvas *gfx.Canvas, viewport ui.Rect) {
	menu := u.beginShellMenu(canvas, viewport, 1, 0)
	menu.AddItem(components.ContextMenuItem{ID: u.ids.shellMenuProfile, Label: i18n.T("查看资料"), Icon: u.iconUsers})
	menu.End()
	if canvas.Clicked(u.ids.shellMenuProfile) {
		id := u.shellMenu.target
		anchor := ui.Rect{X: u.shellMenu.x, Y: u.shellMenu.y, Width: 1, Height: 1}
		u.closeShellMenu()
		u.openMemberProfile(id, anchor)
	} else if canvas.Clicked(u.ids.shellMenuDismiss) {
		u.closeShellMenu()
	}
}
