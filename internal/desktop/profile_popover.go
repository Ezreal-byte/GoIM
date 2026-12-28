package desktop

import (
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type memberProfilePopoverIDs struct {
	voice        gfx.ID
	video        gfx.ID
	remote       gfx.ID
	revealMobile gfx.ID
	copyCompany  gfx.ID
	copyDept     gfx.ID
	copyEmail    gfx.ID
	copyMobile   gfx.ID
	copyPhone    gfx.ID
	copyAddress  gfx.ID
}

func (u *UI) initMemberProfilePopoverIDs() {
	sub := u.tree.Sub(u.ids.dialog, u.tree.Name("member-profile-card"))
	u.ids.memberProfileCard = memberProfilePopoverIDs{
		voice:        u.tree.ID(sub, "voice"),
		video:        u.tree.ID(sub, "video"),
		remote:       u.tree.ID(sub, "remote-desktop"),
		revealMobile: u.tree.ID(sub, "reveal-mobile"),
		copyCompany:  u.tree.ID(sub, "copy-company"),
		copyDept:     u.tree.ID(sub, "copy-dept"),
		copyEmail:    u.tree.ID(sub, "copy-email"),
		copyMobile:   u.tree.ID(sub, "copy-mobile"),
		copyPhone:    u.tree.ID(sub, "copy-phone"),
		copyAddress:  u.tree.ID(sub, "copy-address"),
	}
}

func (u *UI) openMemberProfile(peerID string, anchor ui.Rect) {
	if peerID == "" {
		return
	}
	u.memberProfile = peerID
	u.memberProfileAnchor = anchor
	u.memberProfileAnchorBox = ui.Box{}
	u.memberProfileRevealMobile = false
	u.memberMenu = ""
	u.closeChatPickers()
	u.moreOpen = false
}

func (u *UI) openMemberProfileFromBox(peerID string, box ui.Box) {
	u.openMemberProfile(peerID, ui.Rect{})
	u.memberProfileAnchorBox = box
}

func (u *UI) closeMemberProfile() {
	u.memberProfile = ""
	u.memberProfileAnchor = ui.Rect{}
	u.memberProfileAnchorBox = ui.Box{}
	u.memberProfileRevealMobile = false
}

func maskProfileMobile(raw string) string {
	clean := strings.TrimSpace(raw)
	if len(clean) == 11 && !strings.Contains(clean, "*") {
		allDigits := true
		for i := 0; i < len(clean); i++ {
			if clean[i] < '0' || clean[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return clean[:3] + "****" + clean[7:]
		}
	}
	return clean
}

func profileVoiceCallUnavailable(state domain.State, peer domain.Peer) string {
	switch {
	case state.Locked:
		return i18n.T("请先解锁 GoIM")
	case state.VoiceCall.ID != "" && state.VoiceCall.Live():
		return i18n.T("请先结束当前语音通话。")
	case peer.ID == "" || peer.ID == state.Self.ID || !peer.VisibleOnline():
		return i18n.T("联系人上线后即可发起语音通话。")
	case peer.Transport != domain.TransportGoIM || !peer.VoiceSupported:
		return i18n.T("对方客户端版本不支持语音通话")
	default:
		return ""
	}
}

func profileVideoCallUnavailable(state domain.State, peer domain.Peer) string {
	switch {
	case state.Locked:
		return i18n.T("请先解锁 GoIM")
	case state.VoiceCall.ID != "" && state.VoiceCall.Live():
		return i18n.T("请先结束当前语音通话。")
	case peer.ID == "" || peer.ID == state.Self.ID || !peer.VisibleOnline():
		return i18n.T("联系人上线后即可发起视频通话。")
	case peer.Transport != domain.TransportGoIM || !peer.VideoSupported:
		return i18n.T("对方客户端版本不支持视频通话")
	default:
		return ""
	}
}

func (u *UI) profileStatusColors(peer domain.Peer) (dot, pillBg, pillFg ui.Color) {
	if !peer.VisibleOnline() {
		return u.palette.secondaryText, u.palette.incoming, u.palette.secondaryText
	}
	switch peer.Presence {
	case domain.PresenceBusy:
		return u.palette.danger, u.palette.danger.WithAlpha(0.14), u.palette.danger
	case domain.PresenceAway:
		amber := ui.RGB(217, 119, 6)
		return amber, amber.WithAlpha(0.14), amber
	default:
		return u.palette.success, u.palette.success.WithAlpha(0.14), u.palette.success
	}
}

type profilePopoverRow struct {
	label     string
	display   string
	copyValue string
	copyID    gfx.ID
	mono      bool
	isMobile  bool
}

func (u *UI) buildMemberProfileRows(peer domain.Peer, group domain.Group, inGroup, self bool) (contactRows []profilePopoverRow, deviceRows []profilePopoverRow) {
	if inGroup {
		contactRows = append(contactRows, profilePopoverRow{label: "群聊", display: group.Name})
		role := i18n.T("群成员")
		if group.OwnerID == peer.ID {
			role = i18n.T("群主")
		}
		contactRows = append(contactRows, profilePopoverRow{label: "群内角色", display: role})
	}
	if peer.ContactGroup != "" {
		contactRows = append(contactRows, profilePopoverRow{label: "联系人分组", display: peer.ContactGroup})
	}
	if idx := slices.Index(profileGenderValues[:], peer.Details.Gender); idx > 0 {
		contactRows = append(contactRows, profilePopoverRow{label: "性别", display: i18n.T(profileGenderLabels[idx])})
	}
	if v := strings.TrimSpace(peer.Details.Company); v != "" {
		contactRows = append(contactRows, profilePopoverRow{
			label: "公司", display: v, copyValue: v, copyID: u.ids.memberProfileCard.copyCompany,
		})
	}
	if v := strings.TrimSpace(peer.Details.Department); v != "" {
		contactRows = append(contactRows, profilePopoverRow{
			label: "部门", display: v, copyValue: v, copyID: u.ids.memberProfileCard.copyDept,
		})
	}
	if v := strings.TrimSpace(peer.Details.Email); v != "" {
		contactRows = append(contactRows, profilePopoverRow{
			label: "邮箱", display: v, copyValue: v, copyID: u.ids.memberProfileCard.copyEmail,
		})
	}
	if v := strings.TrimSpace(peer.Details.Mobile); v != "" {
		display := maskProfileMobile(v)
		if u.memberProfileRevealMobile {
			display = v
		}
		contactRows = append(contactRows, profilePopoverRow{
			label: "手机", display: display, copyValue: v, copyID: u.ids.memberProfileCard.copyMobile, mono: true, isMobile: true,
		})
	}
	if v := strings.TrimSpace(peer.Details.Phone); v != "" {
		contactRows = append(contactRows, profilePopoverRow{
			label: "座机", display: v, copyValue: v, copyID: u.ids.memberProfileCard.copyPhone, mono: true,
		})
	}

	if address := displayPeerAddress(u.state, peer); address != "" {
		deviceRows = append(deviceRows, profilePopoverRow{
			label: "设备地址", display: address, copyValue: address, copyID: u.ids.memberProfileCard.copyAddress, mono: true,
		})
	}
	if peer.Version != "" {
		deviceRows = append(deviceRows, profilePopoverRow{label: "版本", display: peer.Version, mono: true})
	}
	if self {
		if sessionText, totalText, ok := u.selfOnlineDurationSummary(time.Now()); ok {
			summary := i18n.T("本次 ") + sessionText + " · " + i18n.T("累计 ") + totalText
			deviceRows = append(deviceRows, profilePopoverRow{label: "在线时长", display: summary})
			if c := ui.Canvas(); c != nil {
				c.RequestFrameIn(30 * time.Second)
			}
		}
	}
	return contactRows, deviceRows
}

func (u *UI) positionMemberProfileCard(viewport ui.Rect, cardW, cardH float32) ui.Rect {
	pad := float32(12)
	cardW = min(cardW, max(240, viewport.Width-2*pad))
	cardH = min(cardH, max(200, viewport.Height-2*pad))
	anchor := u.memberProfileAnchor
	if anchor.Width <= 0 || anchor.Height <= 0 {
		return ui.Rect{
			X:      viewport.X + (viewport.Width-cardW)/2,
			Y:      viewport.Y + (viewport.Height-cardH)/2,
			Width:  cardW,
			Height: cardH,
		}
	}
	// Prefer placing card to the right of the clicked avatar; flip to left if near right edge.
	x := anchor.Right() + 10
	if x+cardW > viewport.Right()-pad {
		x = anchor.X - cardW - 10
	}
	x = min(max(x, viewport.X+pad), viewport.Right()-cardW-pad)

	y := anchor.Y - 8
	if y+cardH > viewport.Bottom()-pad {
		y = viewport.Bottom() - cardH - pad
	}
	y = max(y, viewport.Y+pad)
	return ui.Rect{X: x, Y: y, Width: cardW, Height: cardH}
}

func (u *UI) drawMemberProfile(canvas *gfx.Canvas, viewport ui.Rect) {
	if u.memberProfileAnchorBox.Valid() {
		if rect := u.memberProfileAnchorBox.Rect(); rect.Width > 0 && rect.Height > 0 {
			u.memberProfileAnchor = rect
		}
		u.memberProfileAnchorBox = ui.Box{}
	}
	peer := u.state.Peer(u.memberProfile)
	if peer.ID == "" {
		u.closeMemberProfile()
		return
	}
	groupID := u.state.Conversation(u.selected).GroupID
	if u.section == sectionContacts {
		groupID = u.contactGroup
	}
	group := u.state.Group(groupID)
	inGroup := group.ID != "" && slices.Contains(group.Members, peer.ID)
	self := peer.ID == u.state.Self.ID

	displayName := peer.Name
	if inGroup {
		displayName = u.groupMemberName(group.ID, peer.ID)
	}
	if peer.Remark != "" {
		displayName = peer.Remark
	}
	if displayName == "" {
		displayName = i18n.T("未知联系人")
	}

	title := i18n.T("联系人资料")
	if inGroup {
		title = i18n.T("成员资料")
	}

	contactRows, deviceRows := u.buildMemberProfileRows(peer, group, inGroup, self)

	// Estimate card height accurately so short profiles stay crisp and compact
	// while richly populated profiles scroll cleanly without clipping.
	scale := max(float32(1), u.theme.Metrics.ScaledText(1))
	cardW := min(max(float32(344), float32(344)*min(scale, 1.35)), max(260, viewport.Width-24))
	headerH := float32(118) * scale
	if peer.Signature != "" {
		headerH += 26 * scale
	}
	if remarkUsername(peer) != "" {
		headerH += 18 * scale
	}
	rowCount := len(contactRows) + len(deviceRows)
	sections := 0
	if len(contactRows) > 0 {
		sections++
	}
	if len(deviceRows) > 0 {
		sections++
	}
	if rowCount == 0 {
		rowCount = 1
	}
	bodyH := float32(rowCount)*29*scale + float32(sections)*32*scale + 34
	footerH := float32(68) * scale
	cardH := min(max(240, headerH+bodyH+footerH), min(600*min(scale, 1.3), viewport.Height-24))
	cardRect := u.positionMemberProfileCard(viewport, cardW, cardH)

	dotColor, pillBg, pillFg := u.profileStatusColors(peer)

	canvas.PushLayer(74)
	defer canvas.PopLayer()
	canvas.Hit(u.ids.memberProfileDismiss, viewport)
	canvas.Block(cardRect)

	var startChat, editProfile, startVoice, startVideo, startRemote bool
	var copyLabel, copyVal string
	var toggleMobile bool

	u.dialogPage.Draw(canvas, cardRect, func() {
		ui.Part("member-profile-popover")
		ui.Column().Fill().Radius(radiusStage).Clip().
			Background(u.palette.fileCard).Border(1, u.palette.border).Shadow(gfx.ShadowLG).
			Children(func() {
				// Compact caption bar + close button
				ui.Row().FillWidth().PadSides(10, 12, 2, 16).Items(ui.Center).Children(func() {
					ui.Text(title).FontSize(textSize(11)).Weight(gfx.WeightMedium).Muted().Grow(1)
					if u.iconButton(u.ids.memberProfileClose, u.iconX, i18n.T("关闭"), 24).Clicked() {
						u.closeMemberProfile()
					}
				})

				// Top Identity Header (Synergy IM UserProfilePopover style)
				ui.Column().FillWidth().PadSides(4, 16, 12, 16).Gap(8).Children(func() {
					ui.Row().FillWidth().Items(ui.Start).Gap(13).Children(func() {
						// Rounded-square 54x54 avatar with presence dot
						ui.Stack().Size(54, 54).Shrink(0).Children(func() {
							ui.Stack().Size(54, 54).Radius(12).Clip().Background(u.palette.mutedAvatar).Children(func() {
								u.withAnimatedAvatar(func() {
									bm := u.liveAvatarBitmap(ui.Canvas(), peer.Avatar)
									if bitmapReady(bm) {
										ui.Image(bm).Fill()
										return
									}
									ui.Row().Fill().Center().Children(func() {
										u.avatarInitial(displayName, 54)
									})
								})
							})
							ui.Stack().Size(14, 14).Absolute().Right(-1).Bottom(-1).Radius(7).
								Background(u.palette.fileCard).Center().Children(func() {
								ui.Row().Size(9, 9).Radius(4.5).Background(dotColor)
							})
						})

						ui.Column().Grow(1).MinWidth(0).Gap(4).Children(func() {
							// Name + status pill
							ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
								ui.Text(displayName).FontSize(textSize(15.5)).Weight(gfx.WeightSemibold).Ellipsis()
								ui.Row().PadSides(2, 7, 2, 6).Radius(99).Gap(4).Items(ui.Center).
									Background(pillBg).Shrink(0).Children(func() {
									ui.Row().Size(6, 6).Radius(3).Background(dotColor)
									ui.Text(peerPresenceLabel(peer)).FontSize(textSize(10)).Weight(gfx.WeightMedium).Color(pillFg)
								})
							})

							// Original name when remark is set
							if orig := remarkUsername(peer); orig != "" {
								ui.Text(i18n.T("原名：") + orig).FontSize(textSize(11.5)).Muted().Ellipsis()
							}

							// Client type & group role badges
							ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
								ui.Row().PadSides(1, 6, 1, 6).Radius(5).Background(u.palette.selected).Shrink(0).Children(func() {
									ui.Text(contactClientLabel(peer)).FontSize(textSize(10.5)).Weight(gfx.WeightMedium).Color(u.palette.selectedText)
								})
								if inGroup && group.OwnerID == peer.ID {
									ui.Row().PadSides(1, 6, 1, 6).Radius(5).Background(u.palette.mutedAvatar).Shrink(0).Children(func() {
										ui.Text(i18n.T("群主")).FontSize(textSize(10.5)).Muted()
									})
								}
							})
						})
					})

					if peer.Signature != "" {
						ui.Wrap(peer.Signature).FillWidth().FontSize(textSize(12)).Muted().MaxLines(2)
					}
				})

				ui.Row().FillWidth().Height(1).Background(u.palette.border)

				// Middle Details Section (scrollable, label/value rows with click-to-copy)
				ui.Part("profile-details")
				ui.Scroll().Grow(1).FillWidth().Scrollbars().Children(func() {
					ui.Column().FillWidth().PadSides(10, 16, 10, 16).Gap(10).Children(func() {
						if len(contactRows) > 0 {
							ui.Column().FillWidth().Gap(5).Children(func() {
								ui.Text(i18n.T("联系资料")).FontSize(textSize(11)).Weight(gfx.WeightSemibold).Muted()
								for _, row := range contactRows {
									if clickedCopy, clickedReveal := u.drawProfilePopoverRow(row); clickedCopy {
										copyLabel, copyVal = i18n.T(row.label), row.copyValue
									} else if clickedReveal {
										toggleMobile = true
									}
								}
							})
						}
						if len(contactRows) > 0 && len(deviceRows) > 0 {
							ui.Divider()
						}
						if len(deviceRows) > 0 {
							ui.Column().FillWidth().Gap(5).Children(func() {
								ui.Text(i18n.T("设备信息")).FontSize(textSize(11)).Weight(gfx.WeightSemibold).Muted()
								for _, row := range deviceRows {
									if clickedCopy, _ := u.drawProfilePopoverRow(row); clickedCopy {
										copyLabel, copyVal = i18n.T(row.label), row.copyValue
									}
								}
							})
						}
						if len(contactRows) == 0 && len(deviceRows) == 0 {
							ui.Text(i18n.T("暂无更多资料")).FontSize(textSize(12)).Muted()
						}
					})
				})

				ui.Row().FillWidth().Height(1).Background(u.palette.border)

				// Bottom Action Tile Bar (WeChat / Synergy IM style)
				ui.Row().FillWidth().PadSides(8, 10, 8, 10).Gap(4).
					Background(u.palette.incoming).Items(ui.Center).Justify(ui.Center).Children(func() {
					if self {
						if u.drawProfileActionTile(u.ids.memberProfileTalk, u.iconPencil, i18n.T("编辑资料"), "", false) {
							editProfile = true
						}
						return
					}
					voiceReason := profileVoiceCallUnavailable(u.state, peer)
					videoReason := profileVideoCallUnavailable(u.state, peer)
					remoteReason := remoteDesktopUnavailable(u.state, peer)

					if u.drawProfileActionTile(u.ids.memberProfileTalk, u.iconMessage, i18n.T("发消息"), "", true) {
						startChat = true
					}
					if u.drawProfileActionTile(u.ids.memberProfileCard.voice, u.iconPhone, i18n.T("语音通话"), voiceReason, true) {
						startVoice = true
					}
					if u.drawProfileActionTile(u.ids.memberProfileCard.video, videoCallIcon, i18n.T("视频通话"), videoReason, true) {
						startVideo = true
					}
					if u.drawProfileActionTile(u.ids.memberProfileCard.remote, remoteDesktopIcon, i18n.T("远程桌面"), remoteReason, true) {
						startRemote = true
					}
				})
			})
	})

	switch {
	case canvas.Clicked(u.ids.memberProfileDismiss):
		u.closeMemberProfile()
	case toggleMobile:
		u.memberProfileRevealMobile = !u.memberProfileRevealMobile
		canvas.RequestFrame()
	case copyVal != "":
		lbl, val := copyLabel, copyVal
		canvas.AfterPaint(func() {
			if err := app.SetClipboardText(val); err != nil {
				u.showToast(i18n.T("复制失败"), err.Error(), components.ToastError)
				return
			}
			msg := lbl + i18n.T("已复制")
			if u.state.Settings.Language == "en" {
				msg = lbl + " copied"
			}
			u.showToast(msg, val, components.ToastSuccess)
		})
	case editProfile:
		u.closeMemberProfile()
		u.openProfile()
	case startChat:
		u.startDirectFromMembers(peer.ID)
	case startVoice:
		u.closeMemberProfile()
		u.startVoiceCall(peer.ID)
	case startVideo:
		u.closeMemberProfile()
		u.startVideoCall(peer.ID)
	case startRemote:
		u.closeMemberProfile()
		u.submit(domain.Command{Kind: domain.StartRemoteDesktop, PeerID: peer.ID})
	}
}

