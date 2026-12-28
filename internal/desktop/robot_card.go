package desktop

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func (u *UI) drawRobotMessage(conversation domain.Conversation, message domain.Message, own bool, maxWidth float32) {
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
				name := u.messageSenderName(conversation, message)
				u.chatPeerAvatar(u.messageAvatarIDs[message.ID], peer.ID, name, peer.Avatar, 32)
			}
		}
		ui.Column().MaxWidth(maxWidth).Gap(4).Items(align).Children(func() {
			u.drawMessageHeader(conversation, message, own, maxWidth)
			switch message.Kind {
			case domain.MessageKindRobotMarkdown:
				u.drawRobotMarkdownCard(message, own, maxWidth)
			case domain.MessageKindRobotCard:
				u.drawRobotActionCard(message, own, maxWidth)
			case domain.MessageKindRobotLink:
				u.drawRobotLinkCard(message, own, maxWidth)
			default:
				u.drawRobotTextBubble(conversation, message, own, maxWidth)
			}
			u.drawMessageReactions(conversation, message, own, maxWidth)
		})
		if right {
			u.ownMessageAvatar()
		}
	})
}

func (u *UI) robotNoticeText(r *domain.RobotMessage) string {
	if r == nil {
		return i18n.T("此消息由机器人发出")
	}
	name := strings.TrimSpace(r.RobotName)
	if name == "" {
		return i18n.T("此消息由机器人发出")
	}
	return i18n.T("此消息由机器人「") + name + i18n.T("」发出")
}

func (u *UI) drawRobotSourceBanner(r *domain.RobotMessage, inCard bool) {
	accent := robotHexColor(r.AvatarColor, u.theme.Primary)
	icon := robotAvatarIcon(r.AvatarIcon)
	if inCard {
		ui.Row().FillWidth().PadSides(5, 12, 5, 12).Gap(6).Items(ui.Center).
			Background(u.palette.incoming).Children(func() {
			ui.Row().Size(16, 16).Radius(4).Background(accent).Center().Shrink(0).Children(func() {
				ui.Icon(icon).Size(10.5, 10.5).Color(ui.RGB(255, 255, 255))
			})
			ui.Text(u.robotNoticeText(r)).FontSize(textSize(11)).Weight(gfx.WeightMedium).Muted().Ellipsis()
		})
		ui.Row().FillWidth().Height(1).Background(u.palette.border)
		return
	}
	ui.Row().PadSides(3, 8, 3, 6).Radius(6).Gap(5).Items(ui.Center).
		Background(u.palette.incoming).Border(1, u.palette.border).Children(func() {
		ui.Row().Size(15, 15).Radius(4).Background(accent).Center().Shrink(0).Children(func() {
			ui.Icon(icon).Size(10, 10).Color(ui.RGB(255, 255, 255))
		})
		ui.Text(u.robotNoticeText(r)).FontSize(textSize(10.5)).Weight(gfx.WeightMedium).Muted().Ellipsis()
	})
}

func (u *UI) drawRobotMentionTags(r *domain.RobotMessage) {
	if r == nil || len(r.MentionLabels) == 0 {
		return
	}
	ui.Flow().Gap(4).Items(ui.Center).Children(func() {
		for _, lbl := range r.MentionLabels {
			if strings.TrimSpace(lbl) == "" {
				continue
			}
			ui.Row().PadSides(1, 6, 1, 6).Radius(4).Background(u.palette.selected).Children(func() {
				ui.Text(lbl).FontSize(textSize(10.5)).Weight(gfx.WeightSemibold).Color(u.palette.selectedText)
			})
		}
	})
}

func (u *UI) drawRobotTextBubble(conversation domain.Conversation, message domain.Message, own bool, maxWidth float32) {
	background := u.palette.incoming
	if own {
		background = u.palette.own
	}
	bubble := ui.Column().MaxWidth(maxWidth).PadSides(8, 12, 9, 12).Radius(radiusBubble).
		HitWith(u.messageIDs[message.ID], i18n.T("聊天消息"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true}).
		Background(background).Border(1, u.palette.bubbleBorder).Gap(6).Children(func() {
		u.drawRobotSourceBanner(message.Robot, false)
		if message.Quote != nil {
			u.drawMessageQuote(conversation, message, own, maxWidth)
		}
		if len(message.Robot.MentionLabels) > 0 {
			u.drawRobotMentionTags(message.Robot)
		}
		if message.Text != "" {
			u.messageParagraph(message, 60, u.chatText(14), u.chatText(21))
		}
	})
	u.messageContextPointer(ui.Canvas(), u.messageIDs[message.ID], message)
	u.recordMessageHoverTarget(message, own, bubble)
}

