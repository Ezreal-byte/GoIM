package desktop

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
)

type messageTextSelection struct {
	id         gfx.ID
	text       string
	rangeState base.TextSelection
	spans      []gfx.TextSpan
}

func (s *messageTextSelection) clear() {
	s.id, s.text = gfx.ID{}, ""
	s.rangeState.Clear()
}

func (s *messageTextSelection) selected() string {
	a, b := s.rangeState.Anchor.Offset, s.rangeState.Focus.Offset
	if min(a, b) < 0 || max(a, b) > len(s.text) {
		return ""
	}
	return s.text[min(a, b):max(a, b)]
}

func needsDisplayLineBreakNormalization(s string) bool {
	for i := 0; i < len(s); {
		b := s[i]
		if b < 0x80 {
			if b == '\v' || b == '\f' || (b == '\r' && (i+1 >= len(s) || s[i+1] != '\n')) {
				return true
			}
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		if r == '\u0085' || r == '\u2028' || r == '\u2029' {
			return true
		}
		i += sz
	}
	return false
}

// normalizeDisplayLineBreaks converts line-breaking characters that Viva's
// paragraph wrapper does not split (bare CR, VT, FF, NEL, LS, PS) into LF so
// DirectWrite never places continuation lines below a single line's rasterized
// clip rect. Valid CRLF sequences are preserved untouched, and clean strings
// return with zero allocations.
func normalizeDisplayLineBreaks(s string) string {
	if !needsDisplayLineBreakNormalization(s) {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		b := s[i]
		if b < 0x80 {
			switch b {
			case '\r':
				if i+1 < len(s) && s[i+1] == '\n' {
					out.WriteString("\r\n")
					i += 2
					continue
				}
				out.WriteByte('\n')
			case '\v', '\f':
				out.WriteByte('\n')
			default:
				out.WriteByte(b)
			}
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		if r == '\u0085' || r == '\u2028' || r == '\u2029' {
			out.WriteByte('\n')
		} else {
			out.WriteString(s[i : i+sz])
		}
		i += sz
	}
	return out.String()
}

// normalizeRobotDisplay returns r unchanged when every display string is already
// free of control line breaks; otherwise it returns a cloned copy with all robot
// titles, field labels/values, and link descriptions normalized once outside Paint.
func normalizeRobotDisplay(r *domain.RobotMessage) *domain.RobotMessage {
	if r == nil {
		return nil
	}
	dirty := false
	if r.Markdown != nil && needsDisplayLineBreakNormalization(r.Markdown.Title) {
		dirty = true
	}
	if !dirty && r.Card != nil {
		if needsDisplayLineBreakNormalization(r.Card.Title) {
			dirty = true
		} else {
			for _, f := range r.Card.Fields {
				if strings.ContainsAny(f.Label, "\r\n\v\f\u0085\u2028\u2029") || needsDisplayLineBreakNormalization(f.Value) {
					dirty = true
					break
				}
			}
		}
	}
	if !dirty && r.Link != nil && (needsDisplayLineBreakNormalization(r.Link.Title) || needsDisplayLineBreakNormalization(r.Link.Text)) {
		dirty = true
	}
	if !dirty {
		return r
	}
	out := r.Clone()
	if out.Markdown != nil {
		out.Markdown.Title = normalizeDisplayLineBreaks(out.Markdown.Title)
	}
	if out.Card != nil {
		out.Card.Title = normalizeDisplayLineBreaks(out.Card.Title)
		for i := range out.Card.Fields {
			if strings.ContainsAny(out.Card.Fields[i].Label, "\r\n\v\f\u0085\u2028\u2029") {
				out.Card.Fields[i].Label = compactSingleLine(out.Card.Fields[i].Label)
			}
			out.Card.Fields[i].Value = normalizeDisplayLineBreaks(out.Card.Fields[i].Value)
		}
	}
	if out.Link != nil {
		out.Link.Title = normalizeDisplayLineBreaks(out.Link.Title)
		out.Link.Text = normalizeDisplayLineBreaks(out.Link.Text)
	}
	return out
}

func (u *UI) messageParagraph(m domain.Message, limit int, size, height float32) {
	id := u.messageTextIDs[m.ID]
	ui.Paragraph(m.Text, limit).FontSize(textSize(size)).LineHeight(textSize(height)).
		HitWith(id, m.Text, gfx.HitOptions{Role: gfx.RoleGroup, Cursor: gfx.PointerCursorText, ReadOnly: true, SkipTab: true}).
		Draw(u.drawMessageText)
	u.messageContextPointer(ui.Canvas(), id, m)
}

// A wrapped line omits whitespace at a soft break, the newline at a hard
// break, and text replaced by a final ellipsis. Keep selections as offsets in
// the original message so copying across lines preserves that whitespace.
func messageLineStart(text string, previousEnd int) int {
	i := previousEnd
	for i < len(text) && text[i] == ' ' {
		i++
	}
	if strings.HasPrefix(text[i:], "\r\n") {
		return i + 2
	}
	if strings.HasPrefix(text[i:], "\n") {
		return i + 1
	}
	return i
}

func (u *UI) paintMessageSelection(d *ui.DrawContext) {
	n, c := d.Node, d.Canvas
	s := &u.textSelection
	event, input := c.PointerOn(n.ID)
	if !input && (s.id != n.ID || s.rangeState.Empty()) {
		return
	}
	if n.LineCount == 0 || n.LineH <= 0 {
		return
	}
	if input && event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		s.id, s.text = n.ID, n.Text
		c.RequestFocus(n.ID)
	}
	if s.id != n.ID || s.text != n.Text {
		return
	}
	lines, ok := paintedMessageLines(d)
	if !ok {
		return
	}
	pointerLine := min(max(int((event.Y-d.Rect.Y)/n.LineH), 0), len(lines.lines)-1)
	for lines.next() {
		label, offset, end, markBytes := lines.label(), lines.start, lines.end, lines.marks
		if input && lines.index == pointerLine {
			byteAt := c.TextOffsetAtStyle(label.Value, label.Style, event.X-label.Bounds.X)
			point := base.TextPoint{Offset: offset + min(max(byteAt-markBytes, 0), end-offset)}
			if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary {
				a, b := s.rangeState.Anchor.Offset, s.rangeState.Focus.Offset
				if point.Offset < min(a, b) || point.Offset > max(a, b) {
					s.rangeState.Clear()
				}
			}
			if s.rangeState.Pointer(event, func(gfx.Point) (base.TextPoint, bool) { return point, true }).Handled {
				c.Consume()
			}
		}
		a, b := s.rangeState.Anchor.Offset, s.rangeState.Focus.Offset
		start, stop := max(min(a, b), offset), min(max(a, b), end)
		if start < stop {
			s.spans = c.TextSelectionStyle(s.spans[:0], label.Value, label.Style, start-offset+markBytes, stop-offset+markBytes)
			tint := d.Theme.Selection
			tint.Alpha *= 0.38
			for _, span := range s.spans {
				c.Fill(gfx.Rect{X: label.Bounds.X + span.X, Y: label.Bounds.Y, Width: span.Width, Height: label.Bounds.Height}, tint)
			}
		}
	}
}
