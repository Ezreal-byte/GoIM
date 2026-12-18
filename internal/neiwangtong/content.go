package neiwangtong

import (
	"encoding/json"
	"net/url"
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
	text  string
	link  bool
	image *ChatImageRef
	file  *GroupFileRef
	known bool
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
		return chatEntry{text: text, known: true}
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
	return chatEntry{text: text, known: true}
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

// linkEntry unwraps a link fragment and its immediate value object. A target
// field wins over the visible label in v, so a label never replaces the URL.
func linkEntry(value json.RawMessage, explicit bool) chatEntry {
	for range 2 {
		var fragment map[string]json.RawMessage
		if json.Unmarshal(value, &fragment) != nil {
			break
		}
		key := "v"
		if _, ok := fragment["target"]; ok {
			key = "target"
		}
		for _, link := range linkKeys {
			if _, ok := fragment[link]; ok {
				key = link
				break
			}
		}
		var kind string
		if raw, ok := fragment["t"]; ok {
			_ = json.Unmarshal(raw, &kind)
		}
		explicit = explicit || isLinkKey(key) || isLinkKey(kind)
		value = fragment[key]
	}
	var address string
	if json.Unmarshal(value, &address) != nil {
		return chatEntry{}
	}
	if address, ok := webAddress(address); ok {
		return chatEntry{text: address, link: true, known: true}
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
	if name == "nl" || name == "br" || name == "\n" {
		return "\n"
	}
	return ""
}

// spaceLink keeps a link apart from the surrounding words, so the desktop's
// link detection sees the same URL the sender meant.
func spaceLink(previous string, previousLink bool, value string, link bool) string {
	if previous == "" || value == "" {
		return value
	}
	first, _ := utf8.DecodeRuneInString(value)
	last, _ := utf8.DecodeLastRuneInString(previous)
	if unicode.IsSpace(first) || unicode.IsSpace(last) {
		return value
	}
	if previousLink && !strings.ContainsRune("，。！？；：、", first) || link && last < utf8.RuneSelf {
		return " " + value
	}
	return value
}
