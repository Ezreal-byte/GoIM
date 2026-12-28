package desktop

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/i18n"
)

const (
	maxMarkdownCacheEntries = 256
	maxMarkdownImagesPerMsg = 8
)

type mdSpanKind uint8

const (
	mdSpanText mdSpanKind = iota
	mdSpanBold
	mdSpanItalic
	mdSpanStrike
	mdSpanCode
	mdSpanLink
	mdSpanMention
)

type mdSpan struct {
	kind mdSpanKind
	text string
	url  string
}

type mdBlockKind uint8

const (
	mdBlockParagraph mdBlockKind = iota
	mdBlockHeading
	mdBlockQuote
	mdBlockUL
	mdBlockOL
	mdBlockCode
	mdBlockHR
	mdBlockImage
)

type mdBlock struct {
	kind   mdBlockKind
	level  int
	prefix string
	raw    string
	alt    string
	url    string
	spans  []mdSpan
	lines  [][]mdSpan // precomputed line splits outside Paint
}

type parsedMarkdown struct {
	raw    string
	blocks []mdBlock
}

// markdownCache caches parsed Markdown ASTs keyed by message/card key so
// repeated Viva frames never re-parse text or split lines during Paint.
type markdownCache struct {
	entries map[string]*parsedMarkdown
	order   []string
}

func (c *markdownCache) get(key, raw string) *parsedMarkdown {
	if c.entries == nil {
		c.entries = make(map[string]*parsedMarkdown)
	}
	if hit, ok := c.entries[key]; ok && hit.raw == raw {
		return hit
	}
	parsed := parseSafeMarkdown(raw)
	if _, existed := c.entries[key]; !existed {
		c.order = append(c.order, key)
		if len(c.order) > maxMarkdownCacheEntries {
			evict := c.order[0]
			c.order = c.order[1:]
			delete(c.entries, evict)
		}
	}
	c.entries[key] = parsed
	return parsed
}

func isSafeRobotHTTPURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 2048 {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.User == nil && strings.TrimSpace(u.Hostname()) != ""
}

func newTextBlock(kind mdBlockKind, level int, prefix, raw string) mdBlock {
	spans := parseMarkdownInlines(raw)
	return mdBlock{
		kind:   kind,
		level:  level,
		prefix: prefix,
		raw:    raw,
		spans:  spans,
		lines:  splitMarkdownSpanLines(spans),
	}
}