func (u *UI) drawRobotMarkdownCard(message domain.Message, own bool, maxWidth float32) {
	r := message.Robot
	if r == nil || r.Markdown == nil {
		u.drawRobotTextBubble(u.state.Conversation(message.ConversationID), message, own, maxWidth)
		return
	}
	cardWidth := min(float32(420), maxWidth)
	card := ui.Column().Width(cardWidth).Radius(radiusBubble).Clip().
		HitWith(u.messageIDs[message.ID], i18n.T("机器人 Markdown 消息"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true}).
		Background(u.palette.fileCard).Border(1, u.palette.fileBorder).Children(func() {
		u.drawRobotSourceBanner(r, true)
		title := strings.TrimSpace(r.Markdown.Title)
		if title == "" {
			title = strings.TrimSpace(message.Text)
		}
		if title != "" || len(r.MentionLabels) > 0 {
			ui.Column().FillWidth().PadSides(8, 12, 8, 12).Gap(4).Children(func() {
				if title != "" {
					ui.Text(title).FontSize(textSize(13.5)).Weight(gfx.WeightSemibold).MaxLines(2)
				}
				u.drawRobotMentionTags(r)
			})
			ui.Row().FillWidth().Height(1).Background(u.palette.border)
		}
		body := r.Markdown.Text
		if strings.TrimSpace(body) == "" {
			body = message.Text
		}
		ui.Column().FillWidth().PadSides(10, 12, 11, 12).Children(func() {
			u.drawRobotMarkdown("md:"+message.ID, body, cardWidth)
		})
	})
	u.messageContextPointer(ui.Canvas(), u.messageIDs[message.ID], message)
	u.recordMessageHoverTarget(message, own, card)
}

func (u *UI) drawRobotActionCard(message domain.Message, own bool, maxWidth float32) {
	r := message.Robot
	if r == nil || r.Card == nil {
		u.drawRobotTextBubble(u.state.Conversation(message.ConversationID), message, own, maxWidth)
		return
	}
	card := r.Card
	cardWidth := min(float32(400), maxWidth)
	themeColor := robotCardThemeColor(card.HeaderTheme, u.theme.Primary)

	cardBox := ui.Column().Width(cardWidth).Radius(radiusBubble).Clip().
		HitWith(u.messageIDs[message.ID], i18n.T("机器人通知卡片"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true}).
		Background(u.palette.fileCard).Border(1, u.palette.fileBorder).Children(func() {
		// Top status theme stripe
		ui.Row().FillWidth().Height(3.5).Background(themeColor)
		// Unified robot source banner
		u.drawRobotSourceBanner(r, true)
		// Card title row + mention badges
		title := strings.TrimSpace(card.Title)
		if title == "" {
			title = strings.TrimSpace(message.Text)
		}
		ui.Column().FillWidth().PadSides(9, 12, 9, 12).Gap(5).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(7).Children(func() {
				ui.Row().Size(8, 8).Radius(4).Background(themeColor).Shrink(0)
				ui.Text(title).FontSize(textSize(13.5)).Weight(gfx.WeightSemibold).MaxLines(2).Grow(1)
			})
			u.drawRobotMentionTags(r)
		})
		ui.Row().FillWidth().Height(1).Background(u.palette.border)

		// Body (Markdown) + optional 2-column KV fields grid
		ui.Column().FillWidth().PadSides(10, 12, 10, 12).Gap(10).Children(func() {
			if strings.TrimSpace(card.Text) != "" {
				u.drawRobotMarkdown("card:"+message.ID, card.Text, cardWidth)
			}
			if len(card.Fields) > 0 {
				ui.Divider()
				minCell := max(float32(140), (cardWidth-36)/2)
				ui.Grid(minCell).FillWidth().Gap(8).Children(func() {
					for _, f := range card.Fields {
						ui.Column().PadSides(6, 8, 6, 8).Radius(6).Gap(2).
							Background(u.palette.incoming).Children(func() {
							if f.Label != "" {
								ui.Text(f.Label).FontSize(textSize(10.5)).Muted().Ellipsis()
							}
							ui.Text(f.Value).FontSize(textSize(12)).Weight(gfx.WeightMedium).MaxLines(2)
						})
					}
				})
			}
		})

		// Action buttons footer
		if len(card.Buttons) > 0 {
			ui.Row().FillWidth().Height(1).Background(u.palette.border)
			vertical := card.BtnOrientation == "0"
			container := ui.Column().FillWidth().PadSides(8, 10, 8, 10).Background(u.palette.incoming)
			container.Children(func() {
				if vertical {
					ui.Column().FillWidth().Gap(6).Children(func() {
						for bi, btn := range card.Buttons {
							u.drawRobotCardActionButton(message, bi, btn, true)
						}
					})
				} else {
					ui.Flow().FillWidth().Gap(8).Children(func() {
						for bi, btn := range card.Buttons {
							u.drawRobotCardActionButton(message, bi, btn, false)
						}
					})
				}
			})
		}
	})
	u.messageContextPointer(ui.Canvas(), u.messageIDs[message.ID], message)
	u.recordMessageHoverTarget(message, own, cardBox)
}

