package neiwangtong

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Stock 3.4.3055 sends its built-in set as numeric feihu image references
// starting at 1251, or as bare GIF filenames (101.gif..261.gif and the 15
// extended built-in filenames 2001.gif..2017.gif). Render the same meaning
// using GoIM's own Unicode text; no proprietary GIF assets are bundled with
// the adapter.
var stockEmoticons = [84]string{
	"🙂", "😆", "😄", "😛", "😁", "😢", "😊", "😫", "😓", "😭", "😴", "💪",
	"😎", "❓", "😵", "👋", "😂", "👏", "😌", "[抽烟]", "😣", "🙁", "😞", "😤",
	"😠", "😡", "[衰]", "🥺", "😮", "🤐", "😒", "🤑", "😬", "🥶", "🤮", "👎",
	"🔎", "😍", "[抠鼻子]", "🤔", "😏", "🧐", "😿", "🤝", "👌", "🙌", "👍", "🍚",
	"🎂", "🍷", "🏀", "🎁", "✉️", "☕", "💡", "☎️", "📱", "🎵", "💡", "🕒",
	"☀️", "🌙", "🌧️", "⚡", "🌈", "❄️", "☂️", "🚗", "🍎", "🍉", "🍌", "🍓",
	"🍇", "🍰", "🥤", "🍬", "🍦", "🧃", "👩", "👨", "⚽", "🏸", "🎉", "💩",
}

// Bare filenames used by some stock 3.4.3055 paths for the same 84 built-in
// slots, aligned 1:1 with stockEmoticons[0..83].
var stockOriginalFiles = [84]string{
	"101.gif", "102.gif", "103.gif", "104.gif", "105.gif", "106.gif",
	"107.gif", "108.gif", "109.gif", "110.gif", "111.gif", "112.gif",
	"113.gif", "114.gif", "115.gif", "116.gif", "201.gif", "202.gif",
	"203.gif", "204.gif", "205.gif", "206.gif", "207.gif", "208.gif",
	"209.gif", "210.gif", "211.gif", "212.gif", "213.gif", "214.gif",
	"215.gif", "216.gif", "217.gif", "218.gif", "219.gif", "220.gif",
	"221.gif", "222.gif", "223.gif", "224.gif", "225.gif", "226.gif",
	"261.gif", "117.gif", "118.gif", "119.gif", "120.gif", "121.gif",
	"122.gif", "123.gif", "124.gif", "125.gif", "126.gif", "127.gif",
	"128.gif", "129.gif", "130.gif", "131.gif", "132.gif", "133.gif",
	"228.gif", "229.gif", "230.gif", "231.gif", "232.gif", "233.gif",
	"234.gif", "235.gif", "236.gif", "237.gif", "238.gif", "239.gif",
	"240.gif", "241.gif", "242.gif", "243.gif", "244.gif", "245.gif",
	"246.gif", "247.gif", "248.gif", "249.gif", "250.gif", "251.gif",
}

type stockExtendedEmoticon struct {
	file string
	text string
}

// Extended built-in animated emoticon filenames supported by stock 3.4.3055.
// Mapped purely to neutral Unicode emoji plus generic Chinese semantics.
var stockExtendedEmoticons = [...]stockExtendedEmoticon{
	{file: "2001.gif", text: "😤[小作]"},
	{file: "2002.gif", text: "🤭[偷笑]"},
	{file: "2003.gif", text: "😒[不屑]"},
	{file: "2004.gif", text: "😜[鬼脸]"},
	{file: "2005.gif", text: "🥺[可怜]"},
	{file: "2006.gif", text: "😱[吃惊]"},
	{file: "2007.gif", text: "😭[伤心]"},
	{file: "2008.gif", text: "😄[大笑]"},
	{file: "2009.gif", text: "😡[怒]"},
	{file: "2010.gif", text: "😏[得意]"},
	{file: "2011.gif", text: "💪[加油]"},
	{file: "2012.gif", text: "👋[欢迎]"},
	{file: "2014.gif", text: "😘[亲亲]"},
	{file: "2016.gif", text: "🙏[谢谢]"},
	{file: "2017.gif", text: "🎉[儿童节]"},
}

// Outgoing-only aliases mapping common GoIM picker emojis to the closest
// stock 3.4.3055 built-in emoticon so Windows stock clients render native
// graphics instead of missing-glyph tofu boxes.
type stockSendAlias struct {
	emoji string
	wire  string
}

