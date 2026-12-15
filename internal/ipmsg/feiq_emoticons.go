package ipmsg

import (
	"sort"
	"strings"
)

type feiqEmoticon struct {
	code    string
	unicode string
}

// Built-in FeiQ 2013 (3.0.0.2) emoticon codes extracted from stock binary,
// mapped bidirectionally to standard Unicode emoji.
var feiqEmoticonTable = []feiqEmoticon{
	{"/:)", "😊"},
	{"/:D", "😄"},
	{"/:P", "😜"},
	{"/:'(", "😢"},
	{"/:(", "😔"},
	{"/:O", "😮"},
	{"/:@", "😡"},
	{"/:-|", "😐"},
	{"/:Z", "😴"},
	{"/:X", "🤐"},
	{"/:$", "😳"},
	{"/:+", "😃"},
	{"/:#", "😤"},
	{"/:Q", "😵"},
	{"/:T", "🤮"},
	{"/;P", "😉"},
	{"/;-D", "😁"},
	{"/;d", "🤩"},
	{"/;o", "😯"},
	{"/:g", "😋"},
	{"/|-)", "🥱"},
	{"/:!", "😱"},
	{"/:L", "😓"},
	{"/:>", "😏"},
	{"/:8", "🤓"},
	{"/;?", "🤔"},
	{"/:-S", "😖"},
	{"/:bye", "👋"},
	{"/:strong", "👍"},
	{"/;weak", "👎"},
	{"/:sayok", "👌"},
	{"/:sayno", "🙅"},
	{"/:aini", "🤟"},
	{"/:quantou", "✊"},
	{"/:baoquan", "🙏"},
	{"/:applause", "👏"},
	{"/:hug", "🤗"},
	{"/:kiss", "😘"},
	{"/:heart", "❤️"},
	{"/:break", "💔"},
	{"/:rose", "🌹"},
	{"/:fade", "🥀"},
	{"/:love", "😍"},
	{"/:huaixiao", "😈"},
	{"/:yinxian", "😏"},
	{"/:qinqin", "😙"},
	{"/:xiaren", "😨"},
	{"/:kelin", "🥺"},
	{"/:kcry", "😭"},
	{"/:yawn", "🥱"},
	{"/:csweat", "😅"},
	{"/:lenhan", "😰"},
	{"/:snooty", "🙄"},
	{"/:chagrin", "😞"},
	{"/:chajin", "👎"},
	{"/:sun", "☀️"},
	{"/:moon", "🌙"},
	{"/:coffee", "☕"},
	{"/:cake", "🎂"},
	{"/:eat", "🍚"},
	{"/:pill", "💊"},
	{"/:bomb", "💣"},
	{"/:dao", "🔪"},
	{"/:caidao", "🔪"},
	{"/:shit", "💩"},
	{"/:music", "🎵"},
	{"/:footb", "⚽"},
	{"/:basketball", "🏀"},
	{"/:pingpong", "🏓"},
	{"/;gift", "🎁"},
	{"/:cup", "🍺"},
	{"/:dog", "🐶"},
	{"/:cat", "🐱"},
	{"/:pig", "🐷"},
	{"/:phone", "📞"},
	{"/:mail", "📧"},
	{"/:time", "⏰"},
	{"/:tv", "📺"},
	{"/:share", "🤝"},
	{"/:xig", "🍉"},
	{"/:jump", "🤸"},
	{"/:shake", "😵‍💫"},
}

var (
	feiqToUnicodeReplacer *strings.Replacer
	unicodeToFeiQReplacer *strings.Replacer
)

func init() {
	// Sort longer codes first so prefixes like "/:(" don't shadow longer codes.
	sorted := append([]feiqEmoticon(nil), feiqEmoticonTable...)
	sort.Slice(sorted, func(i, j int) bool {
		if len(sorted[i].code) != len(sorted[j].code) {
			return len(sorted[i].code) > len(sorted[j].code)
		}
		return sorted[i].code < sorted[j].code
	})
	toUni := make([]string, 0, len(sorted)*2)
	for _, item := range sorted {
		toUni = append(toUni, item.code, item.unicode)
	}
	feiqToUnicodeReplacer = strings.NewReplacer(toUni...)

	seenUni := make(map[string]bool, len(feiqEmoticonTable))
	toFeiQ := make([]string, 0, len(feiqEmoticonTable)*2)
	for _, item := range feiqEmoticonTable {
		if seenUni[item.unicode] {
			continue
		}
		seenUni[item.unicode] = true
		toFeiQ = append(toFeiQ, item.unicode, item.code)
	}
	unicodeToFeiQReplacer = strings.NewReplacer(toFeiQ...)
}

// FeiQEmoticonsToUnicode converts FeiQ built-in emoticon codes to Unicode emoji.
func FeiQEmoticonsToUnicode(text string) string {
	if !strings.Contains(text, "/") {
		return text
	}
	return feiqToUnicodeReplacer.Replace(text)
}

// UnicodeToFeiQEmoticons converts common Unicode emoji to FeiQ built-in codes
// so FeiQ 2013 displays graphical emoticons instead of GBK question marks.
func UnicodeToFeiQEmoticons(text string) string {
	return unicodeToFeiQReplacer.Replace(text)
}