func parseSafeMarkdown(raw string) *parsedMarkdown {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")

	var blocks []mdBlock
	var paraLines []string
	var quoteLines []string
	var codeLines []string
	inCode := false
	imageBlocks := 0

	flushParagraph := func() {
		if len(paraLines) == 0 {
			return
		}
		blocks = append(blocks, newTextBlock(mdBlockParagraph, 0, "", strings.Join(paraLines, "\n")))
		paraLines = paraLines[:0]
	}
	flushQuote := func() {
		if len(quoteLines) == 0 {
			return
		}
		blocks = append(blocks, newTextBlock(mdBlockQuote, 0, "", strings.Join(quoteLines, "\n")))
		quoteLines = quoteLines[:0]
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if inCode {
			if strings.HasPrefix(trimmed, "```") {
				blocks = append(blocks, mdBlock{
					kind: mdBlockCode,
					raw:  strings.Join(codeLines, "\n"),
				})
				codeLines = codeLines[:0]
				inCode = false
			} else {
				codeLines = append(codeLines, line)
			}
			continue
		}

		if strings.HasPrefix(trimmed, "```") {
			flushParagraph()
			flushQuote()
			inCode = true
			codeLines = codeLines[:0]
			continue
		}

		if trimmed == "" {
			flushParagraph()
			flushQuote()
			continue
		}

		// Horizontal rule: --- / *** / ___
		if isMarkdownHR(trimmed) {
			flushParagraph()
			flushQuote()
			blocks = append(blocks, mdBlock{kind: mdBlockHR})
			continue
		}

		// Standalone image: ![alt](url) (capped per message to prevent image-fetch floods)
		if alt, imgURL, ok := parseStandaloneMarkdownImage(trimmed); ok {
			flushParagraph()
			flushQuote()
			if isSafeRobotHTTPURL(imgURL) {
				if imageBlocks < maxMarkdownImagesPerMsg {
					imageBlocks++
					blocks = append(blocks, mdBlock{kind: mdBlockImage, alt: alt, url: imgURL})
				} else {
					label := alt
					if label == "" {
						label = imgURL
					}
					span := mdSpan{kind: mdSpanLink, text: "[图片] " + label, url: imgURL}
					blocks = append(blocks, mdBlock{
						kind:  mdBlockParagraph,
						raw:   label,
						spans: []mdSpan{span},
						lines: [][]mdSpan{{span}},
					})
				}
			} else {
				paraLines = append(paraLines, trimmed)
			}
			continue
		}

		// Heading (# .. ######)
		if level, heading, ok := parseMarkdownHeading(line); ok {
			flushParagraph()
			flushQuote()
			blocks = append(blocks, newTextBlock(mdBlockHeading, level, "", heading))
			continue
		}

		// Blockquote (> ...)
		if body, ok := parseMarkdownQuoteLine(line); ok {
			flushParagraph()
			quoteLines = append(quoteLines, body)
			continue
		}
		if len(quoteLines) > 0 {
			flushQuote()
		}

		// Unordered list (- / * / +)
		if item, ok := parseMarkdownULLine(line); ok {
			flushParagraph()
			blocks = append(blocks, newTextBlock(mdBlockUL, 0, "•", item))
			continue
		}

		// Ordered list (1. ...)
		if num, item, ok := parseMarkdownOLLine(line); ok {
			flushParagraph()
			blocks = append(blocks, newTextBlock(mdBlockOL, 0, num+".", item))
			continue
		}

		paraLines = append(paraLines, line)
	}

	if inCode && len(codeLines) > 0 {
		blocks = append(blocks, mdBlock{
			kind: mdBlockCode,
			raw:  strings.Join(codeLines, "\n"),
		})
	}
	flushParagraph()
	flushQuote()

	return &parsedMarkdown{raw: raw, blocks: blocks}
}