var stockSendAliases = [...]stockSendAlias{
	// Direct bare matches for extended built-in emoticons.
	{"🤭", "2002.gif"},
	{"😜", "2004.gif"},
	{"😱", "2006.gif"},
	{"😘", "2014.gif"},
	{"🙏", "2016.gif"},
	// Closest stock built-in equivalents for common GoIM picker emojis.
	{"😀", "1253"},     // 😄
	{"😃", "1253"},     // 😄
	{"😅", "1259"},     // 😓
	{"😉", "1251"},     // 🙂
	{"🤩", "1288"},     // 😍
	{"😐", "1281"},     // 😒
	{"🤯", "1279"},     // 😮
	{"🥳", "1333"},     // 🎉
	{"🥴", "1265"},     // 😵
	{"😕", "1264"},     // ❓
	{"😟", "1273"},     // 😞
	{"😔", "1273"},     // 😞
	{"😳", "1257"},     // 😊
	{"😰", "1259"},     // 😓
	{"😩", "1258"},     // 😫
	{"🥱", "1261"},     // 😴
	{"🤫", "1280"},     // 🤐
	{"🙄", "1281"},     // 😒
	{"🤨", "1290"},     // 🤔
	{"🤓", "1292"},     // 🧐
	{"🤬", "1276"},     // 😡
	{"😋", "1254"},     // 😛
	{"🤪", "2004.gif"}, // 😜[鬼脸]
	{"😇", "1257"},     // 😊
	{"🤗", "1257"},     // 😊
	{"🥰", "1288"},     // 😍
	{"🥲", "1256"},     // 😢
	{"🤣", "1267"},     // 😂
}

// Text fallbacks for GoIM picker emojis that have no built-in graphic in stock
// 3.4.3055. Used only when sending to a non-GoIM stock client so Windows renders
// readable Chinese labels instead of missing-glyph tofu boxes.
type stockTextFallback struct {
	emoji string
	label string
}

var stockTextFallbacks = [...]stockTextFallback{
	{"🥵", "[好热]"},
	{"😷", "[戴口罩]"},
	{"🤕", "[受伤]"},
	{"🤧", "[打喷嚏]"},
	{"🫡", "[敬礼]"},
	{"😺", "[猫猫]"},
	{"❤️", "[爱心]"},
	{"🌹", "[玫瑰]"},
	{"✨", "[闪闪发光]"},
	{"🤦", "[捂脸]"},
	{"😹", "[猫猫笑哭]"},
	{"💀", "[骷髅]"},
	{"💣", "[炸弹]"},
}

var stockFileToText = buildStockFileToText()

func buildStockFileToText() map[string]string {
	m := make(map[string]string, len(stockOriginalFiles)+len(stockExtendedEmoticons))
	for i, name := range stockOriginalFiles {
		m[name] = stockEmoticons[i]
	}
	for _, ext := range stockExtendedEmoticons {
		m[ext.file] = ext.text
	}
	return m
}

func parseStockEmoticon(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.Contains(trimmed, "|") {
		return "", false
	}
	if text, ok := stockFileToText[strings.ToLower(trimmed)]; ok {
		return text, true
	}
	id, err := strconv.ParseUint(trimmed, 10, 32)
	if err != nil || id == 0 {
		return "", false
	}
	if id >= 1251 && id < 1251+uint64(len(stockEmoticons)) {
		return stockEmoticons[id-1251], true
	}
	return "[内网通表情 " + strconv.FormatUint(id, 10) + "]", true
}

func nativeTextParts(text string) []MsgDataTxt {
	return nativeTextPartsForPeer(text, false)
}

func nativeTextPartsForPeer(text string, mapStockAliases bool) []MsgDataTxt {
	parts := make([]MsgDataTxt, 0, 4)
	var plain strings.Builder
	flushPlain := func() {
		if plain.Len() > 0 {
			parts = append(parts, MsgDataTxt{Txt: &MsgTxt{T: "normal", V: plain.String()}})
			plain.Reset()
		}
	}
	for at := 0; at < len(text); {
		wireValue := ""
		length := 0
		for _, ext := range stockExtendedEmoticons {
			if len(ext.text) > length && strings.HasPrefix(text[at:], ext.text) {
				wireValue, length = ext.file, len(ext.text)
			}
		}
		for i, value := range stockEmoticons {
			if !strings.HasPrefix(value, "[") && len(value) > length && strings.HasPrefix(text[at:], value) {
				wireValue, length = strconv.Itoa(1251+i), len(value)
			}
		}
		if length == 0 && mapStockAliases {
			for _, alias := range stockSendAliases {
				if len(alias.emoji) > length && strings.HasPrefix(text[at:], alias.emoji) {
					wireValue, length = alias.wire, len(alias.emoji)
				}
			}
		}
		if length == 0 {
			if mapStockAliases {
				matched := false
				for _, fb := range stockTextFallbacks {
					if strings.HasPrefix(text[at:], fb.emoji) {
						plain.WriteString(fb.label)
						at += len(fb.emoji)
						matched = true
						break
					}
				}
				if matched {
					continue
				}
			}
			r, size := utf8.DecodeRuneInString(text[at:])
			plain.WriteRune(r)
			at += size
			continue
		}
		flushPlain()
		parts = append(parts, MsgDataTxt{Img: &MsgTxt{T: "feihu", V: wireValue}})
		at += length
		if len(parts) >= 62 {
			// Preserve the complete text even for messages with many emoji.
			plain.WriteString(text[at:])
			break
		}
	}
	flushPlain()
	if len(parts) == 0 {
		parts = append(parts, MsgDataTxt{Txt: &MsgTxt{T: "normal", V: ""}})
	}
	return parts
}
