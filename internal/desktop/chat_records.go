package desktop

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
	"goim/internal/i18n"
)

// Older stores only contain a system message. Keep those records readable,
// without inventing a direction that was never persisted.
func isVoiceRecord(m domain.Message) bool {
	return m.Voice != nil || m.Kind == "system" && strings.HasPrefix(m.ID, "voice:")
}

func isRecordMessage(m domain.Message) bool {
	return isVoiceRecord(m) || m.RemoteDesktop != nil
}

func voiceReasonLabel(reason string) string {
	switch reason {
	case "declined":
		return i18n.T("通话已拒绝")
	case "busy":
		return i18n.T("对方忙线")
	case "no_answer":
		return i18n.T("无人接听")
	case "cancelled":
		return i18n.T("通话已取消")
	case "disconnected":
		return i18n.T("连接已断开")
	case "unavailable":
		return i18n.T("对方不可用")
	case "incompatible":
		return i18n.T("客户端不兼容")
	default:
		return i18n.T("通话已结束")
	}
}

func voiceOutcomeText(m domain.Message) string {
	if m.Voice != nil {
		if m.Voice.Connected {
			sec := max(0, m.Voice.DurationSeconds)
			return fmt.Sprintf("%s %02d:%02d", i18n.T("通话时长"), sec/60, sec%60)
		}
		if m.Voice.Reason != "" {
			return voiceReasonLabel(m.Voice.Reason)
		}
	}
	detail := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(m.Text, "语音通话 · "), "视频通话 · "))
	if detail == "" {
		if m.Voice != nil && m.Voice.Video {
			return i18n.T("视频通话")
		}
		return i18n.T("语音通话")
	}
	if rest, ok := strings.CutPrefix(detail, "通话时长 "); ok {
		return i18n.T("通话时长") + " " + rest
	}
	return i18n.T(detail)
}

func voiceRecordLabel(m domain.Message) string {
	detail := voiceOutcomeText(m)
	if m.Voice == nil || (m.Voice.Direction != domain.VoiceCallOutgoing && m.Voice.Direction != domain.VoiceCallIncoming) {
		if (m.Voice != nil && m.Voice.Video) || strings.HasPrefix(m.Text, "视频通话 · ") {
			return i18n.T("视频通话") + " · " + detail
		}
		return i18n.T("语音通话") + " · " + detail
	}
	if m.Voice.Video {
		direction := i18n.T("呼出视频通话")
		if m.Voice.Direction == domain.VoiceCallIncoming {
			direction = i18n.T("呼入视频通话")
		}
		return direction + " · " + detail
	}
	direction := i18n.T("呼出通话")
	if m.Voice.Direction == domain.VoiceCallIncoming {
		direction = i18n.T("呼入通话")
	}
	return direction + " · " + detail
}

func voiceRecordOwn(m domain.Message) (own bool, directional bool) {
	if m.Voice == nil {
		return false, false
	}
	switch m.Voice.Direction {
	case domain.VoiceCallOutgoing:
		return true, true
	case domain.VoiceCallIncoming:
		return false, true
	default:
		return false, false
	}
}

func voiceRecordFailedIcon(m domain.Message) bool {
	if m.Voice != nil {
		if m.Voice.Connected {
			return false
		}
		switch m.Voice.Reason {
		case "declined", "busy", "no_answer", "cancelled", "disconnected", "unavailable", "incompatible":
			return true
		}
	}
	return strings.Contains(m.Text, "拒绝") || strings.Contains(m.Text, "无人接听")
}

func (u *UI) recordIncomingPeer(conversation domain.Conversation, message domain.Message) (domain.Peer, bool) {
	if conversation.Kind == "direct" && conversation.PeerID != "" && conversation.PeerID != u.state.Self.ID {
		return u.state.Peer(conversation.PeerID), true
	}
	if message.SenderID != "" && message.SenderID != u.state.Self.ID {
		return u.state.Peer(message.SenderID), true
	}
	return domain.Peer{}, false
}

func (u *UI) drawRecordHeader(conversation domain.Conversation, message domain.Message, own bool, incomingPeer domain.Peer, maxWidth float32) {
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
		name := incomingPeer.DisplayName()
		if name != "" {
			ui.Column().MaxWidth(max(float32(80), maxWidth-72)).MinWidth(0).Children(func() {
				ui.Text(name).FontSize(textSize(11.5)).Weight(gfx.WeightMedium).Color(u.palette.secondaryText).Ellipsis()
			})
		}
		u.messageTime(message, false)
	})
}

