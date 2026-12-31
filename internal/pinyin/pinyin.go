// Package pinyin maps Chinese names to their pinyin so a search for "zs",
// "zhangsan" or "zhang三" finds 张三. The tables cover the CJK Unified
// Ideographs block and are generated from Unihan by ./gen.
package pinyin

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"io"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

//go:generate go run ./gen -unihan Unihan_Readings.txt -o initials.bin -syllables syllables_data.go

//go:embed initials.bin
var initials string

const firstHan, lastHan = 0x4E00, 0x9FFF

// syllableTable is the decoded syllable dictionary plus the per-code point
// index into it, built once on first use.
type syllableData struct {
	dictionary []string
	index      []uint16
}

var syllableTable = sync.OnceValue(func() syllableData {
	compressed, err := base64.StdEncoding.DecodeString(syllablesData)
	if err != nil {
		panic(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		panic(err)
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		panic(err)
	}
	data := string(raw)
	count := int(binary.LittleEndian.Uint16([]byte(data[:2])))
	data = data[2:]
	dictionary := make([]string, count)
	for i := range dictionary {
		length := int(data[0])
		dictionary[i] = data[1 : 1+length]
		data = data[1+length:]
	}
	index := make([]uint16, len(data)/2)
	for i := range index {
		index[i] = binary.LittleEndian.Uint16([]byte(data[2*i:]))
	}
	return syllableData{dictionary, index}
})

// surnames gives the surname reading used when these characters start a name.
// The value is the full syllable; its first letter is the surname initial,
// which is kept stable for initials search.
var surnames = map[rune]string{
	'单': "shan", '曾': "zeng", '解': "xie", '仇': "qiu", '区': "ou",
	'朴': "piao", '查': "zha", '乐': "yue", '尉': "yu", '覃': "qin",
	'缪': "miao", '盖': "ge", '种': "chong", '繁': "po", '翟': "zhai",
	'秘': "bi", '员': "yun", '万': "wan", '黑': "he", '重': "chong",
	'长': "chang", '沈': "shen", '燕': "yan", '那': "na", '任': "ren",
	'华': "hua", '阚': "kan", '句': "gou", '藏': "zang", '宁': "ning",
	'尹': "yin", '贲': "ben", '晟': "cheng", '召': "shao", '洗': "xian",
}

// polyphones gives extra common readings for characters that appear inside
// names and group titles, beyond the most common reading in the table.
var polyphones = map[rune][]string{
	'长': {"chang"}, '重': {"chong"}, '乐': {"yue"}, '行': {"hang"},
	'发': {"fa"}, '朝': {"zhao"}, '还': {"huan"}, '都': {"du"},
	'少': {"shao"}, '空': {"kong"}, '藏': {"zang"}, '华': {"hua"},
	'宁': {"ning"}, '任': {"ren"}, '那': {"na"}, '燕': {"yan"},
	'曾': {"zeng"}, '单': {"shan", "chan"}, '解': {"xie"}, '查': {"zha"},
	'盖': {"ge"}, '区': {"ou"}, '仇': {"qiu"}, '朴': {"piao"},
	'翟': {"zhai"}, '尉': {"yu"}, '覃': {"qin"}, '缪': {"miao"},
	'种': {"chong"}, '繁': {"po"}, '秘': {"bi"}, '员': {"yun"},
	'万': {"mo"}, '黑': {"he"}, '沈': {"chen"}, '阚': {"kan"},
	'句': {"gou"}, '尹': {"yin"}, '贲': {"ben"}, '晟': {"sheng"},
	'召': {"shao"}, '洗': {"xian"},
}

// Initial returns the lower-case pinyin initial of a Han character, the
// lower-cased letter or digit itself for ASCII, and 0 otherwise.
func Initial(r rune) byte {
	switch {
	case r >= firstHan && r <= lastHan:
		return initials[r-firstHan]
	case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
		return byte(unicode.ToLower(r))
	}
	return 0
}

// Syllable returns the toneless full pinyin of a Han character's most common
// reading, for example "zhang" for 张, or "" when it has none. The letter ü
// is written v, as users type it.
func Syllable(r rune) string {
	if r < firstHan || r > lastHan {
		return ""
	}
	table := syllableTable()
	if entry := table.index[r-firstHan]; entry != 0 {
		return table.dictionary[entry-1]
	}
	return ""
}

// Initials returns the initials of text in order, for example "zs" for 张三 and
// "lwork" for 李work. The first character of the text uses its surname reading.
// Characters without an initial are skipped; ASCII words keep every letter so
// a mixed name still matches what the user types.
func Initials(text string) string {
	var out strings.Builder
	first := true
	for _, r := range text {
		letter := Initial(r)
		if first && letter != 0 {
			if surname, ok := surnames[r]; ok {
				letter = surname[0]
			}
		}
		if letter != 0 {
			out.WriteByte(letter)
			first = false
		}
	}
	return out.String()
}

// unit is one searchable piece of a name: a Han character with its candidate
// syllables, or a run of ASCII letters and digits kept as typed.
type unit struct {
	han       rune // the character itself, for mixed queries like "zhang三"
	syllables []string
	literal   string // lower-cased ASCII run, "" for Han units
}

// unitsCache memoizes the units of each name seen, so a keystroke over
// hundreds of contacts does not redo the table lookups. Names are bounded by
// the contact list, so the cache stays small.
var unitsCache sync.Map // string -> []unit

func unitsOf(text string) []unit {
	if cached, ok := unitsCache.Load(text); ok {
		return cached.([]unit)
	}
	var units []unit
	var literal strings.Builder
	flush := func() {
		if literal.Len() > 0 {
			units = append(units, unit{literal: literal.String()})
			literal.Reset()
		}
	}
	first := true
	for _, r := range text {
		switch {
		case r >= firstHan && r <= lastHan:
			flush()
			units = append(units, unit{han: r, syllables: readings(r, first)})
			first = false
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			literal.WriteByte(byte(unicode.ToLower(r)))
			first = false
		default:
			flush()
		}
	}
	flush()
	unitsCache.Store(text, units)
	return units
}

// readings returns the candidate syllables of a character in a name: the
// most common reading, common polyphone readings, and, for a leading
// character, its surname reading. Both surname and common readings match,
// so 覃先生 is found by "qin" and by "tan"; Initials keeps using the surname
// reading alone, as before.
func readings(r rune, first bool) []string {
	var out []string
	add := func(syllable string) {
		if syllable != "" && !slices.Contains(out, syllable) {
			out = append(out, syllable)
		}
	}
	if first {
		add(surnames[r])
	}
	add(Syllable(r))
	for _, syllable := range polyphones[r] {
		add(syllable)
	}
	return out
}

// Matches reports whether query finds text by pinyin: initials ("zs"), full
// syllables ("zhangsan"), a syllable prefix ("zhangs"), or a mix of pinyin
// and Han characters ("zhang三", "张san"), all case-insensitive. The query
// may start and end anywhere in the name. A query with no ASCII letter never
// matches here, so a typed IP address or Chinese text is left to the caller's
// direct comparison.
func Matches(text, query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" || !hasHan(text) {
		return false
	}
	letters := false
	for _, r := range query {
		switch {
		case r >= 'a' && r <= 'z':
			letters = true
		case r >= '0' && r <= '9':
		case r >= firstHan && r <= lastHan:
		default:
			return false
		}
	}
	if !letters {
		return false
	}
	if strings.Contains(Initials(text), query) {
		return true
	}
	units := unitsOf(text)
	failed := make(map[[2]int]bool)
	for start := range units {
		if matchFrom(units, query, start, 0, failed) {
			return true
		}
	}
	return false
}

