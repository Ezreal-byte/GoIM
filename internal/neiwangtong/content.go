package neiwangtong

import (
	"encoding/json"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// UnsupportedContent replaces a message part this client cannot show, so the
// rest of the message still arrives in its original order.
const UnsupportedContent = "[暂不支持的消息内容]"

const maxLinkLength = 2048

// linkKeys are the link fragment names used by the original client and its
// older releases. Only these fields are read as links; other metadata is never
// searched for web addresses.
var linkKeys = [...]string{"href", "url", "lnk", "link", "hyperlink"}

type chatEntry struct {
	text           string
	linkFragment   bool
	targetReplaced bool
	rawText        bool
	image          *ChatImageRef
	file           *GroupFileRef
	known          bool
}

// readChatEntry reads one dt item. An item it cannot interpret returns
// known=false, which the caller shows as UnsupportedContent.
func readChatEntry(raw json.RawMessage, hasFile bool) chatEntry {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return chatEntry{}
	}
	if value, ok := fields["img"]; ok {
		var img MsgTxt
		if json.Unmarshal(value, &img) != nil || img.T != "feihu" {
			return chatEntry{}
		}
		if ref, ok := parseChatImageRef(img.V); ok {
			return chatEntry{image: &ref, known: true}
		}
		if text, ok := parseStockEmoticon(img.V); ok {
			return chatEntry{text: text, known: true}
		}
		return chatEntry{}
	}
	if value, ok := fields["file2"]; ok {
		var wire chatFileWire
		if !hasFile || json.Unmarshal(value, &wire) != nil {
			return chatEntry{known: true}
		}
		if ref, ok := wire.reference(); ok {
			return chatEntry{file: &ref, known: true}
		}
		return chatEntry{known: true}
	}
	if _, ok := fields["retrieve"]; ok {
		return chatEntry{known: true}
	}
	if _, ok := fields["file"]; ok {
		return chatEntry{}
	}
	for _, key := range linkKeys {
		if value, ok := fields[key]; ok {
			return linkEntry(value, true)
		}
	}
	value, ok := fields["txt"]
	if !ok {
		value, ok = fields["text"]
	}
	if ok {
		return textEntry(value, hasFile)
	}
	if value, ok := fields["fmt"]; ok {
		return chatEntry{text: formatBreak(value), known: true}
	}
	if _, ok := fields["nl"]; ok {
		return chatEntry{text: "\n", known: true}
	}
	if _, ok := fields["br"]; ok {
		return chatEntry{text: "\n", known: true}
	}
	return chatEntry{}
}

func textEntry(value json.RawMessage, hasFile bool) chatEntry {
	var text string
	if json.Unmarshal(value, &text) == nil {
		return chatEntry{text: text, rawText: true, known: true}
	}
	var fragment map[string]json.RawMessage
	if json.Unmarshal(value, &fragment) != nil {
		return chatEntry{}
	}
	kind := "normal"
	if raw, ok := fragment["t"]; ok && json.Unmarshal(raw, &kind) != nil {
		return chatEntry{}
	}
	if kind == "compatible" && hasFile {
		return chatEntry{known: true}
	}
	if hasLinkField(fragment) || !plainTextKind(kind) {
		return linkEntry(value, isLinkKey(kind))
	}
	if json.Unmarshal(fragment["v"], &text) != nil {
		return chatEntry{}
	}
	return chatEntry{text: text, rawText: true, known: true}
}

func plainTextKind(kind string) bool {
	return kind == "normal" || kind == "compatible" || kind == "sys" || kind == "md"
}

func isLinkKey(key string) bool {
	for _, link := range linkKeys {
		if key == link {
			return true
		}
	}
	return false
}

func hasLinkField(fragment map[string]json.RawMessage) bool {
	if _, ok := fragment["target"]; ok {
		return true
	}
	for _, key := range linkKeys {
		if _, ok := fragment[key]; ok {
			return true
		}
	}
	return false
}

