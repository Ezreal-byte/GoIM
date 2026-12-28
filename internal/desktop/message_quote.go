package desktop

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type quotePresentation struct {
	sender   string
	summary  string
	hitLabel string
	exists   bool
}

type composerQuotePresentation struct {
	targetID string
	label    string
}

func (u *UI) setReplyTarget(conversationID, messageID string) {
	if conversationID == "" || messageID == "" {
		return
	}
	if u.replyTargets == nil {
		u.replyTargets = make(map[string]string)
	}
	u.replyTargets[conversationID] = messageID
	if conversationID == u.selected {
		u.refreshComposerQuote()
	}
}

func (u *UI) clearReplyTarget(conversationID string) {
	if conversationID == "" {
		return
	}
	delete(u.replyTargets, conversationID)
	if conversationID == u.selected {
		u.composerQuote = composerQuotePresentation{}
	}
}

func (u *UI) hasActiveQuote(conversationID string) bool {
	return conversationID != "" && u.selected == conversationID && u.composerQuote.targetID != ""
}

func (u *UI) composerQuoteBarHeight() float32 {
	return u.textExtent(chatComposerQuoteHeight, 12)
}

func (u *UI) refreshMessageQuotes() {
	if u.messageQuotes == nil {
		u.messageQuotes = make(map[string]quotePresentation)
	} else {
		clear(u.messageQuotes)
	}
	if u.selected == "" {
		u.composerQuote = composerQuotePresentation{}
		return
	}
	conv := u.state.Conversation(u.selected)
	convMsgs := make(map[string]domain.Message, len(u.messages))
	for _, m := range u.state.Messages {
		if m.ConversationID == u.selected {
			convMsgs[m.ID] = m
		}
	}
	for _, m := range u.messages {
		if m.Quote == nil || m.Recalled {
			continue
		}
		sender, summary, exists := u.resolveQuoteDisplay(conv, convMsgs, m.Quote)
		u.messageQuotes[m.ID] = quotePresentation{
			sender:   sender,
			summary:  summary,
			hitLabel: fmt.Sprintf(i18n.T("%s：%s"), sender, summary),
			exists:   exists,
		}
	}
	u.refreshComposerQuoteFrom(conv, convMsgs)
}

func (u *UI) refreshComposerQuote() {
	if u.selected == "" {
		u.composerQuote = composerQuotePresentation{}
		return
	}
	conv := u.state.Conversation(u.selected)
	convMsgs := make(map[string]domain.Message, len(u.messages))
	for _, m := range u.messages {
		convMsgs[m.ID] = m
	}
	u.refreshComposerQuoteFrom(conv, convMsgs)
}

func (u *UI) refreshComposerQuoteFrom(conv domain.Conversation, convMsgs map[string]domain.Message) {
	targetID := u.replyTargets[u.selected]
	if targetID == "" {
		u.composerQuote = composerQuotePresentation{}
		return
	}
	target, ok := convMsgs[targetID]
	if !ok || target.Deleted || target.Recalled || target.Kind == "system" {
		delete(u.replyTargets, u.selected)
		u.composerQuote = composerQuotePresentation{}
		return
	}
	sender := u.authoritativeQuoteSender(conv, target)
	summary := u.quoteMessageSummary(target)
	label := fmt.Sprintf(i18n.T("回复 %s：%s"), sender, summary)
	if u.state.QuoteUnsupportedReason(conv) != "" {
		label = fmt.Sprintf(i18n.T("回复 %s：%s（对方将以文本引用查看）"), sender, summary)
	}
	u.composerQuote = composerQuotePresentation{
		targetID: target.ID,
		label:    label,
	}
}