func isMarkdownHR(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	ch := trimmed[0]
	if ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

func parseMarkdownHeading(line string) (int, string, bool) {
	i := 0
	for i < len(line) && i < 6 && line[i] == '#' {
		i++
	}
	if i == 0 || i >= len(line) || line[i] != ' ' {
		return 0, "", false
	}
	body := strings.TrimSpace(line[i+1:])
	if body == "" {
		return 0, "", false
	}
	return i, body, true
}

func parseMarkdownQuoteLine(line string) (string, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(trimmed, ">") {
		return "", false
	}
	rest := trimmed[1:]
	if strings.HasPrefix(rest, " ") {
		rest = rest[1:]
	}
	return rest, true
}

func parseMarkdownULLine(line string) (string, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 2 {
		return "", false
	}
	if (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') && trimmed[1] == ' ' {
		body := strings.TrimSpace(trimmed[2:])
		if body != "" {
			return body, true
		}
	}
	return "", false
}

func parseMarkdownOLLine(line string) (string, string, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	i := 0
	for i < len(trimmed) && trimmed[i] >= '0' && trimmed[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(trimmed) || trimmed[i] != '.' || trimmed[i+1] != ' ' {
		return "", "", false
	}
	body := strings.TrimSpace(trimmed[i+2:])
	if body == "" {
		return "", "", false
	}
	return trimmed[:i], body, true
}

func parseStandaloneMarkdownImage(trimmed string) (string, string, bool) {
	if !strings.HasPrefix(trimmed, "![") || !strings.HasSuffix(trimmed, ")") {
		return "", "", false
	}
	mid := strings.Index(trimmed, "](")
	if mid < 2 {
		return "", "", false
	}
	alt := trimmed[2:mid]
	u := strings.TrimSpace(trimmed[mid+2 : len(trimmed)-1])
	if u == "" || strings.ContainsAny(u, " \t\n)") {
		return "", "", false
	}
	return alt, u, true
}

func parseMarkdownInlines(input string) []mdSpan {
	var out []mdSpan
	var buf strings.Builder

	flushText := func() {
		if buf.Len() == 0 {
			return
		}
		out = append(out, mdSpan{kind: mdSpanText, text: buf.String()})
		buf.Reset()
	}

	i := 0
	n := len(input)
	for i < n {
		// Inline code: `code`
		if input[i] == '`' {
			if end := strings.IndexByte(input[i+1:], '`'); end > 0 {
				content := input[i+1 : i+1+end]
				if !strings.Contains(content, "\n") {
					flushText()
					out = append(out, mdSpan{kind: mdSpanCode, text: content})
					i += end + 2
					continue
				}
			}
		}

		// Inline image ![alt](url) -> render as safe link or plain text (always consume full token)
		if i+1 < n && input[i] == '!' && input[i+1] == '[' {
			if label, target, consumed, ok := consumeMarkdownBracketLink(input[i+1:]); ok {
				flushText()
				if isSafeRobotHTTPURL(target) {
					if label == "" {
						label = i18n.T("查看图片")
					}
					out = append(out, mdSpan{kind: mdSpanLink, text: "[图片] " + label, url: target})
				} else if label != "" {
					out = append(out, mdSpan{kind: mdSpanText, text: label})
				}
				i += 1 + consumed
				continue
			}
		}

		// Link: [label](url)
		if input[i] == '[' {
			if label, target, consumed, ok := consumeMarkdownBracketLink(input[i:]); ok {
				flushText()
				if isSafeRobotHTTPURL(target) {
					out = append(out, mdSpan{kind: mdSpanLink, text: label, url: target})
				} else {
					out = append(out, mdSpan{kind: mdSpanText, text: label})
				}
				i += consumed
				continue
			}
		}

		// Bold: **text** or __text__
		if i+1 < n && ((input[i] == '*' && input[i+1] == '*') || (input[i] == '_' && input[i+1] == '_')) {
			delim := input[i : i+2]
			if end := strings.Index(input[i+2:], delim); end > 0 {
				content := input[i+2 : i+2+end]
				if !strings.Contains(content, "\n") {
					flushText()
					out = append(out, mdSpan{kind: mdSpanBold, text: content})
					i += end + 4
					continue
				}
			}
		}

		// Strikethrough: ~~text~~
		if i+1 < n && input[i] == '~' && input[i+1] == '~' {
			if end := strings.Index(input[i+2:], "~~"); end > 0 {
				content := input[i+2 : i+2+end]
				if !strings.Contains(content, "\n") {
					flushText()
					out = append(out, mdSpan{kind: mdSpanStrike, text: content})
					i += end + 4
					continue
				}
			}
		}

		// Italic: *text* (not **)
		if input[i] == '*' && (i+1 >= n || input[i+1] != '*') {
			if end := strings.IndexByte(input[i+1:], '*'); end > 0 {
				content := input[i+1 : i+1+end]
				if !strings.Contains(content, "\n") && !strings.HasPrefix(content, " ") && !strings.HasSuffix(content, " ") {
					flushText()
					out = append(out, mdSpan{kind: mdSpanItalic, text: content})
					i += end + 2
					continue
				}
			}
		}

		// @mention token
		if input[i] == '@' && (i == 0 || isMentionBoundaryBefore(input, i)) {
			if end := scanMentionEnd(input, i+1); end > i+1 {
				flushText()
				out = append(out, mdSpan{kind: mdSpanMention, text: input[i:end]})
				i = end
				continue
			}
		}

		_, size := utf8.DecodeRuneInString(input[i:])
		if size <= 0 {
			size = 1
		}
		buf.WriteString(input[i : i+size])
		i += size
	}
	flushText()
	return out
}

func consumeMarkdownBracketLink(s string) (label, target string, consumed int, ok bool) {
	if !strings.HasPrefix(s, "[") {
		return "", "", 0, false
	}
	closeBracket := strings.IndexByte(s[1:], ']')
	if closeBracket < 0 {
		return "", "", 0, false
	}
	idx := 1 + closeBracket
	if idx+1 >= len(s) || s[idx+1] != '(' {
		return "", "", 0, false
	}
	// Balance nested parentheses inside URLs (e.g., https://en.wikipedia.org/wiki/Go_(language) or javascript:alert(1)).
	depth := 1
	closeParen := -1
	for p := idx + 2; p < len(s); p++ {
		switch s[p] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				closeParen = p
			}
		case '\n', '\r':
			return "", "", 0, false
		}
		if closeParen >= 0 {
			break
		}
	}
	if closeParen <= idx+2 {
		return "", "", 0, false
	}
	label = s[1:idx]
	target = strings.TrimSpace(s[idx+2 : closeParen])
	if strings.ContainsAny(label, "\n") || strings.ContainsAny(target, " \t\n") {
		return "", "", 0, false
	}
	return label, target, closeParen + 1, true
}

