package desktop

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
	"goim/internal/i18n"
)

// Video follows the image-message layout: the preview itself is the target,
// with transfer actions and the timestamp below it, without a file card.
func (u *UI) drawVideoMessage(conversation domain.Conversation, message domain.Message, file domain.File, own bool, maxWidth float32) {
	path := u.fileLocalPath[file.ID]
	key := "message/" + message.ID
	w, h := 320, 180
	if p := u.videoPreviews.find(key, path); p != nil {
		if pw, ph := p.Size(); pw > 0 && ph > 0 {
			w, h = pw, ph
		}
	}
	width, height := chatImageThumbnail(gfx.Bitmap{Width: w, Height: h}, maxWidth)
	justify, align := ui.Start, ui.Start
	if own {
		justify, align = ui.End, ui.End
	}
	ui.Row().FillWidth().Justify(justify).Items(ui.Start).Gap(10).Children(func() {
		if !own {
			peer := u.state.Peer(message.SenderID)
			u.chatPeerAvatar(u.messageAvatarIDs[message.ID], peer.ID, u.messageSenderName(conversation, message), peer.Avatar, 34)
		}
		ui.Column().Gap(4).Items(align).Children(func() {
			if !own && conversation.Kind == "group" {
				ui.Text(u.messageSenderName(conversation, message)).FontSize(textSize(11.5)).Muted().Ellipsis()
			}
			preview := ui.Stack().Size(width, height).Radius(radiusControl).Clip().
				HitWith(u.fileButtonIDs[file.ID], i18n.T("播放视频")+" · "+displayFileName(file, message), gfx.HitOptions{Role: gfx.RoleButton}).Tooltip(file.Name).
				Children(func() { u.drawVideoPreview(u.fileButtonIDs[file.ID], key, path, width, height) })
			u.messageContextPointer(ui.Canvas(), u.fileButtonIDs[file.ID], message)
			if preview.Clicked() {
				if path != "" {
					u.openImageViewer(file.ID)
				} else {
					u.openFileDetail(file.ID, "chat")
				}
			}
			if shared, ok := sharedPreparingTransfer(u.transfersFor[file.ID]); ok {
				ui.Column().Width(width).Gap(4).Children(func() {
					ui.Progress(transferFraction(shared)).Height(5)
					ui.Text(preparingProgressLabel(shared)).FontSize(textSize(11.5)).Muted().MaxLines(2)
				})
			} else {
				for _, transfer := range u.transfersFor[file.ID] {
					if !transferNeedsAttention(transfer) {
						continue
					}
					ui.Column().Width(width).Gap(4).Children(func() {
						if transfer.Status == "preparing" || transfer.Status == "transferring" || transfer.Status == "verifying" {
							ui.Progress(transferFraction(transfer)).Height(5)
						}
						ui.Text(u.transferProgressLabel(transfer)).FontSize(textSize(11.5)).Muted().MaxLines(2)
						if own {
							u.drawDirectSend(transfer, file)
						}
						if !own && !transfer.Revoked && transfer.Direction == "receive" && (transfer.Status == "offered" || transfer.Status == "waiting") {
							if namedButton(u.fileAcceptIDs[transfer.ID], i18n.T("接收文件")).Small().Clicked() {
								u.submit(domain.Command{Kind: domain.AcceptTransfer, TransferID: transfer.ID})
							}
						}
					})
				}
			}
			u.messageTime(message, own)
		})
		if own {
			u.ownMessageAvatar()
		}
	})
}
