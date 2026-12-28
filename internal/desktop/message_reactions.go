package desktop

import (
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type quickReactionMeta struct {
	emoji     string
	assetName string
	label     string
}

var quickReactionMetas = [len(domain.QuickReactionEmojis)]quickReactionMeta{
	{emoji: "👍", assetName: "thumb", label: "点赞"},
	{emoji: "❤️", assetName: "heart", label: "喜欢"},
	{emoji: "😂", assetName: "joy", label: "笑哭"},
	{emoji: "🥳", assetName: "party", label: "庆祝"},
	{emoji: "👏", assetName: "clap", label: "鼓掌"},
	{emoji: "🫡", assetName: "salute", label: "收到"},
}

var emojiValueToAssetName = func() map[string]string {
	m := make(map[string]string, len(emojiChoices)+2)
	for _, c := range emojiChoices {
		m[c.Value] = c.Name
	}
	m["❤"] = "heart"
	return m
}()

func reactionEmojiBitmap(emoji string) (gfx.Bitmap, bool) {
	name := emojiValueToAssetName[domain.NormalizeReactionEmoji(emoji)]
	if name == "" {
		return gfx.Bitmap{}, false
	}
	bm, ok := emojiBitmaps()[name]
	return bm, ok && bitmapReady(bm)
}

func (u *UI) canReactInConversation(conv domain.Conversation) bool {
	if conv.ID == "" || u.chatReadOnlyReason(conv) != "" {
		return false
	}
	if conv.Kind == "direct" {
		peer := u.state.Peer(conv.PeerID)
		return peer.ID != "" && peer.Transport == domain.TransportGoIM && peer.ReactionSupported
	}
	if conv.Kind == "group" {
		group := u.state.Group(conv.GroupID)
		return group.ID != "" && group.Transport == domain.TransportGoIM && !group.Left && !group.Dissolved
	}
	return false
}

func reactionKey(messageID, emoji string) string {
	return messageID + "\x00" + emoji
}

type reactionChip struct {
	id                       gfx.ID
	emoji, label, count, tip string
	mine                     bool
}

// refreshMessageReactions pre-registers hit IDs and precomputes tooltip strings
// outside Paint so rendering reaction chips performs zero dynamic tree allocations.
func (u *UI) refreshMessageReactions() {
	if u.reactionChips == nil {
		u.reactionChips = make(map[string][]reactionChip)
	}
	clear(u.reactionChips)
	clear(u.messageReactionIDs)
	if u.messageReactionIDs == nil {
		u.messageReactionIDs = make(map[string]gfx.ID)
	}
	if u.messageReactionTips == nil {
		u.messageReactionTips = make(map[string]string)
	} else {
		clear(u.messageReactionTips)
	}
	conv := u.state.Conversation(u.selected)
	for _, m := range u.messages {
		if m.Recalled || len(m.Reactions) == 0 {
			continue
		}
		for _, rx := range m.Reactions {
			if rx.Emoji == "" || len(rx.PeerIDs) == 0 {
				continue
			}
			key := reactionKey(m.ID, rx.Emoji)
			u.ensureID(u.messageReactionIDs, u.ids.chat, "message-react:", key)
			tip := u.formatReactionTooltip(conv, rx.PeerIDs)
			if tip == "" {
				tip = rx.Emoji
			}
			u.messageReactionTips[key] = tip
			count := intString(len(rx.PeerIDs))
			u.reactionChips[m.ID] = append(u.reactionChips[m.ID], reactionChip{id: u.messageReactionIDs[key], emoji: rx.Emoji, label: rx.Emoji + " " + count, count: count, tip: tip, mine: slices.Contains(rx.PeerIDs, u.state.Self.ID)})
		}
	}
}

func (u *UI) formatReactionTooltip(conv domain.Conversation, peerIDs []string) string {
	const maxShown = 6
	names := make([]string, 0, min(len(peerIDs), maxShown))
	for i, id := range peerIDs {
		if i >= maxShown {
			break
		}
		if id == u.state.Self.ID {
			names = append(names, i18n.T("我"))
			continue
		}
		name := ""
		if conv.Kind == "group" {
			name = u.groupMemberName(conv.GroupID, id)
		}
		if name == "" {
			name = u.state.Peer(id).DisplayName()
		}
		if name == "" {
			name = i18n.T("成员")
		}
		names = append(names, name)
	}
	sep := "、"
	if i18n.Language() == i18n.English {
		sep = ", "
	}
	joined := strings.Join(names, sep)
	if len(peerIDs) > maxShown {
		if i18n.Language() == i18n.English {
			return joined + " and " + intString(len(peerIDs)-maxShown) + " more"
		}
		return joined + i18n.T(" 等 ") + intString(len(peerIDs)) + i18n.T(" 人")
	}
	return joined
}

func (u *UI) drawMessageReactions(conv domain.Conversation, m domain.Message, own bool, maxWidth float32) {
	if m.Recalled || len(m.Reactions) == 0 {
		return
	}
	canReact := u.canReactInConversation(conv)
	justify := ui.Start
	if u.messageOnRight(own) {
		justify = ui.End
	}
	ui.Flow().MaxWidth(maxWidth).Gap(5).Items(ui.Center).Justify(justify).Children(func() {
		for _, rx := range u.reactionChips[m.ID] {
			id, mine, tip := rx.id, rx.mine, rx.tip
			bg := u.palette.fileCard
			border := u.palette.border
			fg := u.palette.secondaryText
			if mine {
				bg = u.theme.Primary.WithAlpha(0.14)
				border = u.theme.Primary.WithAlpha(0.45)
				fg = u.palette.selectedText
			}
			pill := ui.Row().Height(22).PadSides(0, 7, 0, 6).Radius(11).Gap(4).Items(ui.Center).
				Background(bg).Border(1, border)
			if canReact && !id.IsZero() {
				pill = pill.Hover(ui.Look{}.Background(u.palette.hover)).
					HitWith(id, rx.label, gfx.HitOptions{
						Role:      gfx.RoleButton,
						Cursor:    gfx.PointerCursorHand,
						Selected:  mine,
						SkipFocus: true,
						Hint:      tip,
					}).
					Tooltip(tip)
			} else if !id.IsZero() {
				pill = pill.HitWith(id, rx.label, gfx.HitOptions{
					Role:      gfx.RoleGroup,
					SkipFocus: true,
					Hint:      tip,
				}).Tooltip(tip)
			}
			pill.Children(func() {
				if bm, ok := reactionEmojiBitmap(rx.emoji); ok {
					ui.Image(bm).Size(13.5, 13.5)
				} else {
					ui.Text(rx.emoji).FontSize(textSize(12))
				}
				ui.Text(rx.count).FontSize(textSize(11)).Weight(gfx.WeightSemibold).Color(fg)
			})
			if canReact && pill.Clicked() {
				u.submit(domain.Command{
					Kind:           domain.ToggleMessageReaction,
					ConversationID: conv.ID,
					MessageID:      m.ID,
					Value:          rx.emoji,
				})
			}
		}
	})
}
