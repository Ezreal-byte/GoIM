package core

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"goim/internal/domain"
)

const (
	maxQuoteIDRunes       = 128
	maxQuoteNameRunes     = 160
	maxQuoteFileRunes     = 256
	maxQuoteTextRunes     = 160
	maxWireQuoteRunes     = 512
	maxFallbackQuoteRunes = 30
	maxFallbackNameRunes  = 24
)

// formatQuoteFallbackText prepends a single-line plain-text reference prefix
// for peers that do not support structured quote replies (Neiwangtong, FeiQ/IPMSG,
// or GoIM < 0.3.4). Local GoIM state always retains the structured Quote and clean Text.
func formatQuoteFallbackText(m domain.Message) string {
	if m.Quote == nil {
		return m.Text
	}
	q := m.Quote
	summary := stripNestedQuotePrefix(q.Text)
	if summary == "" {
		switch normalizeQuoteKind(q.Kind) {
		case "image":
			summary = "[图片]"
		case "file":
			if name := cleanQuoteText(q.FileName, maxFallbackQuoteRunes); name != "" {
				summary = "[文件] " + name
			} else {
				summary = "[文件]"
			}
		case "print":
			if name := cleanQuoteText(q.FileName, maxFallbackQuoteRunes); name != "" {
				summary = "[打印] " + name
			} else {
				summary = "[打印]"
			}
		}
	}
	summary = cleanQuoteText(summary, maxFallbackQuoteRunes)
	if summary == "" {
		return m.Text
	}
	sender := cleanQuoteText(q.SenderName, maxFallbackNameRunes)
	var prefix string
	if sender != "" {
		prefix = "[引用 " + sender + "：" + summary + "]"
	} else {
		prefix = "[引用：" + summary + "]"
	}
	if m.Text == "" {
		return prefix
	}
	return prefix + " " + m.Text
}

func stripNestedQuotePrefix(value string) string {
	s := strings.TrimSpace(value)
	for strings.HasPrefix(s, "[引用 ") || strings.HasPrefix(s, "[引用：") {
		end := strings.Index(s, "]")
		if end < 0 {
			break
		}
		rest := strings.TrimSpace(s[end+1:])
		if rest == "" {
			break
		}
		s = rest
	}
	return s
}

func buildMessageQuote(s *domain.State, conv domain.Conversation, targetID string) (*domain.MessageQuote, error) {
	if targetID == "" {
		return nil, nil
	}
	i := messageIndex(s, conv.ID, targetID)
	if i < 0 {
		return nil, errors.New("被引用的消息已撤回或不存在")
	}
	target := s.Messages[i]
	if target.Deleted || target.Recalled || target.Kind == "system" {
		return nil, errors.New("被引用的消息已撤回或不存在")
	}
	// Never leak local contact remarks over the wire; prefer group nickname or canonical peer name.
	senderName := ""
	if conv.Kind == "group" {
		senderName = strings.TrimSpace(target.Nickname)
		if senderName == "" {
			for _, v := range s.GroupNicknames {
				if v.GroupID == conv.GroupID && v.PeerID == target.SenderID && strings.TrimSpace(v.Name) != "" {
					senderName = strings.TrimSpace(v.Name)
					break
				}
			}
		}
	}
	if senderName == "" {
		if target.SenderID == s.Self.ID {
			senderName = s.Self.Name
		} else if peer, ok := s.LookupPeer(target.SenderID); ok {
			senderName = peer.Name
		}
	}
	q := &domain.MessageQuote{
		MessageID:  target.ID,
		SenderID:   target.SenderID,
		SenderName: cleanQuoteText(senderName, maxQuoteNameRunes),
		Kind:       normalizeQuoteKind(target.Kind),
	}
	if target.IsRobot() {
		q.Kind = "text"
		q.Text = cleanQuoteText(target.RobotPreview(), maxQuoteTextRunes)
		return q, nil
	}
	switch q.Kind {
	case "image":
		f := s.File(target.FileID)
		q.FileName = cleanQuoteText(f.Name, maxQuoteFileRunes)
		caption := cleanQuoteText(target.Text, maxQuoteTextRunes)
		if caption != "" && caption != "[图片]" && caption != q.FileName {
			q.Text = cleanQuoteText("[图片] "+caption, maxQuoteTextRunes)
		} else {
			q.Text = "[图片]"
		}
	case "file":
		f := s.File(target.FileID)
		name := f.Name
		isFolder := f.Folder
		if name == "" {
			raw := target.Text
			if trimmed, ok := strings.CutPrefix(raw, "[文件夹] "); ok {
				name, isFolder = trimmed, true
			} else if trimmed, ok := strings.CutPrefix(raw, "[文件] "); ok {
				name = trimmed
			} else {
				name = raw
			}
		}
		q.FileName = cleanQuoteText(name, maxQuoteFileRunes)
		prefix := "[文件]"
		if isFolder {
			prefix = "[文件夹]"
		}
		if q.FileName != "" {
			q.Text = cleanQuoteText(prefix+" "+q.FileName, maxQuoteTextRunes)
		} else {
			q.Text = prefix
		}
	case "print":
		name := s.PrintJob(target.PrintJobID).FileName
		if name == "" {
			name = s.File(target.FileID).Name
		}
		if name == "" {
			name = strings.TrimPrefix(target.Text, "打印 ")
		}
		q.FileName = cleanQuoteText(name, maxQuoteFileRunes)
		if q.FileName != "" {
			q.Text = cleanQuoteText("[打印] "+q.FileName, maxQuoteTextRunes)
		} else {
			q.Text = "[打印]"
		}
	default:
		q.Text = cleanQuoteText(target.Text, maxQuoteTextRunes)
	}
	return q, nil
}

func sanitizeMessageQuote(q *domain.MessageQuote) *domain.MessageQuote {
	if q == nil {
		return nil
	}
	id := cleanQuoteText(q.MessageID, maxQuoteIDRunes)
	if id == "" {
		return nil
	}
	return &domain.MessageQuote{
		MessageID:  id,
		SenderID:   cleanQuoteText(q.SenderID, maxQuoteIDRunes),
		SenderName: cleanQuoteText(q.SenderName, maxQuoteNameRunes),
		Kind:       normalizeQuoteKind(q.Kind),
		Text:       cleanQuoteText(q.Text, maxWireQuoteRunes),
		FileName:   cleanQuoteText(q.FileName, maxQuoteFileRunes),
	}
}

func normalizeQuoteKind(kind string) string {
	switch kind {
	case "image", "file", "print":
		return kind
	default:
		return "text"
	}
}

func cleanQuoteText(value string, maxRunes int) string {
	if value == "" || maxRunes <= 0 {
		return ""
	}
	if !utf8.ValidString(value) {
		value = strings.ToValidUTF8(value, "")
	}
	var out strings.Builder
	count := 0
	prevSpace := false
	truncated := false
	for _, r := range value {
		if unicode.IsSpace(r) {
			if count > 0 && !prevSpace {
				prevSpace = true
			}
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		if prevSpace {
			if count+1 >= maxRunes {
				truncated = true
				break
			}
			out.WriteByte(' ')
			count++
			prevSpace = false
		}
		if count >= maxRunes {
			truncated = true
			break
		}
		out.WriteRune(r)
		count++
	}
	text := strings.TrimSpace(out.String())
	if truncated && text != "" {
		runes := []rune(text)
		if len(runes) >= maxRunes {
			runes = runes[:maxRunes-1]
		}
		text = strings.TrimSpace(string(runes)) + "…"
	}
	return text
}
