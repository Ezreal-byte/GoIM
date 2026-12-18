// Package pinyin maps Chinese names to their pinyin initials so a search for
// "zs" finds 张三. The table covers the CJK Unified Ideographs block and is
// generated from Unihan by ./gen.
package pinyin

import (
	_ "embed"
	"strings"
	"unicode"
)

//go:generate go run ./gen -unihan Unihan_Readings.txt -o initials.bin

//go:embed initials.bin
var initials string

const firstHan, lastHan = 0x4E00, 0x9FFF

// surnames gives the reading used when these characters start a name, where
// it differs from the character's most common reading.
var surnames = map[rune]byte{
	'单': 's', '曾': 'z', '解': 'x', '仇': 'q', '区': 'o', '朴': 'p', '查': 'z',
	'乐': 'y', '尉': 'y', '覃': 'q', '缪': 'm', '盖': 'g', '种': 'c', '繁': 'p',
	'翟': 'z', '秘': 'b', '员': 'y', '万': 'w', '黑': 'h', '重': 'c', '长': 'c',
	'沈': 's', '燕': 'y', '那': 'n', '任': 'r', '华': 'h', '阚': 'k', '句': 'g',
	'藏': 'z', '宁': 'n', '尹': 'y', '贲': 'b', '晟': 'c', '召': 's', '洗': 'x',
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
				letter = surname
			}
		}
		if letter != 0 {
			out.WriteByte(letter)
			first = false
		}
	}
	return out.String()
}

// Matches reports whether query is a run of initials in text, for example "zs"
// or "s" in 张三. Only ASCII-letter queries are considered, and the query must
// have at least one letter, so it never matches a typed IP address or Chinese
// text, which the caller compares directly.
func Matches(text, query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return false
	}
	letters := false
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch {
		case c >= 'a' && c <= 'z':
			letters = true
		case c >= '0' && c <= '9':
		default:
			return false
		}
	}
	if !letters || !hasHan(text) {
		return false
	}
	return strings.Contains(Initials(text), query)
}

func hasHan(text string) bool {
	for _, r := range text {
		if r >= firstHan && r <= lastHan {
			return true
		}
	}
	return false
}