// linkEntry unwraps a link fragment and its immediate value object. A non-empty
// target field wins over the visible label in v, so a label never replaces an
// explicit URL target.
func linkEntry(value json.RawMessage, explicit bool) chatEntry {
	var fallback json.RawMessage
	var fromTarget bool
	for range 2 {
		var fragment map[string]json.RawMessage
		if json.Unmarshal(value, &fragment) != nil {
			break
		}
		key := "v"
		fromTarget = false
		if _, ok := fragment["target"]; ok {
			key = "target"
			fromTarget = true
			if v, ok := fragment["v"]; ok {
				fallback = v
			}
		}
		for _, link := range linkKeys {
			if _, ok := fragment[link]; ok && !fromTarget {
				key = link
				fromTarget = true
				fallback = fragment["v"]
				break
			}
		}
		var kind string
		if raw, ok := fragment["t"]; ok {
			_ = json.Unmarshal(raw, &kind)
		}
		explicit = explicit || key == "target" || isLinkKey(key) || isLinkKey(kind)
		value = fragment[key]
	}
	var address string
	var targetReplaced bool
	trimmedRaw := strings.TrimSpace(string(value))
	if fromTarget && trimmedRaw == "null" {
		if len(fallback) == 0 || json.Unmarshal(fallback, &address) != nil {
			return chatEntry{}
		}
	} else {
		if json.Unmarshal(value, &address) != nil {
			return chatEntry{}
		}
		if strings.TrimSpace(address) == "" {
			if !fromTarget || len(fallback) == 0 || json.Unmarshal(fallback, &address) != nil {
				return chatEntry{}
			}
		} else if fromTarget && len(fallback) > 0 {
			var label string
			if json.Unmarshal(fallback, &label) == nil && strings.TrimSpace(label) != "" &&
				strings.TrimSpace(label) != strings.TrimSpace(address) {
				targetReplaced = true
			}
		}
	}
	if address, ok := webAddress(address); ok {
		return chatEntry{text: address, linkFragment: true, targetReplaced: targetReplaced, known: true}
	}
	if explicit {
		if address, ok := plainAddress(address); ok {
			return chatEntry{text: address, linkFragment: true, targetReplaced: targetReplaced, known: true}
		}
	}
	return chatEntry{}
}

// webAddress accepts only a complete http or https URL. Anything else, including
// bare host names, is not turned into a link.
func webAddress(value string) (string, bool) {
	address := strings.TrimSpace(value)
	if address == "" || len(address) > maxLinkLength || !utf8.ValidString(address) {
		return "", false
	}
	lower := strings.ToLower(address)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return "", false
	}
	for _, r := range address {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`<>"\`, r) {
			return "", false
		}
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Hostname() == "" || parsed.Port() == "0" {
		return "", false
	}
	return address, true
}

// plainAddress accepts scheme-less host/IP addresses (such as 192.168.10.1:8080,
// [::1]:8080, www.example.com, or example.com/path) that the original client
// auto-wraps as explicit link fragments. Non-HTTP schemes such as javascript:,
// vbscript:, file:, or data: are rejected.
func plainAddress(value string) (string, bool) {
	address := strings.TrimSpace(value)
	if address == "" || len(address) > maxLinkLength || !utf8.ValidString(address) {
		return "", false
	}
	for _, r := range address {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`<>"\`, r) {
			return "", false
		}
	}
	authority := address
	if cut := strings.IndexAny(address, "/?#"); cut >= 0 {
		authority = address[:cut]
	}
	if authority == "" {
		return "", false
	}
	if strings.ContainsRune(authority, ':') {
		if ap, err := netip.ParseAddrPort(authority); err == nil {
			if ap.Port() == 0 {
				return "", false
			}
			// Reject leading zeros on explicit ports such as 192.168.10.1:080.
			if _, portText, err := net.SplitHostPort(authority); err != nil || !validPlainPort(portText) {
				return "", false
			}
			return address, true
		}
		if strings.HasPrefix(authority, "[") && strings.HasSuffix(authority, "]") {
			if addr, err := netip.ParseAddr(authority[1 : len(authority)-1]); err == nil && addr.Is6() {
				return address, true
			}
			return "", false
		}
		if addr, err := netip.ParseAddr(authority); err == nil && addr.Is6() && authority == address {
			return address, true
		}
		host, portText, err := net.SplitHostPort(authority)
		if err != nil || !validPlainPort(portText) || isUnsafeSchemeName(host) || !validPlainHost(host, true) {
			return "", false
		}
		return address, true
	}
	if _, err := netip.ParseAddr(authority); err == nil {
		return address, true
	}
	if !validPlainHost(authority, false) {
		return "", false
	}
	return address, true
}