func (u *UI) drawRecordBubbleRow(conversation domain.Conversation, message domain.Message, own bool, incomingPeer domain.Peer, maxWidth float32, body func()) {
	if u.messageOnRight(own) {
		ui.Row().FillWidth().Justify(ui.End).Items(ui.Start).Gap(10).Children(func() {
			ui.Column().MaxWidth(maxWidth).Gap(4).Items(ui.End).Children(func() {
				u.drawRecordHeader(conversation, message, true, domain.Peer{}, maxWidth)
				body()
			})
			u.ownMessageAvatar()
		})
		return
	}
	ui.Row().FillWidth().Justify(ui.Start).Items(ui.Start).Gap(10).Children(func() {
		if own {
			u.ownMessageAvatar()
		} else {
			u.chatPeerAvatar(u.messageAvatarIDs[message.ID], incomingPeer.ID, incomingPeer.DisplayName(), incomingPeer.Avatar, 32)
		}
		ui.Column().MaxWidth(maxWidth).Gap(4).Items(ui.Start).Children(func() {
			u.drawRecordHeader(conversation, message, own, incomingPeer, maxWidth)
			body()
		})
	})
}

func (u *UI) drawVoiceRecord(conversation domain.Conversation, message domain.Message, maxWidth float32) {
	isVideo := message.Voice != nil && message.Voice.Video
	icon := u.iconPhone
	if isVideo {
		icon = videoCallIcon
	}
	iconColor := u.theme.Foreground
	if message.Voice != nil && message.Voice.Connected {
		iconColor = u.palette.success
	} else if voiceRecordFailedIcon(message) {
		if isVideo {
			icon = videoCallOffIcon
		} else {
			icon = u.iconPhoneOff
		}
		iconColor = u.palette.secondaryText
	}

	own, directional := voiceRecordOwn(message)
	var incomingPeer domain.Peer
	if directional && !own {
		var ok bool
		incomingPeer, ok = u.recordIncomingPeer(conversation, message)
		if !ok {
			directional = false
		}
	}

	if !directional {
		ui.Row().FillWidth().Justify(ui.Center).Children(func() {
			card := ui.Row().MaxWidthPercent(90).PadSides(8, 13, 8, 13).Radius(radiusBubble).Gap(8).Items(ui.Center).
				HitWith(u.messageIDs[message.ID], i18n.T("查看通话记录"), gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand}).
				Background(u.palette.incoming).Border(1, u.palette.bubbleBorder).
				Hover(ui.Look{}.Background(u.palette.hover)).Children(func() {
				ui.Icon(icon).Size(15, 15).Color(iconColor).Shrink(0)
				ui.Wrap(voiceRecordLabel(message)).FontSize(textSize(12.5)).Color(u.theme.Foreground)
				ui.Text(shortTime(message.CreatedAt)).FontSize(textSize(11)).Muted().Shrink(0)
			})
			u.messageContextPointer(ui.Canvas(), u.messageIDs[message.ID], message)
			u.recordMessageHoverTarget(message, false, card)
			if card.Clicked() {
				u.closeDrawer()
				u.activeVoiceRecord = message
				u.drawer = "files"
			}
		})
		return
	}

	peer := u.state.Peer(conversation.PeerID)
	canRedial := false
	if conversation.Kind == "direct" && peer.ID != "" && u.chatReadOnlyReason(conversation) == "" {
		if isVideo {
			canRedial = profileVideoCallUnavailable(u.state, peer) == ""
		} else {
			canRedial = profileVoiceCallUnavailable(u.state, peer) == ""
		}
	}
	hint := i18n.T("查看通话详情")
	if canRedial {
		hint = i18n.T("点击回拨")
	}

	background := u.palette.incoming
	hoverBg := u.palette.hover
	if own {
		background = u.palette.own
		hoverBg = u.palette.own.Mix(u.theme.Foreground, 0.05)
	}
	textMaxW := max(float32(80), maxWidth-56)

	u.drawRecordBubbleRow(conversation, message, own, incomingPeer, maxWidth, func() {
		bubble := ui.Row().MaxWidth(maxWidth).PadSides(9, 14, 9, 14).Radius(radiusBubble).Gap(8).Items(ui.Center).
			Background(background).Border(1, u.palette.bubbleBorder).
			Hover(ui.Look{}.Background(hoverBg)).
			Focus(ui.Look{}.Ring(1.5, u.theme.Ring)).
			HitWith(u.messageIDs[message.ID], voiceRecordLabel(message), gfx.HitOptions{
				Role:   gfx.RoleButton,
				Cursor: gfx.PointerCursorHand,
				Hint:   hint,
			}).
			Tooltip(hint).
			Children(func() {
				if u.messageOnRight(own) {
					ui.Wrap(voiceOutcomeText(message)).MaxWidth(textMaxW).FontSize(textSize(u.chatText(13.5))).Color(u.theme.Foreground)
					ui.Icon(icon).Size(16, 16).Color(iconColor).Shrink(0)
				} else {
					ui.Icon(icon).Size(16, 16).Color(iconColor).Shrink(0)
					ui.Wrap(voiceOutcomeText(message)).MaxWidth(textMaxW).FontSize(textSize(u.chatText(13.5))).Color(u.theme.Foreground)
				}
			})
		u.messageContextPointer(ui.Canvas(), u.messageIDs[message.ID], message)
		u.recordMessageHoverTarget(message, own, bubble)
		if bubble.Clicked() {
			if canRedial {
				if isVideo {
					u.startVideoCall(peer.ID)
				} else {
					u.startVoiceCall(peer.ID)
				}
				return
			}
			u.closeDrawer()
			u.activeVoiceRecord = message
			u.drawer = "files"
		}
	})
}

