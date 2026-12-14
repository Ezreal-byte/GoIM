package desktop

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
)

func remarkUsername(peer domain.Peer) string {
	if peer.Remark != "" {
		return peer.Name
	}
	return ""
}

func (u *UI) peerNameLine(name, username string, size float32) {
	u.peerNameLineColor(name, username, size, u.theme.Foreground)
}

func (u *UI) peerNameLineColor(name, username string, size float32, color ui.Color) {
	if username == "" {
		ui.Text(name).Color(color).FontSize(textSize(size)).Weight(gfx.WeightSemibold).Ellipsis()
		return
	}
	ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
		ui.Text(name).Color(color).FontSize(textSize(size)).Weight(gfx.WeightSemibold).Ellipsis()
		ui.Text(username).FontSize(textSize(max(10, size-2))).Muted().MaxWidth(140).Ellipsis()
	})
}

func (u *UI) openContactRemark(peerID string) {
	peer := u.state.Peer(peerID)
	if peer.ID == "" || peer.ID == u.state.Self.ID {
		return
	}
	u.closeShellMenu()
	u.closeChatPickers()
	u.organize = organizeState{open: true, peerID: peerID, mode: domain.SetContactRemark}
	u.organize.field.SetText(peer.Remark)
}
