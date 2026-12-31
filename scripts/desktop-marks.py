# /// script
# dependencies = ["fonttools==4.60.1", "skia-pathops==0.9.0"]
# ///
"""Builds apps/desktop/window/marks.ttf: the icons that stand in a text.

Gotato Desktop names a file the person hands over by an icon and a name in the
sentence. A text field holds only text, so the icons are the glyphs of a font.
The lines of a file that a message names follow a small square of the same font.
Run it from the repository root with: uv run scripts/desktop-marks.py
"""

import pathops
from fontTools.fontBuilder import FontBuilder
from fontTools.pens.cu2quPen import Cu2QuPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.svgLib.path import parse_path

OUT = "apps/desktop/window/marks.ttf"
EM = 1000
# An icon is drawn in a square of BOX, as in window/icons.go, with lines of
# STROKE, thinner than the letters, so the name reads first. The square is SIZE
# of the text's size and stands around MIDDLE, half the height of a capital of
# the system's font.
BOX, STROKE = 16, 1.15
SIZE, MIDDLE = 0.98, 0.353

# The characters are Unicode's own for what each icon shows, which an app with
# another font can draw, and which nobody types.
ICONS = {
    0x1F5BB: ("image", [
        "M4 3H12A2 2 0 0 1 14 5V11A2 2 0 0 1 12 13H4A2 2 0 0 1 2 11V5A2 2 0 0 1 4 3Z",
        "M4.7 6.4A.9 .9 0 0 1 6.5 6.4A.9 .9 0 0 1 4.7 6.4Z",
        "M2.5 11.5 6.5 8.6 8.7 10.3 11 8.3 13.8 10.7",
    ]),
    0x1F5CE: ("file", [
        "M9 2.5H5A1.5 1.5 0 0 0 3.5 4V12A1.5 1.5 0 0 0 5 13.5H11A1.5 1.5 0 0 0 12.5 12V6Z",
        "M9 2.5V6H12.5",
    ]),
    0x1F5C0: ("folder", [
        "M2.5 5A1.5 1.5 0 0 1 4 3.5H6.4L7.8 5.1H12A1.5 1.5 0 0 1 13.5 6.6V11A1.5 1.5 0 0 1 12 12.5H4A1.5 1.5 0 0 1 2.5 11Z",
    ]),
}

# The square between the name of a file and the lines that a message names in it, of SIDE
# with corners of CORNER in the box above: little more than a period, so that the name and
# the number read first. LEFT takes a part of the space before it, and with ROOM, its width
# in the size of the text, leaves the same room on both sides. LOW puts it as deep as the
# dash between two numbers. Its character is a private one, which is never copied.
SQUARE = 0xF0001
SIDE, CORNER, LEFT, LOW, ROOM = 3.2, 0.6, -1.3, 0.6, 0.31


def square():
    """The square as a filled path, at the left of the box and a little under its middle."""
    flat, arc = SIDE - 2 * CORNER, f"a{CORNER} {CORNER} 0 0 1"
    return (
        f"M{LEFT + CORNER} {(BOX - SIDE) / 2 + LOW}h{flat}{arc} {CORNER} {CORNER}v{flat}{arc} {-CORNER} {CORNER}"
        f"h{-flat}{arc} {-CORNER} {-CORNER}v{-flat}{arc} {CORNER} {-CORNER}Z"
    )


def glyph(lines, filled=False):
    """The outline of an icon's lines, or of its filled shapes, as a TrueType glyph."""
    scale = SIZE * EM / BOX
    whole = pathops.Path()
    for line in lines:
        path = pathops.Path()
        parse_path(line, path.getPen())
        if not filled:
            path.stroke(STROKE, pathops.LineCap.ROUND_CAP, pathops.LineJoin.ROUND_JOIN, 4)
        path.convertConicsToQuads()
        whole.addPath(path)
    whole.simplify(fix_winding=True, clockwise=False)
    pen = TTGlyphPen(None)
    place = (scale, 0, 0, -scale, 0, (MIDDLE + SIZE / 2) * EM)
    whole.draw(TransformPen(Cu2QuPen(pen, 1, reverse_direction=False), place))
    return pen.glyph()


def main():
    """Writes the font with one glyph for each icon."""
    names = {code: name for code, (name, _) in ICONS.items()} | {SQUARE: "line"}
    glyphs = {".notdef": TTGlyphPen(None).glyph()} | {name: glyph(lines) for name, lines in ICONS.values()}
    glyphs["line"] = glyph([square()], filled=True)
    font = FontBuilder(EM, isTTF=True)
    font.setupGlyphOrder([".notdef", *names.values()])
    font.setupCharacterMap(names)
    font.setupGlyf(glyphs)
    widths = dict.fromkeys(glyphs, round(SIZE * EM)) | {"line": round(ROOM * EM)}
    font.setupHorizontalMetrics({name: (widths[name], glyphs[name].xMin if glyphs[name].numberOfContours else 0) for name in glyphs})
    top, bottom = round((MIDDLE + SIZE / 2) * EM), round((MIDDLE - SIZE / 2) * EM)
    font.setupHorizontalHeader(ascent=top, descent=bottom)
    font.setupNameTable({"familyName": "Gotato Marks", "styleName": "Regular"})
    font.setupOS2(sTypoAscender=top, sTypoDescender=bottom, sTypoLineGap=0, usWinAscent=top, usWinDescent=-bottom)
    font.setupPost()
    # The same shapes give the same file.
    font.updateHead(created=0, modified=0)
    font.font.recalcTimestamp = False
    font.save(OUT)


main()