func (u *UI) authoritativeQuoteSender(conversation domain.Conversation, orig domain.Message) string {
	if orig.SenderID == u.state.Self.ID {
		return i18n.T("我")
	}
	if peer, ok := u.state.LookupPeer(orig.SenderID); ok && peer.Remark != "" {
		return peer.Remark
	}
	if conversation.Kind == "group" {
		if nick := strings.TrimSpace(orig.Nickname); nick != "" {
			return nick
		}
		for _, nickname := range u.state.GroupNicknames {
			if nickname.GroupID == conversation.GroupID && nickname.PeerID == orig.SenderID && strings.TrimSpace(nickname.Name) != "" {
				return strings.TrimSpace(nickname.Name)
			}
		}
	}
	if peer, ok := u.state.LookupPeer(orig.SenderID); ok && peer.DisplayName() != "" {
		return peer.DisplayName()
	}
	return i18n.T("未知联系人")
}

func (u *UI) quoteSenderLabel(conversation domain.Conversation, senderID, fallbackName string) string {
	if senderID != "" {
		if senderID == u.state.Self.ID {
			return i18n.T("我")
		}
		if peer, ok := u.state.LookupPeer(senderID); ok && peer.Remark != "" {
			return peer.Remark
		}
		if conversation.Kind == "group" {
			for _, nickname := range u.state.GroupNicknames {
				if nickname.GroupID == conversation.GroupID && nickname.PeerID == senderID && strings.TrimSpace(nickname.Name) != "" {
					return strings.TrimSpace(nickname.Name)
				}
			}
		}
		if peer, ok := u.state.LookupPeer(senderID); ok && peer.DisplayName() != "" {
			return peer.DisplayName()
		}
	}
	if strings.TrimSpace(fallbackName) != "" {
		return strings.TrimSpace(fallbackName)
	}
	return i18n.T("未知联系人")
}

func (u *UI) quoteMessageSummary(m domain.Message) string {
	if m.Recalled {
		return i18n.T("此消息已撤回")
	}
	if m.IsRobot() {
		return compactSingleLine(m.RobotPreview())
	}
	switch m.Kind {
	case "image":
		f := u.state.File(m.FileID)
		caption := compactSingleLine(m.Text)
		if caption != "" && caption != "[图片]" && caption != f.Name {
			return i18n.T("[图片]") + " " + caption
		}
		return i18n.T("[图片]")
	case "file":
		f := u.state.File(m.FileID)
		isFolder := f.Folder
		name := f.Name
		if name == "" {
			raw := m.Text
			if trimmed, ok := strings.CutPrefix(raw, "[文件夹] "); ok {
				name, isFolder = trimmed, true
			} else if trimmed, ok := strings.CutPrefix(raw, "[文件] "); ok {
				name = trimmed
			} else {
				name = raw
			}
		}
		tag := i18n.T("[文件]")
		if isFolder {
			tag = i18n.T("[文件夹]")
		}
		if name = compactSingleLine(name); name != "" {
			return tag + " " + name
		}
		return tag
	case "print":
		name := u.state.PrintJob(m.PrintJobID).FileName
		if name == "" {
			name = strings.TrimPrefix(m.Text, "打印 ")
		}
		if name = compactSingleLine(name); name != "" {
			return i18n.T("[打印]") + " " + name
		}
		return i18n.T("[打印]")
	default:
		if text := compactSingleLine(m.Text); text != "" {
			return text
		}
		return i18n.T("（空消息）")
	}
}

func (u *UI) resolveQuoteDisplay(conversation domain.Conversation, convMsgs map[string]domain.Message, q *domain.MessageQuote) (sender, summary string, exists bool) {
	if q == nil {
		return "", "", false
	}
	if orig, ok := convMsgs[q.MessageID]; ok {
		// Always trust the local original message's sender to prevent spoofing.
		sender = u.authoritativeQuoteSender(conversation, orig)
		if orig.Recalled {
			return sender, i18n.T("此消息已撤回"), !orig.Deleted
		}
		if !orig.Deleted {
			return sender, u.quoteMessageSummary(orig), true
		}
		return sender, formatStoredQuoteText(q), false
	}
	sender = u.quoteSenderLabel(conversation, q.SenderID, q.SenderName)
	return sender, formatStoredQuoteText(q), false
}