func (u *UI) drawVoiceRecordDetail(message domain.Message) {
	ui.Part("call-record-detail")
	ui.Scroll().Fill().Scrollbars().Gap(16).Children(func() {
		icon := u.iconPhone
		title := i18n.T("语音通话")
		if message.Voice != nil && message.Voice.Video {
			icon = videoCallIcon
			title = i18n.T("视频通话")
		}
		ui.Row().Gap(12).Items(ui.Center).Children(func() {
			ui.Icon(icon).Size(32, 32).Color(u.theme.Primary)
			ui.Text(title).FontSize(textSize(17)).Weight(gfx.WeightSemibold)
		})
		ui.Divider()
		u.fileInfoRow(i18n.T("所在会话"), u.conversationTitle(u.state.Conversation(message.ConversationID)))
		u.fileInfoRow(i18n.T("记录时间"), longDate(message.CreatedAt))
		u.fileInfoRow(i18n.T("通话结果"), voiceOutcomeText(message))
		direction := i18n.T("旧记录未保存通话方向")
		if message.Voice != nil {
			switch message.Voice.Direction {
			case domain.VoiceCallOutgoing:
				if message.Voice.Video {
					direction = i18n.T("呼出视频通话")
				} else {
					direction = i18n.T("呼出通话")
				}
			case domain.VoiceCallIncoming:
				if message.Voice.Video {
					direction = i18n.T("呼入视频通话")
				} else {
					direction = i18n.T("呼入通话")
				}
			}
		}
		u.fileInfoRow(i18n.T("通话方向"), direction)
	})
}

func remoteDesktopRecordLabel(record domain.RemoteDesktopRecord) string {
	direction := i18n.T("发起远程桌面")
	switch {
	case record.RequestedHelp:
		direction = i18n.T("请求对方协助")
	case record.Incoming && !record.Host:
		direction = i18n.T("协助对方电脑")
	case record.Incoming:
		direction = i18n.T("收到远程协助请求")
	}
	label := direction + " · " + i18n.T(record.Outcome())
	if record.Connected {
		label += " · " + record.Duration()
	}
	return label
}

func remoteDesktopBubbleText(record domain.RemoteDesktopRecord) string {
	label := i18n.T("远程桌面")
	switch {
	case record.RequestedHelp:
		label = i18n.T("请求对方协助")
	case record.Incoming && !record.Host:
		label = i18n.T("协助对方电脑")
	case record.Incoming:
		label = i18n.T("远程协助请求")
	}
	if record.Connected {
		return label + " · " + i18n.T("时长 ") + record.Duration()
	}
	return label + " · " + i18n.T(record.Outcome())
}