func isMentionBoundaryBefore(s string, idx int) bool {
	if idx <= 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:idx])
	return unicode.IsSpace(r) || r == '(' || r == '（' || r == '，' || r == ',' || r == '：' || r == ':'
}

func scanMentionEnd(s string, start int) int {
	i := start
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-' {
			i += size
			continue
		}
		break
	}
	return i
}

// hasMarkdownSafeLink reports whether raw Markdown text contains at least one safe http(s) link.
func hasMarkdownSafeLink(raw string) bool {
	if !strings.Contains(raw, "http://") && !strings.Contains(raw, "https://") {
		return false
	}
	parsed := parseSafeMarkdown(raw)
	if parsed == nil {
		return false
	}
	for _, blk := range parsed.blocks {
		if blk.kind == mdBlockImage && isSafeRobotHTTPURL(blk.url) {
			return true
		}
		for _, sp := range blk.spans {
			if sp.kind == mdSpanLink && isSafeRobotHTTPURL(sp.url) {
				return true
			}
		}
	}
	return hasMessageLink(raw)
}

func (u *UI) drawRobotMarkdown(cacheKey, raw string, maxWidth float32) {
	parsed := u.robotMarkdown.get(cacheKey, raw)
	if parsed == nil || len(parsed.blocks) == 0 {
		return
	}
	baseSize := u.chatText(13)
	baseLH := u.chatText(20)
	inlineMaxW := max(float32(120), maxWidth-44)
	ui.Part("robot-md")
	ui.Column().FillWidth().Gap(6).Children(func() {
		for bi, blk := range parsed.blocks {
			ui.Key(strconv.Itoa(bi))
			switch blk.kind {
			case mdBlockHR:
				ui.Divider()
			case mdBlockHeading:
				size := u.chatText(13.5)
				switch blk.level {
				case 1:
					size = u.chatText(15.5)
				case 2:
					size = u.chatText(14.5)
				}
				u.drawMarkdownInlineGroup(blk.spans, blk.lines, size, size*1.4, gfx.WeightSemibold, u.theme.Foreground, inlineMaxW)
			case mdBlockQuote:
				ui.Row().FillWidth().Radius(6).Background(u.palette.incoming).Clip().Children(func() {
					ui.Row().Width(3).FillHeight().Background(u.theme.Primary)
					ui.Column().Grow(1).MinWidth(0).PadSides(5, 10, 5, 10).Children(func() {
						u.drawMarkdownInlineGroup(blk.spans, blk.lines, baseSize, baseLH, 0, u.palette.secondaryText, max(float32(100), inlineMaxW-24))
					})
				})
			case mdBlockUL, mdBlockOL:
				ui.Row().FillWidth().Items(ui.Start).Gap(6).Children(func() {
					ui.Text(blk.prefix).FontSize(textSize(baseSize)).LineHeight(textSize(baseLH)).
						Weight(gfx.WeightMedium).Muted().Shrink(0)
					ui.Column().Grow(1).MinWidth(0).Children(func() {
						u.drawMarkdownInlineGroup(blk.spans, blk.lines, baseSize, baseLH, 0, u.theme.Foreground, max(float32(100), inlineMaxW-22))
					})
				})
			case mdBlockCode:
				ui.Column().FillWidth().PadSides(7, 10, 7, 10).Radius(6).
					Background(u.palette.incoming).Border(1, u.palette.border).Children(func() {
					ui.Wrap(blk.raw).FontSize(textSize(u.chatText(11.5))).LineHeight(textSize(u.chatText(17))).
						Mono().Color(u.theme.Foreground)
				})
			case mdBlockImage:
				u.drawMarkdownImageBlock(blk, maxWidth)
			default:
				u.drawMarkdownInlineGroup(blk.spans, blk.lines, baseSize, baseLH, 0, u.theme.Foreground, inlineMaxW)
			}
		}
	})
}