func (u *UI) drawRobotCardActionButton(message domain.Message, idx int, btn domain.RobotCardButton, fullWidth bool) {
	ui.Key(strconv.Itoa(idx))
	ui.Part("card-btn")
	bg := u.palette.fileCard
	fg := u.theme.Foreground
	borderColor := u.palette.border
	hoverBg := u.palette.hover
	switch domain.NormalizeRobotCardButtonStyle(btn.Style) {
	case "primary":
		bg = u.theme.Primary
		fg = u.theme.PrimaryForeground
		borderColor = u.theme.Primary
		hoverBg = bg.Mix(fg, 0.12)
	case "danger":
		bg = u.palette.danger.WithAlpha(0.10)
		fg = u.palette.danger
		borderColor = u.palette.danger.WithAlpha(0.35)
		hoverBg = u.palette.danger.WithAlpha(0.18)
	}
	var id gfx.ID
	if ids, ok := u.robotCardBtnIDs[message.ID]; ok && idx >= 0 && idx < len(ids) {
		id = ids[idx]
	}
	box := ui.Row().Height(30).PadSides(0, 11, 0, 11).Radius(6).Gap(5).
		Items(ui.Center).Justify(ui.Center).
		Background(bg).Border(1, borderColor).
		Hover(ui.Look{}.Background(hoverBg)).
		Focus(ui.Look{}.Ring(1.5, u.theme.Ring)).
		HitWith(id, btn.Title, gfx.HitOptions{
			Role:   gfx.RoleButton,
			Cursor: gfx.PointerCursorHand,
			Hint:   i18n.T("在浏览器中打开"),
		})
	if fullWidth {
		box.FillWidth()
	} else {
		box.MinWidth(96)
	}
	box.Children(func() {
		ui.Text(btn.Title).FontSize(textSize(12)).Weight(gfx.WeightMedium).Color(fg).Ellipsis()
		ui.Icon(ExternalLink).Size(11.5, 11.5).Color(fg.WithAlpha(0.8)).Shrink(0)
	})
	if !id.IsZero() {
		u.messageContextPointer(ui.Canvas(), id, message)
	}
	if box.Clicked() {
		u.openRobotExternalURL(ui.Canvas(), btn.ActionURL)
	}
}

func (u *UI) drawRobotLinkCard(message domain.Message, own bool, maxWidth float32) {
	r := message.Robot
	if r == nil || r.Link == nil {
		u.drawRobotTextBubble(u.state.Conversation(message.ConversationID), message, own, maxWidth)
		return
	}
	link := r.Link
	cardWidth := min(float32(348), maxWidth)
	openID := u.robotLinkIDs[message.ID]

	cardBox := ui.Column().Width(cardWidth).Radius(radiusBubble).Clip().
		HitWith(u.messageIDs[message.ID], i18n.T("机器人链接卡片"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true}).
		Background(u.palette.fileCard).Border(1, u.palette.fileBorder).Children(func() {
		u.drawRobotSourceBanner(r, true)
		title := strings.TrimSpace(link.Title)
		if title == "" {
			title = strings.TrimSpace(message.Text)
		}
		row := ui.Row().FillWidth().PadSides(10, 12, 11, 12).Gap(11).Items(ui.Start).
			Hover(ui.Look{}.Background(u.palette.hover)).
			Focus(ui.Look{}.Ring(1.5, u.theme.Ring)).
			HitWith(openID, title, gfx.HitOptions{
				Role:   gfx.RoleButton,
				Cursor: gfx.PointerCursorHand,
				Hint:   i18n.T("在浏览器中打开"),
			}).Children(func() {
			ui.Column().Grow(1).MinWidth(0).Gap(5).Children(func() {
				ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
					ui.Text(title).FontSize(textSize(13)).Weight(gfx.WeightSemibold).MaxLines(2).Grow(1)
					ui.Icon(ExternalLink).Size(12, 12).Color(u.palette.secondaryText).Shrink(0)
				})
				if strings.TrimSpace(link.Text) != "" {
					ui.Wrap(normalizeDisplayLineBreaks(link.Text)).FontSize(textSize(11.5)).LineHeight(textSize(17)).Muted().MaxLines(2)
				}
				u.drawRobotMentionTags(r)
			})
			u.drawRobotLinkThumb(link.PicURL)
		})
		u.messageContextPointer(ui.Canvas(), openID, message)
		if row.Clicked() {
			u.openRobotExternalURL(ui.Canvas(), link.MessageURL)
		}
	})
	u.messageContextPointer(ui.Canvas(), u.messageIDs[message.ID], message)
	u.recordMessageHoverTarget(message, own, cardBox)
}

func (u *UI) drawRobotLinkThumb(picURL string) {
	if strings.TrimSpace(picURL) != "" {
		bitmap, status := u.robotImages.Request(picURL)
		if status == robotImageReady && bitmapReady(bitmap) {
			ui.Stack().Size(56, 56).Radius(8).Clip().Shrink(0).
				Background(u.palette.incoming).Border(1, u.palette.border).Children(func() {
				ui.Image(bitmap).Fill()
			})
			return
		}
	}
	ui.Row().Size(56, 56).Radius(8).Shrink(0).Center().
		Background(u.palette.incoming).Border(1, u.palette.border).Children(func() {
		ui.Icon(Link).Size(20, 20).Color(u.palette.secondaryText)
	})
}
