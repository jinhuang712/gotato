"""Hold what every figure of the README and the site is drawn with.

The colors are Go's own, from its brand book. The blues are Gotato: where layers
show, a deeper one is a lower layer, and elsewhere the figure says which is
which. Yellow is a tool at work, and fuchsia is what stopped or was refused.
Everything else is a gray.

A figure of the README is a file of its own, once for each theme and in English.
On the site it stands in the page: its colors are the page's variables, which
follow the theme, and its words are there in both languages.
"""

import re
from html import escape
from typing import NamedTuple

SANS = (
    "-apple-system,BlinkMacSystemFont,'Segoe UI','Noto Sans',Helvetica,Arial,sans-serif"
)


class Palette(NamedTuple):
    """The colors of one theme."""

    ink: str
    second: str
    cell: str
    empty: str
    own: str = "#00add8"
    soft: str = "#5dc9e2"
    faint: str = "#b6e8f3"
    deep: str = "#00758d"
    tool: str = "#fddd00"
    stop: str = "#ce3262"


LIGHT = Palette("#000000", "#666666", "#c9c9c9", "#ededed")
DARK = Palette(
    "#ffffff", "#9b9b9b", "#4d4d4d", "#262626", deep="#007f99", stop="#ec5a86"
)
PAGE = Palette(*(f"var(--{name})" for name in Palette._fields))


class Type(NamedTuple):
    """How a kind of line is set."""

    size: int
    bold: bool = False
    dim: bool = False
    anchor: str = "start"

    def at(self, anchor):
        """Set the line around its point, or before it."""
        return self._replace(anchor=anchor)


NAME, HEAD_LINE = Type(16, bold=True), Type(15, bold=True)
PLAIN, SMALL = Type(14), Type(13)
QUIET, QUIET_SMALL = Type(14, dim=True), Type(13, dim=True)


class Words(NamedTuple):
    """The same words in both languages."""

    en: str
    zh: str


def both(words):
    """Say the same in both languages; the page shows the one a reader picked."""
    return f'<span class="zh">{words.zh}</span><span class="en">{words.en}</span>'


class Figure:
    """The marks of one figure, in the order they are painted."""

    def __init__(self, palette, size, spoken):
        """Start an empty figure; spoken is what a screen reader says of it."""
        self.p = palette
        self.size = size
        self.spoken = spoken
        self.marks = []
        self.moves = []

    @property
    def on_page(self):
        """Tell whether the figure stands in the site's page."""
        return self.p is PAGE

    def text(self, at, words, kind, color="", extra=""):
        """Write one line at the point of its baseline."""
        weight = ' font-weight="600"' if kind.bold else ""
        fill = color or (self.p.second if kind.dim else self.p.ink)
        said = words if isinstance(words, Words) else Words(words, words)
        for name, line in zip(said._fields, said, strict=True):
            if not self.on_page and name != "en":
                continue
            shown = f' class="{name}"' if self.on_page and said.en != said.zh else ""
            self.marks.append(
                f'<text{shown} x="{at[0]:g}" y="{at[1]:g}" font-size="{kind.size}" '
                f'fill="{fill}"{weight} text-anchor="{kind.anchor}"{extra}>'
                f"{escape(line)}</text>"
            )
            if said.en == said.zh:
                break

    def box(self, at, size, color, extra="", radius=None):
        """Draw a rounded box; a cell is a square one."""
        round_ = min(size) / 4 if radius is None else radius
        self.marks.append(
            f'<rect x="{at[0]:g}" y="{at[1]:g}" width="{size[0]:g}" '
            f'height="{size[1]:g}" rx="{round_:g}" fill="{color}"{extra}/>'
        )

    def line(self, path, color, extra=""):
        """Draw a line of the one weight that the figures have."""
        self.marks.append(
            f'<path d="{path}" fill="none" stroke="{color}" stroke-width="2.5" '
            f'stroke-linecap="round" stroke-linejoin="round"{extra}/>'
        )

    def turns(self, name, seconds, states):
        """Name a movement that goes through states, each from its second on.

        The figure is painted as it stands at the end, for a reader who wants no
        movement. A state is what CSS it sets, and the first holds from the start.
        """
        parts = []
        for index, (start, css) in enumerate(states):
            end = states[index + 1][0] - EASE if index + 1 < len(states) else seconds
            first, last = (100 * each / seconds for each in (start, max(start, end)))
            parts.append(f"{first:.4g}%,{last:.4g}%{{{css}}}")
        self.moves.append(f"@keyframes {name}{{{''.join(parts)}}}")

    def render(self, still=False):
        """Return the figure, as a file or as a part of the page.

        A browser does not tell a picture that its reader wants no movement, so
        the README needs a still file for that reader.
        """
        if still:
            return re.sub(r' style="animation:[^"]*"', "", self._drawn([]))
        return self._drawn(self.moves)

    def _drawn(self, moves):
        wide, high = self.size
        style = ""
        if moves:
            style = (
                "<style>@media (prefers-reduced-motion:no-preference){"
                f"{''.join(moves)}}}</style>\n"
            )
        body = f"{style}{chr(10).join(self.marks)}\n</svg>\n"
        frame = f'viewBox="0 0 {wide:g} {high:g}"'
        if self.on_page:
            kind = ' class="moves"' if moves else ""
            return f'<svg {frame}{kind} aria-hidden="true">\n{body}{self._read_out()}'
        return (
            f'<svg xmlns="http://www.w3.org/2000/svg" {frame} width="{wide:g}" '
            f'height="{high:g}" role="img" aria-label="{escape(self.spoken.en)}" '
            f'font-family="{SANS}">\n{body}'
        )

    def _read_out(self):
        """Say the figure beside it, since a label has one language alone."""
        return f'<p class="unseen">{both(self.spoken)}</p>'


EASE = 0.12  # of a second, that a state takes to come


def moving(name, seconds, delay=0.0):
    """Give the attribute that lets a mark go through a movement for good."""
    late = f" {delay:g}s" if delay else ""
    return f' style="animation:{name} {seconds:g}s linear{late} infinite"'
