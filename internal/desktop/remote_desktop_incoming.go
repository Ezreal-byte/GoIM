package desktop

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/i18n"
)

func (v *remoteDesktopView) incomingConfig() app.Config {
	return v.notificationConfig(i18n.T("远程协助请求"), "GoIM.IncomingRemoteDesktop", v.paintIncoming)
}

func (v *remoteDesktopView) notificationConfig(title, class string, paint func(*gfx.Canvas, gfx.Size)) app.Config {
	width, height := invitationSize(v.theme)
	return app.Config{
		Title: title + " · GoIM", Class: class, Icon: windowIcon(),
		Width: width, Height: height, MinWidth: width, MinHeight: height,
		WindowMode: app.WindowNotification, Tree: &v.tree, Invalidator: &v.wake,
		ClearColor: colorToApp(v.theme.Background),
		OnPointer:  v.page.Pointer, OnKey: v.page.Key, Paint: paint,
		OnWake: func() {
			if v.avatarShell != nil {
				v.avatarShell.applyMediaResults()
			}
		},
	}
}

func (v *remoteDesktopView) paintIncoming(canvas *gfx.Canvas, size gfx.Size) {
	status := i18n.T("请求控制你的电脑")
	accept := i18n.T("允许控制")
	if !v.session.Host {
		status = i18n.T("请求你协助控制 TA 的电脑")
		accept = i18n.T("同意协助")
	}
	v.paintNotification(canvas, size, status, "", func() {
		reject := i18n.T("拒绝")
		if invitationAction(v.stopID, reject, ui.RGB(211, 55, 65)).Tooltip(reject).
			Children(func() {
				ui.Icon(X).Size(22, 22).Color(ui.RGB(255, 255, 255))
			}).Clicked() {
			ui.
				After(v.stop)
		}
		if invitationAction(v.acceptID, accept, ui.RGB(20, 144, 83)).Tooltip(accept).
			Disabled(v.decisionSent).Children(func() {
			ui.Icon(Check).Size(22, 22).Color(ui.RGB(255, 255, 255))
		}).Clicked() && !v.decisionSent && v.accept != nil {
			v.decisionSent = true
			ui.
				After(v.accept)
		}
	})
}

func (v *remoteDesktopView) paintNotification(canvas *gfx.Canvas, size gfx.Size, status, detail string, actions func()) {
	bounds := ui.Rect{Width: size.Width, Height: size.Height}
	canvas.RoundedBorder(bounds, app.PanelCornerRadius(), 1, v.theme.Border, v.theme.Background)
	v.page.Draw(canvas, bounds, func() {
		canvas.Block(bounds)
		ui.Row().Fill().Pad(16).Gap(12).Items(ui.Center).MovesWindow().Children(func() {
			if v.avatarShell != nil {
				v.avatarShell.avatarWithPresence(v.peerName, v.peerAvatar, 48, false, false, v.theme.Background)
			}
			ui.Column().Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(v.peerName).FillWidth().Weight(gfx.WeightSemibold).FontSize(textSize(16)).Ellipsis()
				ui.Paragraph(status, 2).FillWidth().Muted().FontSize(textSize(13))
				if detail != "" {
					ui.Text(detail).FillWidth().Muted().FontSize(textSize(12)).Ellipsis()
				}
			})
			actions()
		})
	})
}