func (u *UI) drawProfilePopoverRow(row profilePopoverRow) (clickedCopy, clickedReveal bool) {
	ui.Row().FillWidth().MinHeight(24).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(i18n.T(row.label)).Width(64).FontSize(textSize(11.5)).Muted().Ellipsis().Shrink(0)
		ui.Row().Grow(1).MinWidth(0).Gap(4).Items(ui.Center).Children(func() {
			if !row.copyID.IsZero() && row.copyValue != "" {
				valBox := ui.Row().Grow(1).MinWidth(0).PadSides(2, 4, 2, 4).Radius(4).
					Hover(ui.Look{}.Background(u.palette.hover)).
					HitWith(row.copyID, i18n.T("复制")+i18n.T(row.label), gfx.HitOptions{
						Role:   gfx.RoleButton,
						Cursor: gfx.PointerCursorHand,
						Hint:   i18n.T("点击复制") + i18n.T(row.label),
					}).Children(func() {
					t := ui.Text(row.display).FontSize(textSize(12)).Ellipsis()
					if row.mono {
						t.Mono()
					}
				})
				if valBox.Clicked() {
					clickedCopy = true
				}
			} else {
				t := ui.Text(row.display).FontSize(textSize(12)).Grow(1).Ellipsis()
				if row.mono {
					t.Mono()
				}
			}
			if row.isMobile {
				ic := Eye
				tip := i18n.T("显示手机号")
				if u.memberProfileRevealMobile {
					ic = robotIconEyeOff
					tip = i18n.T("隐藏手机号")
				}
				if u.iconButton(u.ids.memberProfileCard.revealMobile, ic, tip, 22).Clicked() {
					clickedReveal = true
				}
			}
		})
	})
	return clickedCopy, clickedReveal
}

