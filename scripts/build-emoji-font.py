"""Build the cross-platform color emoji fallback fonts from the bundled Google Noto Color Emoji PNGs.

Run with Python and fonttools installed from the root of the GoIM checkout.

Outputs:
- internal/desktop/emoji/fallback.ttf: CBDT/CBLC bitmap strike for Windows (DirectWrite)
  and Linux (FreeType/Pango). CBDT/CBLC gives each picture's top above the baseline and
  avoids the FreeType < 2.12 sbix origin-offset sign bug on Kylin V10 and Ubuntu 20.04.
- internal/desktop/emoji/fallback_sbix.ttf: sbix bitmap strike for macOS (CoreText),
  which supports sbix color bitmaps natively.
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
from fontTools.ttLib.tables.E_B_L_C_ import BitmapSizeTable, SbitLineMetrics, Strike as CBLCStrike, eblc_index_sub_table_1
from fontTools.ttLib.tables.sbixGlyph import Glyph as SBIXGlyph
from fontTools.ttLib.tables.sbixStrike import Strike as SBIXStrike

desktop = Path("internal/desktop")
choices = re.findall(r'\{"([^"]+)", "[^"]+", "([^"]+)"\}', (desktop / "emoji_art.go").read_text("utf-8"))
assert choices

family = "GoIM Noto Emoji"
units, ascent, descent = 1000, 850, -150
ppem = 80
above = ppem * ascent // units
glyph_order = [".notdef"] + [name for name, _ in choices]
cmap = {ord(value[0]): name for name, value in choices}
assert len(cmap) == len(choices)


def base_builder() -> FontBuilder:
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
        "familyName": family,
        "styleName": "Regular",
        "psName": "GoIMNotoEmoji",
        "copyright": "Artwork Copyright (c) Google LLC (Noto Color Emoji). Apache License 2.0.",
        "licenseDescription": "Apache License 2.0",
    })
    builder.setupOS2(sTypoAscender=ascent, sTypoDescender=descent, usWinAscent=ascent, usWinDescent=-descent)
    builder.setupPost(keepGlyphNames=False)
    builder.font.recalcTimestamp = False
    return builder


def build_cbdt(out_path: Path) -> None:
    builder = base_builder()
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
    strike = CBLCStrike()
    strike.bitmapSizeTable = size
    strike.indexSubTables = [index]
    locator = newTable("CBLC")
    locator.version = 3.0
    locator.strikes = [strike]
    builder.font["CBLC"] = locator
    builder.save(out_path)


def build_sbix(out_path: Path) -> None:
    builder = base_builder()
    table = newTable("sbix")
    strike = SBIXStrike(ppem=ppem, resolution=72)
    origin_y = above - ppem  # -12 px: places 80px bitmap from descent (-12) to ascent (+68)
    for name, _ in choices:
        image = (desktop / "emoji" / (name + ".png")).read_bytes()
        assert struct.unpack_from(">II", image, 16) == (ppem, ppem)
        strike.glyphs[name] = SBIXGlyph(glyphName=name, originOffsetY=origin_y, graphicType="png ", imageData=image)
    table.strikes[ppem] = strike
    builder.font["sbix"] = table
    builder.save(out_path)


cbdt_path = desktop / "emoji" / "fallback.ttf"
sbix_path = desktop / "emoji" / "fallback_sbix.ttf"
build_cbdt(cbdt_path)
build_sbix(sbix_path)
print(f"Built {cbdt_path} ({cbdt_path.stat().st_size / 1024:.1f} KB)")
print(f"Built {sbix_path} ({sbix_path.stat().st_size / 1024:.1f} KB)")
