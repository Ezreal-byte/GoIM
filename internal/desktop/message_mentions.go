package desktop

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
)

const mentionAllPeerID = "__mention_all__"

type messageMentionSpan struct {
	start, end int
	isSelf     bool
}

type messageMentionSet struct {
	text     string
	selfKey  string
	mentions []messageMentionSpan
	pass     uint64
}

// messageMentions caches @mention byte ranges per message paragraph outside Paint,
// mirroring messageLinks so rendering stays zero-allocation and keeps text selection intact.
type messageMentions struct {
	byText map[gfx.ID]*messageMentionSet
	pass   uint64
	spans  []gfx.TextSpan
}

// findMessageMentions scans text for @mention tokens (e.g. @所有人, @Alice, @林晓),
// skipping email addresses such as a@b.com by requiring a leading boundary.
func findMessageMentions(dst []messageMentionSpan, text string, selfName, selfGroupNick string) []messageMentionSpan {
	if !strings.ContainsRune(text, '@') {
		return dst
	}
	for i := 0; i < len(text); {
		if text[i] != '@' {
			_, sz := utf8.DecodeRuneInString(text[i:])
			if sz <= 0 {
				sz = 1
			}
			i += sz
			continue
		}
		if i > 0 && !isMentionSpanBoundary(text[:i]) {
			i++
			continue
		}
		if matchEnd := matchMentionCandidatePrefix(text, i+1, selfGroupNick, selfName); matchEnd > i+1 {
			dst = append(dst, messageMentionSpan{start: i, end: matchEnd, isSelf: true})
			i = matchEnd
			continue
		}
		end := scanMessageMentionTokenEnd(text, i+1)
		if end > i+1 {
			token := text[i+1 : end]
			isSelf := mentionTokenMatchesSelf(token, selfName, selfGroupNick)
			dst = append(dst, messageMentionSpan{start: i, end: end, isSelf: isSelf})
			i = end
			continue
		}
		i++
	}
	return dst
}

// matchMentionCandidatePrefix matches multi-word self names / group nicknames
// (such as "@Alice Chen ") when bounded by end-of-string, whitespace, or mention punctuation.
func matchMentionCandidatePrefix(text string, start int, candidates ...string) int {
	rest := text[start:]
	best := 0
	for _, raw := range candidates {
		cand := strings.TrimSpace(raw)
		if cand == "" || len(rest) < len(cand) {
			continue
		}
		if !strings.EqualFold(rest[:len(cand)], cand) {
			continue
		}
		end := start + len(cand)
		if end < len(text) {
			r, sz := utf8.DecodeRuneInString(text[end:])
			if sz > 0 && !unicode.IsSpace(r) && !unicode.IsControl(r) && !isMentionEndPunctuation(r) {
				continue
			}
		}
		if end > best {
			best = end
		}
	}
	return best
}

func isMentionEndPunctuation(r rune) bool {
	return strings.ContainsRune("@,，。!！?？:：;；()（）[]【】{}「」『』<>《》\"'`", r)
}

func isMentionSpanBoundary(prefix string) bool {
	if prefix == "" {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(prefix)
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '(', '（', '[', '【', '{', '「', '『', ',', '，', '。', '.', '!', '！', '?', '？', ':', '：', ';', '；', '/', '\\':
		return true
	}
	return false
}

func scanMessageMentionTokenEnd(text string, start int) int {
	i := start
	runes := 0
	for i < len(text) && runes < 40 {
		r, sz := utf8.DecodeRuneInString(text[i:])
		if sz <= 0 || unicode.IsSpace(r) || unicode.IsControl(r) {
			break
		}
		// Stop at common punctuation that terminates a mention.
		if isMentionEndPunctuation(r) {
			break
		}
		i += sz
		runes++
	}
	return i
}

func mentionTokenMatchesSelf(token, selfName, selfGroupNick string) bool {
	t := strings.TrimSpace(token)
	if t == "" {
		return false
	}
	if t == "所有人" || strings.EqualFold(t, "all") {
		return true
	}
	if selfName != "" && strings.EqualFold(t, strings.TrimSpace(selfName)) {
		return true
	}
	if selfGroupNick != "" && strings.EqualFold(t, strings.TrimSpace(selfGroupNick)) {
		return true
	}
	return false
}

// messageMentionsMe reports whether m in a group conversation mentions the local user
// (via @所有人, @all, @Self.Name, @Self group nickname, or structured robot mention).
func messageMentionsMe(state domain.State, conv domain.Conversation, m domain.Message) bool {
	if conv.Kind != "group" || m.Deleted || m.Recalled || m.Kind == "system" {
		return false
	}
	if m.IsRobot() {
		if m.SenderID == state.Self.ID {
			return false
		}
		return m.MentionsPeer(state.Self.ID)
	}
	if m.SenderID == state.Self.ID || !strings.ContainsRune(m.Text, '@') {
		return false
	}
	selfName := strings.TrimSpace(state.Self.Name)
	if selfName == "" {
		selfName = strings.TrimSpace(state.Settings.Nickname)
	}
	selfNick := ""
	for _, gn := range state.GroupNicknames {
		if gn.GroupID == conv.GroupID && gn.PeerID == state.Self.ID {
			selfNick = strings.TrimSpace(gn.Name)
			break
		}
	}
	var spans [8]messageMentionSpan
	found := findMessageMentions(spans[:0], m.Text, selfName, selfNick)
	for _, sp := range found {
		if sp.isSelf {
			return true
		}
	}
	return false
}