func (u *UI) drawProfileActionTile(id gfx.ID, icon gfx.Icon, label, disabledReason string, grow bool) bool {
	disabled := disabledReason != ""
	hint := label
	if disabled {
		hint = disabledReason
	}
	fg := u.palette.selectedText
	if disabled {
		fg = u.palette.secondaryText.WithAlpha(0.48)
	}
	tile := ui.Column().PadSides(7, 6, 7, 6).Radius(9).Gap(5).
		Items(ui.Center).Justify(ui.Center).
		Disabled(disabled).
		HitWith(id, label, gfx.HitOptions{
			Role:   gfx.RoleButton,
			Cursor: gfx.PointerCursorHand,
			Hint:   hint,
		}).
		Tooltip(hint)
	if grow {
		tile.Grow(1).Basis(0).MinWidth(0)
	} else {
		tile.MinWidth(108)
	}
	if !disabled {
		tile.Hover(ui.Look{}.Background(u.palette.hover)).
			Focus(ui.Look{}.Ring(1.5, u.theme.Ring))
	}
	tile.Children(func() {
		ui.Icon(icon).Size(18, 18).Color(fg)
		ui.Text(label).FontSize(textSize(11.5)).Weight(gfx.WeightMedium).Color(fg).Ellipsis()
	})
	return tile.Clicked() && !disabled
}