func formatStoredQuoteText(q *domain.MessageQuote) string {
	if q == nil {
		return ""
	}
	if text := compactSingleLine(q.Text); text != "" {
		switch {
		case text == "[图片]":
			return i18n.T("[图片]")
		case strings.HasPrefix(text, "[图片] "):
			return i18n.T("[图片]") + " " + strings.TrimPrefix(text, "[图片] ")
		case strings.HasPrefix(text, "[文件夹] "):
			return i18n.T("[文件夹]") + " " + strings.TrimPrefix(text, "[文件夹] ")
		case text == "[文件夹]":
			return i18n.T("[文件夹]")
		case strings.HasPrefix(text, "[文件] "):
			return i18n.T("[文件]") + " " + strings.TrimPrefix(text, "[文件] ")
		case text == "[文件]":
			return i18n.T("[文件]")
		case strings.HasPrefix(text, "[打印] "):
			return i18n.T("[打印]") + " " + strings.TrimPrefix(text, "[打印] ")
		case text == "[打印]":
			return i18n.T("[打印]")
		default:
			return text
		}
	}
	switch q.Kind {
	case "image":
		return i18n.T("[图片]")
	case "file":
		if q.FileName != "" {
			return i18n.T("[文件]") + " " + q.FileName
		}
		return i18n.T("[文件]")
	case "print":
		if q.FileName != "" {
			return i18n.T("[打印]") + " " + q.FileName
		}
		return i18n.T("[打印]")
	default:
		return i18n.T("（空消息）")
	}
}

func compactSingleLine(value string) string {
	var out strings.Builder
	out.Grow(len(value))
	prevSpace := false
	for _, r := range value {
		if unicode.IsSpace(r) {
			if out.Len() > 0 && !prevSpace {
				prevSpace = true
			}
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		if prevSpace {
			out.WriteByte(' ')
			prevSpace = false
		}
		out.WriteRune(r)
	}
	return strings.TrimSpace(out.String())
}

func (u *UI) drawComposerQuoteBar() {
	if u.selected == "" || u.composerQuote.targetID == "" {
		return
	}
	targetID := u.composerQuote.targetID
	label := u.composerQuote.label

	ui.Row().FillWidth().Height(u.composerQuoteBarHeight()).PadSides(2, chatContentInset, 2, chatContentInset).
		Items(ui.Center).Children(func() {
		ui.Row().Fill().PadSides(5, 8, 5, 10).Radius(8).
			Background(u.palette.incoming).Border(1, u.palette.bubbleBorder).
			Items(ui.Center).Gap(8).Children(func() {
			ui.Row().Size(3, 16).Radius(2).Background(u.theme.Primary)
			jump := ui.Row().Grow(1).MinWidth(0).Items(ui.Center).
				HitWith(u.ids.composerQuoteBar, label, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true}).
				Children(func() {
					ui.Text(label).FontSize(textSize(12)).Muted().Grow(1).MinWidth(0).Ellipsis()
				})
			if jump.Clicked() {
				u.locateChatMessage(u.selected, targetID)
			}
			closeButton := ui.Row().Size(22, 22).Radius(6).Center().
				Hover(ui.Look{}.Background(u.palette.hover)).
				HitWith(u.ids.composerQuoteClose, i18n.T("取消引用"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Hint: i18n.T("取消引用")}).
				Children(func() {
					ui.Icon(X).Size(12, 12).Color(u.palette.secondaryText)
				})
			if closeButton.Clicked() {
				u.clearReplyTarget(u.selected)
				u.focusChat = true
			}
		})
	})
}

