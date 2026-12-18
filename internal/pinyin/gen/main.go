// Command gen builds initials.bin from the Unicode Han database.
//
//	go run ./internal/pinyin/gen -unihan Unihan_Readings.txt -o internal/pinyin/initials.bin
//
// Unihan_Readings.txt is in Unihan.zip at
// https://www.unicode.org/Public/UCD/latest/ucd/. The output holds one byte per
// code point from U+4E00 to U+9FFF: the lower-case first letter of the
// character's most common Mandarin reading (kMandarin), or 0 when it has none.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const first, last = 0x4E00, 0x9FFF

func main() {
	source := flag.String("unihan", "Unihan_Readings.txt", "path to Unihan_Readings.txt")
	output := flag.String("o", "initials.bin", "output file")
	flag.Parse()
	file, err := os.Open(*source)
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()
	table := make([]byte, last-first+1)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) != 3 || fields[1] != "kMandarin" || !strings.HasPrefix(fields[0], "U+") {
			continue
		}
		var code int
		if _, err := fmt.Sscanf(fields[0], "U+%X", &code); err != nil || code < first || code > last {
			continue
		}
		reading := strings.Fields(fields[2])
		if len(reading) == 0 {
			continue
		}
		if letter := initial(reading[0]); letter != 0 {
			table[code-first] = letter
		}
	}
	if err := scanner.Err(); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*output, table, 0o644); err != nil {
		log.Fatal(err)
	}
}

// initial strips tone marks from a pinyin syllable and returns its first
// letter, so "ḿ" gives 'm' and "ài" gives 'a'.
func initial(syllable string) byte {
	for _, r := range norm.NFD.String(syllable) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		r = unicode.ToLower(r)
		if r >= 'a' && r <= 'z' {
			return byte(r)
		}
		return 0
	}
	return 0
}
