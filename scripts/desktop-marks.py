# /// script
# dependencies = ["fonttools==4.60.1", "skia-pathops==0.9.0"]
# ///
"""Builds apps/desktop/window/marks.ttf: the icons that stand in a text.

Gotato Desktop names a file the person hands over by an icon and a name in the
sentence. A text field holds only text, so the icons are the glyphs of a font.
The line of a file that a message names follows a small grid of the same font.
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

# A grid of three rows of three squares, the lit rows of which say whether one line is
# named or several. The squares of the others are small. Its characters are private ones:
# they are never copied, and a screen reader passes over them.
GRIDS = {0xF0001: ("line", {1}), 0xF0002: ("lines", {0, 1, 2})}
PITCH, LIT, DIM, CORNER = 4.7, 3.4, 1.6, 0.7
# ROOM is the width of a grid with the room before the number, in the size of the text.
ROOM = 1.06


def grid(lit):
    """The squares of a grid as filled paths, at the left of the box."""
    middle = LIT / 2 + 0.4
    paths = []
    for row in range(3):
        side = LIT if row in lit else DIM
        round_ = CORNER * side / LIT
        for column in range(3):
            left, top = middle + column * PITCH - side / 2, BOX / 2 + (row - 1) * PITCH - side / 2
            flat = side - 2 * round_
            arc = f"a{round_} {round_} 0 0 1"
            paths.append(
                f"M{left + round_} {top}h{flat}{arc} {round_} {round_}v{flat}{arc} {-round_} {round_}"
                f"h{-flat}{arc} {-round_} {-round_}v{-flat}{arc} {round_} {-round_}Z"
            )
    return paths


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
    names = [name for name, _ in (ICONS | GRIDS).values()]
    glyphs = {".notdef": TTGlyphPen(None).glyph()} | {name: glyph(lines) for name, lines in ICONS.values()}
    glyphs |= {name: glyph(grid(lit), filled=True) for name, lit in GRIDS.values()}
    font = FontBuilder(EM, isTTF=True)
    font.setupGlyphOrder([".notdef", *names])
    font.setupCharacterMap({code: name for code, (name, _) in (ICONS | GRIDS).items()})
    font.setupGlyf(glyphs)
    width = round(SIZE * EM)
    wide = {name: round(ROOM * EM) for name, _ in GRIDS.values()}
    font.setupHorizontalMetrics({name: (wide.get(name, width), glyphs[name].xMin if glyphs[name].numberOfContours else 0) for name in glyphs})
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