func (u *UI) drawRemoteDesktopRecord(conversation domain.Conversation, message domain.Message, maxWidth float32) {
	record := *message.RemoteDesktop
	own := !record.Incoming
	iconColor := u.palette.secondaryText
	if record.Connected {
		iconColor = u.palette.success
	}

	var incomingPeer domain.Peer
	directional := true
	if !own {
		var ok bool
		incomingPeer, ok = u.recordIncomingPeer(conversation, message)
		if !ok {
			directional = false
		}
	}

	if !directional {
		ui.Row().FillWidth().Justify(ui.Center).Children(func() {
			card := ui.Row().MaxWidthPercent(90).PadSides(8, 13, 8, 13).Radius(radiusBubble).Gap(8).Items(ui.Center).
				HitWith(u.messageIDs[message.ID], remoteDesktopRecordLabel(record), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true}).
				Background(u.palette.incoming).Border(1, u.palette.bubbleBorder).Children(func() {
				ui.Icon(remoteDesktopIcon).Size(15, 15).Color(iconColor).Shrink(0)
				ui.Wrap(remoteDesktopRecordLabel(record)).FontSize(textSize(12.5)).Color(u.theme.Foreground)
				ui.Text(shortTime(message.CreatedAt)).FontSize(textSize(11)).Muted().Shrink(0)
			})
			u.messageContextPointer(ui.Canvas(), u.messageIDs[message.ID], message)
			u.recordMessageHoverTarget(message, false, card)
		})
		return
	}

	peer := u.state.Peer(conversation.PeerID)
	canStart := conversation.Kind == "direct" && peer.ID != "" && u.chatReadOnlyReason(conversation) == "" &&
		remoteDesktopUnavailable(u.state, peer) == ""
	if canStart && record.RequestedHelp && !peer.RemoteDesktopAssistSupported {
		canStart = false
	}
	hint := remoteDesktopRecordLabel(record)
	if canStart {
		if record.RequestedHelp {
			hint = i18n.T("点击再次请求远程协助")
		} else {
			hint = i18n.T("点击发起远程桌面")
		}
	}

	background := u.palette.incoming
	hoverBg := u.palette.hover
	if own {
		background = u.palette.own
		hoverBg = u.palette.own.Mix(u.theme.Foreground, 0.05)
	}
	textMaxW := max(float32(80), maxWidth-56)

	u.drawRecordBubbleRow(conversation, message, own, incomingPeer, maxWidth, func() {
		bubble := ui.Row().MaxWidth(maxWidth).PadSides(9, 14, 9, 14).Radius(radiusBubble).Gap(8).Items(ui.Center).
			Background(background).Border(1, u.palette.bubbleBorder)
		if canStart {
			bubble = bubble.Hover(ui.Look{}.Background(hoverBg)).
				Focus(ui.Look{}.Ring(1.5, u.theme.Ring)).
				HitWith(u.messageIDs[message.ID], remoteDesktopRecordLabel(record), gfx.HitOptions{
					Role:   gfx.RoleButton,
					Cursor: gfx.PointerCursorHand,
					Hint:   hint,
				}).
				Tooltip(hint)
		} else {
			bubble = bubble.HitWith(u.messageIDs[message.ID], remoteDesktopRecordLabel(record), gfx.HitOptions{
				Role:      gfx.RoleGroup,
				SkipFocus: true,
			})
		}
		bubble.Children(func() {
			if u.messageOnRight(own) {
				ui.Wrap(remoteDesktopBubbleText(record)).MaxWidth(textMaxW).FontSize(textSize(u.chatText(13.5))).Color(u.theme.Foreground)
				ui.Icon(remoteDesktopIcon).Size(16, 16).Color(iconColor).Shrink(0)
			} else {
				ui.Icon(remoteDesktopIcon).Size(16, 16).Color(iconColor).Shrink(0)
				ui.Wrap(remoteDesktopBubbleText(record)).MaxWidth(textMaxW).FontSize(textSize(u.chatText(13.5))).Color(u.theme.Foreground)
			}
		})
		u.messageContextPointer(ui.Canvas(), u.messageIDs[message.ID], message)
		u.recordMessageHoverTarget(message, own, bubble)
		if canStart && bubble.Clicked() {
			if record.RequestedHelp {
				u.submit(domain.Command{Kind: domain.RequestRemoteAssistance, PeerID: peer.ID})
			} else {
				u.submit(domain.Command{Kind: domain.StartRemoteDesktop, PeerID: peer.ID})
			}
		}
	})
}

func (u *UI) drawPrintDetail(job domain.PrintJob) {
	ui.Part("print-record-detail")
	ui.Scroll().Fill().Scrollbars().Gap(16).Children(func() {
		ui.Row().Gap(12).Items(ui.Center).Children(func() {
			ui.Icon(panelPrintIcon).Size(36, 36).Color(u.theme.Primary)
			ui.Wrap(job.FileName).Grow(1).FontSize(textSize(17)).Weight(gfx.WeightSemibold)
		})
		ui.Divider()
		status, _ := printJobPresentation(job)
		u.fileInfoRow(i18n.T("打印状态"), status)
		u.fileInfoRow(i18n.T("打印机"), job.PrinterName)
		u.fileInfoRow(i18n.T("打印设置"), printOptionSummary(job.Options))
		if job.CancelError != "" {
			ui.Wrap(i18n.T(job.CancelError)).Color(u.theme.Danger)
		}
		if job.Status == domain.PrintStatusCancelled && job.Error != "" {
			ui.Wrap(i18n.T(job.Error)).FontSize(textSize(13)).Muted()
		} else if job.Error != "" {
			ui.Wrap(job.Error).FontSize(textSize(13)).Color(u.palette.danger)
		}
		ui.Wrap(i18n.T("这是历史打印记录。打印任务的最新状态可在打印共享中查看。")).FontSize(textSize(12)).Muted()
	})
}
