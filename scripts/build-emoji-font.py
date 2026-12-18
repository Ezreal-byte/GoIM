"""Build the Linux color fallback from the bundled Microsoft Fluent Emoji PNGs.

Run with Python and fonttools installed from the root of the GoIM checkout.

The pictures are a CBDT/CBLC strike, the format of Noto Color Emoji. Its glyph
metrics give each picture's top above the baseline. An sbix strike gives an
origin offset instead, which FreeType before 2.12 applies with the opposite
sign, so on Kylin V10 and Ubuntu 20.04 the emoji were drawn too high.
"""
import re
import struct
from pathlib import Path

from fontTools.fontBuilder import FontBuilder
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import newTable
from fontTools.ttLib.tables._c_m_a_p import CmapSubtable
from fontTools.ttLib.tables.BitmapGlyphMetrics import SmallGlyphMetrics
from fontTools.ttLib.tables.C_B_D_T_ import cbdt_bitmap_format_17
from fontTools.ttLib.tables.E_B_L_C_ import BitmapSizeTable, SbitLineMetrics, Strike, eblc_index_sub_table_1

desktop = Path("internal/desktop")
choices = re.findall(r'\{"([^"]+)", "[^"]+", "([^"]+)"\}', (desktop / "emoji_art.go").read_text("utf-8"))
assert choices
family = "GoIM Fluent Emoji"
units, ascent, descent = 1000, 850, -150
ppem = 80
above = ppem * ascent // units
glyph_order = [".notdef"] + [name for name, _ in choices]
cmap = {ord(value[0]): name for name, value in choices}
assert len(cmap) == len(choices)
builder = FontBuilder(units, isTTF=True)
builder.setupGlyphOrder(glyph_order)
builder.setupCharacterMap(cmap)
selectors = CmapSubtable.newSubtable(14)
selectors.platformID, selectors.platEncID, selectors.language = 0, 5, 255
selectors.cmap = {}
selectors.uvsDict = {0xFE0F: [(code, None) for code in sorted(cmap)]}
builder.font["cmap"].tables.append(selectors)
builder.setupGlyf({g: TTGlyphPen(None).glyph() for g in glyph_order})
builder.setupHorizontalMetrics({g: (units, 0) for g in glyph_order})
builder.setupHorizontalHeader(ascent=ascent, descent=descent)
builder.setupNameTable({
    "familyName": family, "styleName": "Regular", "psName": "GoIMFluentEmoji",
    "copyright": "Artwork Copyright (c) Microsoft Corporation. MIT License.",
    "licenseDescription": "MIT License",
})
builder.setupOS2(sTypoAscender=ascent, sTypoDescender=descent, usWinAscent=ascent, usWinDescent=-descent)
builder.setupPost(keepGlyphNames=False)

pictures = {}
for name, _ in choices:
    glyph = cbdt_bitmap_format_17(None, None)
    glyph.imageData = (desktop / "emoji" / (name + ".png")).read_bytes()
    assert struct.unpack_from(">II", glyph.imageData, 16) == (ppem, ppem)
    glyph.metrics = SmallGlyphMetrics()
    glyph.metrics.height, glyph.metrics.width = ppem, ppem
    glyph.metrics.BearingX, glyph.metrics.BearingY, glyph.metrics.Advance = 0, above, ppem
    pictures[name] = glyph
data = newTable("CBDT")
data.version = 3.0
data.strikeData = [pictures]
builder.font["CBDT"] = data


def line_metrics():
    metrics = SbitLineMetrics()
    metrics.ascender, metrics.descender, metrics.widthMax = above, above - ppem, ppem
    metrics.caretSlopeNumerator, metrics.caretSlopeDenominator, metrics.caretOffset = 0, 0, 0
    metrics.minOriginSB, metrics.minAdvanceSB, metrics.maxBeforeBL, metrics.minAfterBL = 0, 0, above, above - ppem
    metrics.pad1, metrics.pad2 = 0, 0
    return metrics


size = BitmapSizeTable()
size.colorRef = 0
size.hori, size.vert = line_metrics(), line_metrics()
size.ppemX, size.ppemY, size.bitDepth, size.flags = ppem, ppem, 32, 1
index = eblc_index_sub_table_1(None, None)
index.indexFormat, index.imageFormat = 1, 17
index.names = [name for name, _ in choices]
strike = Strike()
strike.bitmapSizeTable = size
strike.indexSubTables = [index]
locator = newTable("CBLC")
locator.version = 3.0
locator.strikes = [strike]
builder.font["CBLC"] = locator
builder.font.recalcTimestamp = False
builder.save(desktop / "emoji" / "fallback.ttf")
