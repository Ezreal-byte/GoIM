//go:build linux || windows || darwin

package desktop

import (
	"bytes"
	"encoding/binary"
	"runtime"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestBundledEmojiFallbackRendersColorAndOverridesSystem(t *testing.T) {
	engine, ok := app.PlatformTextEngine().(gfx.TextRasterizer)
	if !ok {
		t.Skip("native text rasterizer unavailable")
	}
	style := gfx.TextStyle{Size: 26, Color: gfx.RGB(0, 0, 0)}
	beforeSalute, err := engine.RasterizeText("🫡", style, 1, 48, 40)
	if err != nil {
		t.Fatal(err)
	}

	cleanup := registerEmojiFallback()
	defer cleanup()

	samples := []string{"测试 🥳 emoji", "A 🥶 B", "收到 🫡", "🌹 ❤️"}
	if runtime.GOOS != "linux" {
		// On Linux, system sans fonts (e.g. DejaVu Sans on Ubuntu) provide a monochrome
		// text-presentation glyph for bare U+2764 without U+FE0F, which takes precedence
		// over fallback fonts per Unicode/Pango rules. GoIM's picker emits "❤️" (with FE0F).
		samples = append(samples, "bare ❤ heart")
	}
	for _, sample := range samples {
		bitmap, err := engine.RasterizeText(sample, style, 1, 280, 40)
		if err != nil {
			t.Fatal(err)
		}
		colored := false
		for i := 0; i+3 < len(bitmap.Pix); i += 4 {
			if bitmap.Pix[i+3] > 64 && bitmap.Pix[i] != bitmap.Pix[i+2] {
				colored = true
				break
			}
		}
		if !colored {
			t.Errorf("%q rendered without color", sample)
		}
	}

	// Verify the bundled Noto glyph actually took precedence over the OS emoji font
	// (or replaced missing tofu boxes on older Windows 10 systems).
	afterSalute, err := engine.RasterizeText("🫡", style, 1, 48, 40)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		if bytes.Equal(beforeSalute.Pix, afterSalute.Pix) {
			t.Fatalf("bundled emoji fallback did not override system rendering for 🫡 on %s", runtime.GOOS)
		}
	}
}

// On Windows and Linux the bundled fallback keeps its pictures in a CBDT strike
// whose metrics put the top of each picture at the font's ascent. An sbix strike
// gives an origin offset that FreeType before 2.12 applies with the opposite
// sign, which drew the emoji high in their line on Kylin V10 and Ubuntu 20.04.
// On macOS, CoreText renders color bitmaps from the sbix strike.
func TestEmojiFallbackFontTableMetrics(t *testing.T) {
	font := emojiFallbackFont
	tables := map[string][]byte{}
	count := int(binary.BigEndian.Uint16(font[4:]))
	for index := range count {
		record := font[12+16*index:]
		offset, length := binary.BigEndian.Uint32(record[8:]), binary.BigEndian.Uint32(record[12:])
		tables[string(record[:4])] = font[offset : offset+length]
	}
	if runtime.GOOS == "darwin" {
		sbix, found := tables["sbix"]
		if !found || len(sbix) < 12 {
			t.Fatal("macOS emoji fallback has no valid sbix table")
		}
		numStrikes := binary.BigEndian.Uint32(sbix[4:8])
		if numStrikes != 1 {
			t.Fatalf("sbix numStrikes = %d, want 1", numStrikes)
		}
		strikeOff := binary.BigEndian.Uint32(sbix[8:12])
		if int(strikeOff)+4 > len(sbix) {
			t.Fatalf("sbix strike offset %d out of range", strikeOff)
		}
		if ppem := binary.BigEndian.Uint16(sbix[strikeOff : strikeOff+2]); ppem != 80 {
			t.Fatalf("sbix ppem = %d, want 80", ppem)
		}
		numGlyphs := len(emojiChoices) + 1
		offTableEnd := int(strikeOff) + 4 + (numGlyphs+1)*4
		if offTableEnd > len(sbix) {
			t.Fatalf("sbix glyph offset table truncated")
		}
		pictures := 0
		for gid := 1; gid < numGlyphs; gid++ {
			gStart := binary.BigEndian.Uint32(sbix[int(strikeOff)+4+gid*4:])
			gEnd := binary.BigEndian.Uint32(sbix[int(strikeOff)+4+(gid+1)*4:])
			if gEnd <= gStart+8 {
				t.Errorf("sbix glyph %d has no PNG payload", gid)
				continue
			}
			pos := int(strikeOff) + int(gStart)
			originY := int16(binary.BigEndian.Uint16(sbix[pos+2 : pos+4]))
			graphicType := string(sbix[pos+4 : pos+8])
			if originY != -12 || graphicType != "png " {
				t.Errorf("sbix glyph %d: originY=%d type=%q, want -12 and \"png \"", gid, originY, graphicType)
			}
			pictures++
		}
		if pictures != len(emojiChoices) {
			t.Fatalf("sbix pictures = %d, want %d", pictures, len(emojiChoices))
		}
		return
	}
	if _, found := tables["sbix"]; found {
		t.Fatal("Windows/Linux emoji fallback must not carry an sbix strike")
	}
	data, locator, head := tables["CBDT"], tables["CBLC"], tables["head"]
	if data == nil || locator == nil || head == nil {
		t.Fatal("the fallback has no CBDT/CBLC strike")
	}
	unitsPerEm := int(binary.BigEndian.Uint16(head[18:]))
	ascent := int(int16(binary.BigEndian.Uint16(tables["hhea"][4:])))
	size := locator[8:]
	ppem := int(size[44])
	above := ppem * ascent / unitsPerEm
	if got := int(int8(size[16])); got != above {
		t.Errorf("strike ascender = %d, want %d", got, above)
	}
	array := locator[binary.BigEndian.Uint32(size):]
	first, last := int(binary.BigEndian.Uint16(array)), int(binary.BigEndian.Uint16(array[2:]))
	subtable := array[binary.BigEndian.Uint32(array[4:]):]
	if format, image := binary.BigEndian.Uint16(subtable), binary.BigEndian.Uint16(subtable[2:]); format != 1 || image != 17 {
		t.Fatalf("index format %d, image format %d, want 1 and 17", format, image)
	}
	imageData := binary.BigEndian.Uint32(subtable[4:])
	pictures := 0
	for glyph := range last - first + 1 {
		start := imageData + binary.BigEndian.Uint32(subtable[8+4*glyph:])
		end := imageData + binary.BigEndian.Uint32(subtable[12+4*glyph:])
		if end == start {
			continue
		}
		height, width, bearingY, advance := int(data[start]), int(data[start+1]), int(int8(data[start+3])), int(data[start+4])
		if height != ppem || width != ppem || bearingY != above || advance != ppem {
			t.Errorf("glyph %d: %dx%d, top %d above the baseline, advance %d; want %dx%d, %d, %d",
				first+glyph, width, height, bearingY, advance, ppem, ppem, above, ppem)
		}
		pictures++
	}
	if pictures != last-first+1 {
		t.Errorf("%d of glyphs %d..%d have a picture", pictures, first, last)
	}
}
