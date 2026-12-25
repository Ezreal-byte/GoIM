package desktop

import (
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

func voiceRecordLabel(m domain.Message) string {
	detail := strings.TrimPrefix(m.Text, "语音通话 · ")
	detail = strings.TrimPrefix(detail, "视频通话 · ")
	if m.Voice == nil {
		if strings.HasPrefix(m.Text, "视频通话 · ") {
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

func (u *UI) drawVoiceRecord(message domain.Message) {
	color := u.palette.secondaryText
	icon := u.iconPhone
	if message.Voice != nil && message.Voice.Video {
		icon = videoCallIcon
	}
	if message.Voice != nil && message.Voice.Connected {
		color = u.palette.success
	} else if strings.Contains(message.Text, "拒绝") || strings.Contains(message.Text, "无人接听") {
		if message.Voice != nil && message.Voice.Video {
			icon = videoCallOffIcon
		} else {
			icon = u.iconPhoneOff
		}
	}
	ui.Row().FillWidth().Justify(ui.Center).Children(func() {
		card := ui.Row().MaxWidthPercent(90).PadSides(8, 13, 8, 13).Radius(radiusCard).Gap(9).Items(ui.Center).
			HitWith(u.messageIDs[message.ID], i18n.T("查看通话记录"), gfx.HitOptions{Role: gfx.RoleButton}).
			Background(u.palette.fileCard).Border(1, u.palette.fileBorder).
			Hover(ui.Look{}.Background(u.palette.hover)).Children(func() {
			ui.Icon(icon).Size(16, 16).Color(color)
			ui.Wrap(voiceRecordLabel(message)).FontSize(textSize(12.5)).Color(color)
			ui.Text(shortTime(message.CreatedAt)).FontSize(textSize(11)).Muted()
			ui.Icon(u.iconChevronRight).Size(13, 13).Color(u.palette.secondaryText)
		})
		if card.Clicked() {
			u.closeDrawer()
			u.activeVoiceRecord = message
			u.drawer = "files"
		}
	})
}

func (u *UI) drawVoiceRecordDetail(message domain.Message) {
	ui.Part("call-record-detail")
	ui.Scroll().Fill().Scrollbars().Gap(16).Children(func() {
		ui.Row().Gap(12).Items(ui.Center).Children(func() {
			ui.Icon(u.iconPhone).Size(32, 32).Color(u.theme.Primary)
			ui.Text(i18n.T("语音通话")).FontSize(textSize(17)).Weight(gfx.WeightSemibold)
		})
		ui.Divider()
		u.fileInfoRow(i18n.T("所在会话"), u.conversationTitle(u.state.Conversation(message.ConversationID)))
		u.fileInfoRow(i18n.T("记录时间"), longDate(message.CreatedAt))
		u.fileInfoRow(i18n.T("通话结果"), strings.TrimPrefix(message.Text, "语音通话 · "))
		direction := i18n.T("旧记录未保存通话方向")
		if message.Voice != nil {
			direction = i18n.T("呼出通话")
			if message.Voice.Direction == domain.VoiceCallIncoming {
				direction = i18n.T("呼入通话")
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

func (u *UI) drawRemoteDesktopRecord(message domain.Message) {
	record := *message.RemoteDesktop
	color := u.palette.secondaryText
	if record.Connected {
		color = u.palette.success
	}
	ui.Row().FillWidth().Justify(ui.Center).Children(func() {
		ui.Row().MaxWidthPercent(90).PadSides(8, 13, 8, 13).Radius(radiusCard).Gap(9).Items(ui.Center).
			Background(u.palette.fileCard).Border(1, u.palette.fileBorder).Children(func() {
			ui.Icon(remoteDesktopIcon).Size(16, 16).Color(color)
			ui.Wrap(remoteDesktopRecordLabel(record)).FontSize(textSize(12.5)).Color(color)
			ui.Text(shortTime(message.CreatedAt)).FontSize(textSize(11)).Muted()
		})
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
