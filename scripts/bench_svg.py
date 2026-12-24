"""Draw the parts that the benchmark charts share.

Holds the two palettes, the Grid G, the way a reading is written, and Chart,
which collects the parts of one SVG. scripts/bench-charts.py lays the charts
out with them.
"""

from typing import NamedTuple
from xml.sax.saxutils import escape

WIDTH = 880
MARGIN = 28
RADIUS = 8  # cards, tiles and badges
BAR_RADIUS = 5  # a quarter of a bar's height, as a square of the Grid G
BAR_HEIGHT = 20
SOFT = ' fill-opacity="0.08"'  # the ground of a row or a reading that stands out
FONT = (
    "-apple-system, BlinkMacSystemFont, 'Segoe UI', 'Noto Sans', "
    "Helvetica, Arial, sans-serif"
)

ACCENT = "#00add8"
ACCENT_DEEP = "#008cb0"
LIGHT = {
    "surface": "#ffffff",
    "ink": "#1a1a1b",
    "second": "#535353",
    "muted": "#63636a",
    "hairline": "#e5e5e7",
    "fill": "#f3f3f5",
    "bar": "#c7c7cc",
    "bar_part": "#9f9fa6",
    "warn": "#b91c1c",
    "mark": "#535353",
    "mark_tail": "#232323",
}
DARK = {
    "surface": "#141417",
    "ink": "#f4f4f4",
    "second": "#c8c8cd",
    "muted": "#8a8a91",
    "hairline": "#26262b",
    "fill": "#1d1d21",
    "bar": "#3e3e45",
    "bar_part": "#595963",
    "warn": "#ef4444",
    "mark": "#dadada",
    "mark_tail": "#fcfcfc",
}

# The squares of the Grid G on its 5x5 grid, as column and row; the last two
# lists are the end of its arc and its center.
MARK_ARC = [(3, 0), (2, 0), (1, 0), (0, 1), (0, 2), (0, 3), (1, 4), (2, 4), (3, 4)]
MARK_TAIL = [(3, 2), (4, 2), (4, 3)]
MARK_CENTER = (2, 2)


class Box(NamedTuple):
    """The place and the size of a rectangle."""

    x: float
    y: float
    w: float
    h: float


class Type(NamedTuple):
    """How a line of text is set; color names an entry of the palette."""

    size: float = 13
    color: str = "ink"
    weight: int = 400
    anchor: str = "start"


class Span(NamedTuple):
    """The end of a line, set in a Type of its own a little apart from the rest."""

    text: str
    face: Type
    dx: float


NAME = Type(15, weight=600)
FIGURE = Type(15, weight=600, anchor="end")
COLUMN = Type(12, "muted", anchor="end")
BASE_RATIO = Type(13, "ink", 600, "middle")
RATIO = Type(13, "second", 600, "middle")
DETAIL = Type(12.5, "second")
SOURCE = Type(12.5, "muted")


def num(value):
    """Write a coordinate with no more digits than it needs."""
    return f"{value:.2f}".rstrip("0").rstrip(".")


def mb(value):
    """Write a size in MB, as 1,459.3 MB."""
    return f"{value:,.1f} MB"


def times(value, base):
    """Write how many times the base a value is, as 5.6×."""
    return f"{value / base:.1f}×"