func (u *UI) drawMarkdownImageBlock(blk mdBlock, maxWidth float32) {
	bitmap, status := u.robotImages.Request(blk.url)
	label := blk.alt
	if label == "" {
		label = i18n.T("查看图片")
	}
	ui.Part("md-img")
	if status == robotImageReady && bitmapReady(bitmap) {
		w, h := fitRobotImageBox(bitmap, min(maxWidth-28, float32(360)), 190)
		box := ui.Stack().Width(w).Height(h).Radius(8).Clip().
			Background(u.palette.incoming).Border(1, u.palette.border).
			HitWith(gfx.ID{}, label, gfx.HitOptions{Role: gfx.RoleLink, Cursor: gfx.PointerCursorHand, Hint: i18n.T("在浏览器中打开")}).
			Children(func() {
				ui.Image(bitmap).Fill()
			})
		if box.Clicked() {
			u.openRobotExternalURL(ui.Canvas(), blk.url)
		}
		return
	}
	row := ui.Row().MaxWidth(max(float32(120), maxWidth-28)).PadSides(5, 9, 5, 9).Radius(6).Gap(6).Items(ui.Center).
		Background(u.palette.incoming).Border(1, u.palette.border).
		Hover(ui.Look{}.Background(u.palette.hover)).
		HitWith(gfx.ID{}, label, gfx.HitOptions{Role: gfx.RoleLink, Cursor: gfx.PointerCursorHand, Hint: i18n.T("在浏览器中打开")}).
		Children(func() {
			ui.Icon(Image).Size(14, 14).Color(u.palette.selectedText).Shrink(0)
			ui.Text(label).FontSize(textSize(12)).Color(u.palette.selectedText).Ellipsis()
			ui.Icon(ExternalLink).Size(12, 12).Color(u.palette.secondaryText).Shrink(0)
		})
	if row.Clicked() {
		u.openRobotExternalURL(ui.Canvas(), blk.url)
	}
}

func fitRobotImageBox(bitmap gfx.Bitmap, maxW, maxH float32) (float32, float32) {
	if bitmap.Width <= 0 || bitmap.Height <= 0 || maxW <= 0 || maxH <= 0 {
		return 0, 0
	}
	scale := min(maxW/float32(bitmap.Width), maxH/float32(bitmap.Height))
	if scale > 1 {
		scale = 1
	}
	return max(24, float32(bitmap.Width)*scale), max(24, float32(bitmap.Height)*scale)
}