func (u *UI) drawMessageQuote(conversation domain.Conversation, message domain.Message, own bool, maxWidth float32) {
	if message.Quote == nil {
		return
	}
	view, ok := u.messageQuotes[message.ID]
	if !ok {
		return
	}
	tint := u.palette.incoming.Mix(u.theme.Foreground, 0.05)
	if own {
		tint = u.palette.own.Mix(u.theme.Foreground, 0.06)
	}
	hoverTint := tint.Mix(u.theme.Foreground, 0.05)
	quoteID := u.messageQuoteIDs[message.ID]
	quoteWidth := max(float32(120), maxWidth-26)
	senderSize := textSize(max(float32(11), u.chatText(11.5)))
	summarySize := textSize(max(float32(11.5), u.chatText(12)))

	box := ui.Row().MaxWidth(quoteWidth).PadSides(6, 12, 6, 9).Radius(7).
		Background(tint).Hover(ui.Look{}.Background(hoverTint)).
		Gap(8).Items(ui.Stretch).
		HitWith(quoteID, view.hitLabel, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true}).
		Children(func() {
			ui.Row().Width(3).Radius(2).Background(u.theme.Primary.WithAlpha(0.75))
			ui.Column().MinWidth(0).Gap(2).Children(func() {
				ui.Text(view.sender).FontSize(senderSize).Weight(gfx.WeightMedium).Muted().Ellipsis()
				ui.Text(view.summary).FontSize(summarySize).Muted().MaxLines(2).Ellipsis()
			})
		})
	u.messageContextPointer(ui.Canvas(), quoteID, message)
	if box.Clicked() {
		if view.exists {
			u.locateChatMessage(conversation.ID, message.Quote.MessageID)
		} else {
			u.showToast(i18n.T("原消息已不存在"), "", components.ToastInfo)
		}
	}
}

func (v *historyWindowView) formatHistoryQuote(conversation domain.Conversation, convMsgs map[string]domain.Message, q *domain.MessageQuote) string {
	if q == nil {
		return ""
	}
	sender := ""
	summary := formatStoredQuoteText(q)
	if orig, ok := convMsgs[q.MessageID]; ok {
		if orig.SenderID == v.state.Self.ID {
			sender = i18n.T("我")
		} else {
			if p, exists := v.state.LookupPeer(orig.SenderID); exists && p.Remark != "" {
				sender = p.Remark
			}
			if sender == "" && conversation.Kind == "group" {
				if nick := strings.TrimSpace(orig.Nickname); nick != "" {
					sender = nick
				} else {
					for _, nickname := range v.state.GroupNicknames {
						if nickname.GroupID == conversation.GroupID && nickname.PeerID == orig.SenderID && strings.TrimSpace(nickname.Name) != "" {
							sender = strings.TrimSpace(nickname.Name)
							break
						}
					}
				}
			}
			if sender == "" {
				if p, exists := v.state.LookupPeer(orig.SenderID); exists && p.DisplayName() != "" {
					sender = p.DisplayName()
				}
			}
		}
		if orig.Recalled {
			summary = i18n.T("此消息已撤回")
		}
	}
	if sender == "" && q.SenderID != "" {
		if q.SenderID == v.state.Self.ID {
			sender = i18n.T("我")
		} else {
			if p, exists := v.state.LookupPeer(q.SenderID); exists && p.Remark != "" {
				sender = p.Remark
			}
			if sender == "" && conversation.Kind == "group" {
				for _, nickname := range v.state.GroupNicknames {
					if nickname.GroupID == conversation.GroupID && nickname.PeerID == q.SenderID && strings.TrimSpace(nickname.Name) != "" {
						sender = strings.TrimSpace(nickname.Name)
						break
					}
				}
			}
			if sender == "" {
				if p, exists := v.state.LookupPeer(q.SenderID); exists && p.DisplayName() != "" {
					sender = p.DisplayName()
				}
			}
		}
	}
	if sender == "" {
		sender = strings.TrimSpace(q.SenderName)
	}
	if sender == "" {
		sender = i18n.T("未知成员")
	}
	return fmt.Sprintf(i18n.T("引用 %s：%s"), sender, summary)
}