// matchFrom reports whether query[pos:] is consumed by consecutive units
// starting at units[start]. Each unit consumes a prefix of one of its
// syllables, the Han character itself, or a prefix of its ASCII literal; the
// last unit may be consumed partially, so "zhangs" matches 张三. Failed
// (start, pos) states are memoized so ambiguous readings cannot cause
// exponential backtracking.
func matchFrom(units []unit, query string, start, pos int, failed map[[2]int]bool) bool {
	if pos == len(query) {
		return true
	}
	if start >= len(units) {
		return false
	}
	key := [2]int{start, pos}
	if failed[key] {
		return false
	}
	u := units[start]
	matched := false
	if u.han != 0 {
		if r, size := utf8.DecodeRuneInString(query[pos:]); r == u.han {
			matched = matchFrom(units, query, start+1, pos+size, failed)
		}
		if !matched {
			for _, syllable := range u.syllables {
				for take := 1; take <= len(syllable) && pos+take <= len(query); take++ {
					if query[pos:pos+take] != syllable[:take] {
						break
					}
					// A lone initial before more query is the initials search
					// above, which uses the surname reading only; here it would
					// also match the common reading, so "dxx" must not find
					// 单雄信 even though "danxiongxin" does.
					if take == 1 && len(syllable) > 1 && len(query)-pos > 1 {
						continue
					}
					if matchFrom(units, query, start+1, pos+take, failed) {
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
		}
	} else {
		for take := 1; take <= len(u.literal) && pos+take <= len(query); take++ {
			if query[pos:pos+take] != u.literal[:take] {
				break
			}
			if matchFrom(units, query, start+1, pos+take, failed) {
				matched = true
				break
			}
		}
	}
	if !matched {
		failed[key] = true
	}
	return matched
}

func hasHan(text string) bool {
	for _, r := range text {
		if r >= firstHan && r <= lastHan {
			return true
		}
	}
	return false
}