// rebuildUnreadMentions updates u.convHasUnreadMention once per state revision
// so sidebar rendering never scans message slices on Paint.
func (u *UI) rebuildUnreadMentions() {
	if u.convHasUnreadMention == nil {
		u.convHasUnreadMention = make(map[string]bool)
	} else {
		clear(u.convHasUnreadMention)
	}
	remaining := make(map[string]domain.Conversation)
	for _, c := range u.state.Conversations {
		if c.Kind == "group" && c.Unread > 0 && !c.Hidden {
			remaining[c.ID] = c
		}
	}
	for i := len(u.state.Messages) - 1; i >= 0 && len(remaining) > 0; i-- {
		m := &u.state.Messages[i]
		c, ok := remaining[m.ConversationID]
		if !ok || m.Deleted || m.Kind == "system" || m.SenderID == u.state.Self.ID {
			continue
		}
		// A recalled item still occupies an unread slot in the timeline.
		c.Unread--
		if messageMentionsMe(u.state, c, *m) {
			u.convHasUnreadMention[c.ID] = true
			delete(remaining, c.ID)
		} else if c.Unread == 0 {
			delete(remaining, c.ID)
		} else {
			remaining[c.ID] = c
		}
	}
}

func (u *UI) refreshMessageMentions() {
	mm := &u.messageMentions
	mm.pass++
	conv := u.state.Conversation(u.selected)
	if conv.Kind == "group" {
		selfName := strings.TrimSpace(u.state.Self.Name)
		if selfName == "" {
			selfName = strings.TrimSpace(u.state.Settings.Nickname)
		}
		selfNick := strings.TrimSpace(u.groupNickname(conv.GroupID, u.state.Self.ID))
		selfKey := selfName + "\x00" + selfNick

		for _, m := range u.messages {
			if m.Text == "" || m.Recalled || m.Kind == "system" {
				continue
			}
			id := u.messageTextIDs[m.ID]
			if id.IsZero() {
				continue
			}
			if set := mm.byText[id]; set != nil && set.text == m.Text && set.selfKey == selfKey {
				set.pass = mm.pass
				continue
			}
			set := &messageMentionSet{text: m.Text, selfKey: selfKey, pass: mm.pass}
			set.mentions = findMessageMentions(nil, m.Text, selfName, selfNick)
			if mm.byText == nil {
				mm.byText = make(map[gfx.ID]*messageMentionSet)
			}
			mm.byText[id] = set
		}
	}
	for id, set := range mm.byText {
		if set.pass != mm.pass {
			delete(mm.byText, id)
		}
	}
}

func (u *UI) paintMessageMentions(d *ui.DrawContext) {
	if len(u.messageMentions.byText) == 0 {
		return
	}
	n, c := d.Node, d.Canvas
	set := u.messageMentions.byText[n.ID]
	if set == nil || len(set.mentions) == 0 || set.text != n.Text {
		return
	}
	lines, ok := paintedMessageLines(d)
	if !ok {
		return
	}
	pillBg := d.Fade(u.theme.Primary.WithAlpha(0.12))
	selfBg := d.Fade(u.theme.Primary.WithAlpha(0.20))
	selfBorder := d.Fade(u.theme.Primary.WithAlpha(0.32))

	first := 0
	for lines.next() {
		label := lines.label()
		for first < len(set.mentions) && set.mentions[first].end <= lines.start {
			first++
		}
		for k := first; k < len(set.mentions) && set.mentions[k].start < lines.end; k++ {
			mention := &set.mentions[k]
			start, stop := max(mention.start, lines.start), min(mention.end, lines.end)
			if start >= stop {
				continue
			}
			u.messageMentions.spans = c.TextSelectionStyle(u.messageMentions.spans[:0], label.Value, label.Style,
				start-lines.start+lines.marks, stop-lines.start+lines.marks)
			for _, span := range u.messageMentions.spans {
				bounds := gfx.Rect{
					X:      label.Bounds.X + span.X - 2,
					Y:      label.Bounds.Y + 1,
					Width:  span.Width + 4,
					Height: max(1, label.Bounds.Height-2),
				}
				bg := pillBg
				if mention.isSelf {
					bg = selfBg
				}
				c.Rounded(bounds, 4.5, bg)
				if mention.isSelf {
					c.RoundedOutline(bounds, 4.5, 1, selfBorder)
				}
			}
		}
	}
}