class Chart:
    """One SVG under construction in one palette."""

    def __init__(self, palette, height, title, desc):
        """Start an empty chart; desc says its readings to a screen reader."""
        self.p = palette
        self.height = height
        self.title = title
        self.desc = desc
        self.parts = []
        self.clips = 0

    def rect(self, box, fill, rx=RADIUS, extra=""):
        """Draw a rounded rectangle; extra holds further attributes."""
        self.parts.append(
            f'<rect x="{num(box.x)}" y="{num(box.y)}" width="{num(box.w)}" '
            f'height="{num(box.h)}" rx="{num(rx)}" fill="{fill}"{extra}/>'
        )

    def text(self, x, y, content, face):
        """Write one line, face being its Type."""
        self._line(x, y, escape(content), face)

    def text_with(self, x, y, content, face, span):
        """Write one line that ends in a Span."""
        end = span.face
        body = (
            f"<tspan>{escape(content)}</tspan>"
            f'<tspan dx="{num(span.dx)}" font-size="{num(end.size)}" '
            f'font-weight="{end.weight}" fill="{self.p[end.color]}">'
            f"{escape(span.text)}</tspan>"
        )
        self._line(x, y, body, face)

    def _line(self, x, y, body, face):
        self.parts.append(
            f'<text x="{num(x)}" y="{num(y)}" font-size="{num(face.size)}" '
            f'font-weight="{face.weight}" fill="{self.p[face.color]}" '
            f'text-anchor="{face.anchor}">{body}</text>'
        )

    def header(self, subtitle):
        """Draw the Grid G, the title of the chart and a line under it."""
        self._mark(MARGIN, 27, 28)
        self.text(MARGIN + 42, 40, self.title, Type(19, weight=600))
        self.text(MARGIN + 42, 60, subtitle, Type(13, "muted"))

    def _mark(self, x, y, size):
        cell, step = size * 112 / 624, size * 128 / 624
        squares = [(c, self.p["mark"]) for c in MARK_ARC]
        squares += [(c, self.p["mark_tail"]) for c in MARK_TAIL]
        squares.append((MARK_CENTER, ACCENT))
        for (col, row), fill in squares:
            place = Box(x + col * step, y + row * step, cell, cell)
            self.rect(place, fill, cell / 4)

    def columns(self, y, labels):
        """Write the heads of the columns, each an (x, label)."""
        for x, label in labels:
            self.text(x, y, label, COLUMN)

    def notes(self, y, lines):
        """Write lines of notes under one another, each a (text, Type)."""
        for index, (content, face) in enumerate(lines):
            self.text(MARGIN, y + index * 20, content, face)

    def highlight(self, y, height):
        """Lay the soft accent ground of Gotato's own row."""
        self.rect(Box(14, y, WIDTH - 28, height), ACCENT, RADIUS, SOFT)

    def bar(self, x, y, segments):
        """Draw one bar of segments laid end to end, each a (width, fill)."""
        total = sum(width for width, _ in segments)
        if len(segments) == 1:
            self.rect(Box(x, y, total, BAR_HEIGHT), segments[0][1], BAR_RADIUS)
            return
        self.clips += 1
        clip = f"bar{self.clips}"
        self.parts.append(
            f'<clipPath id="{clip}"><rect x="{num(x)}" y="{num(y)}" '
            f'width="{num(total)}" height="{BAR_HEIGHT}" rx="{BAR_RADIUS}"/></clipPath>'
            f'<g clip-path="url(#{clip})">'
        )
        for width, fill in segments:
            self.rect(Box(x, y, width, BAR_HEIGHT), fill, 0)
            x += width
        self.parts.append("</g>")

    def open_bar(self, x, y, width):
        """Draw a bar as an outline: its reading is not held against the others."""
        line = (
            f' stroke="{self.p["bar_part"]}" stroke-width="1.5" stroke-dasharray="4 3"'
        )
        box = Box(x + 0.75, y + 0.75, width - 1.5, BAR_HEIGHT - 1.5)
        self.rect(box, "none", BAR_RADIUS, line)

    def ratio(self, right, y, label, width):
        """Write a multiplier in a badge whose right edge and baseline are given."""
        self.rect(Box(right - width, y - 16, width, 23), self.p["fill"])
        self.text(right - width / 2, y, label, RATIO)

    def render(self):
        """Return the whole SVG as text."""
        p = self.p
        return (
            f'<svg xmlns="http://www.w3.org/2000/svg" '
            f'viewBox="0 0 {WIDTH} {self.height}" width="{WIDTH}" '
            f'height="{self.height}" role="img" aria-labelledby="t d" '
            f'font-family="{FONT}" style="font-variant-numeric:tabular-nums">\n'
            f'<title id="t">{escape(self.title)}</title>\n'
            f'<desc id="d">{escape(self.desc)}</desc>\n'
            f'<rect x="0.75" y="0.75" width="{num(WIDTH - 1.5)}" '
            f'height="{num(self.height - 1.5)}" rx="{RADIUS}" fill="{p["surface"]}" '
            f'stroke="{p["hairline"]}" stroke-width="1.5"/>\n'
            + "\n".join(self.parts)
            + "\n</svg>\n"
        )