func isUnsafeSchemeName(host string) bool {
	switch strings.ToLower(host) {
	case "javascript", "vbscript", "data", "file", "about", "blob", "tel", "mailto":
		return true
	default:
		return false
	}
}

func validPlainPort(portText string) bool {
	if portText == "" || len(portText) > 5 || portText[0] == '0' {
		return false
	}
	for i := range len(portText) {
		if portText[i] < '0' || portText[i] > '9' {
			return false
		}
	}
	port, err := strconv.Atoi(portText)
	return err == nil && port >= 1 && port <= 65535
}

func validPlainHost(host string, allowSingleLabel bool) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if !allowSingleLabel && !strings.ContainsRune(host, '.') {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := range len(label) {
			c := label[i]
			if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	// Multi-label non-IP domains must have a TLD containing at least one ASCII letter,
	// rejecting bogus dotted-decimal values like 999.999.999.999 or version numbers like 1.2.
	if len(labels) > 1 {
		tld := labels[len(labels)-1]
		hasLetter := false
		for i := range len(tld) {
			c := tld[i]
			if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' {
				hasLetter = true
				break
			}
		}
		if !hasLetter {
			return false
		}
	}
	return true
}

func formatBreak(value json.RawMessage) string {
	var name string
	if json.Unmarshal(value, &name) != nil {
		var fragment struct{ T, V string }
		if json.Unmarshal(value, &fragment) != nil {
			return ""
		}
		name = fragment.T
		if name == "" {
			name = fragment.V
		}
	}
	if name == "nl" || name == "br" || name == "\n" || name == "\r" || name == "\r\n" {
		return "\n"
	}
	return ""
}

// normalizeNativeLineEndings converts Windows CRLF, bare CR (U+000D, emitted by
// stock RichEdit), RichEdit soft breaks (VT U+000B), form feed (U+000C), and
// Unicode line/paragraph separators (U+0085, U+2028, U+2029) into LF so chat
// bubbles split every line identically to DirectWrite/CoreText/Pango.
func normalizeNativeLineEndings(s string) string {
	if !strings.ContainsAny(s, "\r\v\f\u0085\u2028\u2029") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\v", "\n")
	s = strings.ReplaceAll(s, "\f", "\n")
	s = strings.ReplaceAll(s, "\u0085", "\n")
	s = strings.ReplaceAll(s, "\u2028", "\n")
	return strings.ReplaceAll(s, "\u2029", "\n")
}

// spaceLink separates adjacent link fragments (including scheme-less addresses),
// links adjacent to a synthesized placeholder (UnsupportedContent), or a
// hyperlink whose explicit target replaced a distinct visible label before
// following text. It never injects a space between a normal link fragment and
// adjacent message text: stock Neiwangtong preserves spaces inside its txt runs
// and splits custom intranet TLDs (such as .ccdcpro) into a lnk fragment
// ("...cc") followed immediately by a txt remainder ("dcpro:9080/").
func spaceLink(previous string, previousLink, previousSynthetic, previousTargetReplaced bool, value string, link, synthetic bool) string {
	if previous == "" || value == "" {
		return value
	}
	first, _ := utf8.DecodeRuneInString(value)
	last, _ := utf8.DecodeLastRuneInString(previous)
	if unicode.IsSpace(first) || unicode.IsSpace(last) {
		return value
	}
	if previousLink && (link || synthetic) {
		return " " + value
	}
	if previousSynthetic && link {
		return " " + value
	}
	if previousTargetReplaced && !strings.ContainsRune("，。！？；：、.,!?;:)]}>”’", first) {
		return " " + value
	}
	return value
}