func (u *UI) drawMarkdownInlineGroup(spans []mdSpan, lines [][]mdSpan, size, lineH, baseWeight float32, baseColor ui.Color, inlineMaxW float32) {
	if len(spans) == 0 {
		return
	}
	// Fast path: plain single text span uses native multi-line ui.Wrap directly.
	if len(spans) == 1 && spans[0].kind == mdSpanText {
		box := ui.Wrap(spans[0].text).FontSize(textSize(size)).LineHeight(textSize(lineH)).Color(baseColor)
		if baseWeight > 0 {
			box.Weight(baseWeight)
		}
		return
	}

	ui.Column().FillWidth().Gap(2).Children(func() {
		for li, lineSpans := range lines {
			ui.Key(strconv.Itoa(li))
			if len(lineSpans) == 1 && lineSpans[0].kind == mdSpanText {
				box := ui.Wrap(lineSpans[0].text).FontSize(textSize(size)).LineHeight(textSize(lineH)).Color(baseColor)
				if baseWeight > 0 {
					box.Weight(baseWeight)
				}
				continue
			}
			ui.Flow().FillWidth().Gap(2).Items(ui.Center).Children(func() {
				for si, sp := range lineSpans {
					switch sp.kind {
					case mdSpanBold:
						ui.Wrap(sp.text).FontSize(textSize(size)).LineHeight(textSize(lineH)).
							Weight(gfx.WeightSemibold).Color(baseColor)
					case mdSpanItalic:
						ui.Wrap(sp.text).FontSize(textSize(size)).LineHeight(textSize(lineH)).
							Italic().Color(baseColor)
					case mdSpanStrike:
						ui.Wrap(sp.text).FontSize(textSize(size)).LineHeight(textSize(lineH)).
							Strike().Muted()
					case mdSpanCode:
						ui.Row().MaxWidth(inlineMaxW).PadSides(1, 5, 1, 5).Radius(4).
							Background(u.palette.incoming).Border(1, u.palette.border).Children(func() {
							ui.Text(sp.text).FontSize(textSize(max(10.5, size-1.5))).Mono().Color(baseColor).Ellipsis()
						})
					case mdSpanMention:
						ui.Row().MaxWidth(inlineMaxW).PadSides(1, 5, 1, 5).Radius(4).
							Background(u.palette.selected).Children(func() {
							ui.Text(sp.text).FontSize(textSize(max(11, size-0.5))).
								Weight(gfx.WeightSemibold).Color(u.palette.selectedText).Ellipsis()
						})
					case mdSpanLink:
						ui.Key(strconv.Itoa(si))
						ui.Part("md-link")
						linkBox := ui.Row().MaxWidth(inlineMaxW).PadSides(0, 2, 0, 2).Radius(3).Gap(3).Items(ui.Center).
							Hover(ui.Look{}.Background(u.palette.hover)).
							HitWith(gfx.ID{}, sp.text, gfx.HitOptions{
								Role:   gfx.RoleLink,
								Cursor: gfx.PointerCursorHand,
								Hint:   i18n.T("在浏览器中打开"),
							}).Children(func() {
							ui.Text(sp.text).FontSize(textSize(size)).LineHeight(textSize(lineH)).
								Weight(gfx.WeightMedium).Color(u.palette.selectedText).Ellipsis()
							ui.Icon(ExternalLink).Size(11, 11).Color(u.palette.selectedText).Shrink(0)
						})
						if linkBox.Clicked() {
							u.openRobotExternalURL(ui.Canvas(), sp.url)
						}
					default:
						box := ui.Wrap(sp.text).FontSize(textSize(size)).LineHeight(textSize(lineH)).Color(baseColor)
						if baseWeight > 0 {
							box.Weight(baseWeight)
						}
					}
				}
			})
		}
	})
}

func splitMarkdownSpanLines(spans []mdSpan) [][]mdSpan {
	var lines [][]mdSpan
	var current []mdSpan
	for _, sp := range spans {
		if sp.kind != mdSpanText || !strings.Contains(sp.text, "\n") {
			current = append(current, sp)
			continue
		}
		parts := strings.Split(sp.text, "\n")
		for idx, part := range parts {
			if part != "" {
				current = append(current, mdSpan{kind: mdSpanText, text: part})
			}
			if idx < len(parts)-1 {
				lines = append(lines, current)
				current = nil
			}
		}
	}
	if len(current) > 0 || len(lines) == 0 {
		lines = append(lines, current)
	}
	return lines
}

func (u *UI) openRobotExternalURL(canvas *gfx.Canvas, rawURL string) {
	if !isSafeRobotHTTPURL(rawURL) || canvas == nil {
		return
	}
	openLink(canvas, rawURL, func(report func()) { u.postUI(report) }, func(err error) {
		u.showToast(i18n.T("无法打开链接"), err.Error(), components.ToastError)
	})
}
