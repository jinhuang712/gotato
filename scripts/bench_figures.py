"""Draw the three figures of the README.

  agents_figure   headless commands with one task and with 12 at once
  desktop_figure  desktop apps beside desktop apps
  layers_figure   the six layers, and which of them each use takes

They have no frame and no ground, so they stand on the README's own page, and
they take the type of the page around them.
"""

from html import escape
from typing import NamedTuple

from bench_cells import CELL_MB, HIGH, SIDE, cells
from bench_tables import by_memory, is_own, mb, times

WIDTH = 880
SANS = (
    "-apple-system,BlinkMacSystemFont,'Segoe UI','Noto Sans',Helvetica,Arial,sans-serif"
)


class Palette(NamedTuple):
    """The colors of one theme: two of words, one of cells and the blue."""

    ink: str
    second: str
    cell: str
    empty: str
    own: str = "#00add8"


LIGHT = Palette("#000000", "#666666", "#c9c9c9", "#ededed")
DARK = Palette("#ffffff", "#9b9b9b", "#4d4d4d", "#262626")


class Type(NamedTuple):
    """How a kind of line is set."""

    size: int
    bold: bool = False
    dim: bool = False


NAME, HEAD_LINE = Type(16, bold=True), Type(15, bold=True)
PLAIN, SMALL = Type(14), Type(13)
QUIET, QUIET_SMALL = Type(14, dim=True), Type(13, dim=True)


class Figure:
    """The marks of one figure, in the order they are painted."""

    def __init__(self, palette, height, spoken):
        """Start an empty figure; spoken is what a screen reader says of it."""
        self.p = palette
        self.height = height
        self.spoken = escape(spoken)
        self.marks = []

    def text(self, at, content, kind, anchor="start"):
        """Write one line at the point of its baseline."""
        weight = ' font-weight="600"' if kind.bold else ""
        fill = self.p.second if kind.dim else self.p.ink
        self.marks.append(
            f'<text x="{at[0]:g}" y="{at[1]:g}" font-size="{kind.size}" fill="{fill}"'
            f'{weight} text-anchor="{anchor}">{escape(content)}</text>'
        )

    def field(self, at, amount, pitch, color):
        """Draw an amount of memory in cells, and return how wide it is."""
        drawn = cells(amount, pitch)
        self.marks.append(
            f'<path transform="translate({at[0]:g} {at[1]:g})" d="{drawn.path}" '
            f'fill="{color}" stroke="{color}" stroke-width="{drawn.stroke:g}" '
            f'stroke-linejoin="round"/>'
        )
        return drawn.width

    def cell(self, at, side, color):
        """Draw one cell."""
        self.marks.append(
            f'<rect x="{at[0]:g}" y="{at[1]:g}" width="{side:g}" height="{side:g}" '
            f'rx="{side / 4:g}" fill="{color}"/>'
        )

    def render(self):
        """Return the figure as a file."""
        return (
            f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {WIDTH} '
            f'{self.height}" width="{WIDTH}" height="{self.height}" role="img" '
            f'aria-label="{self.spoken}" font-family="{SANS}">'
            f"\n{chr(10).join(self.marks)}\n</svg>\n"
        )


PITCH = 11
FIELD = HIGH * PITCH  # the height of a row of cells
ROW = FIELD + 27
HEAD = 58  # the room of the line that names the columns


def _legend(f, y):
    side = PITCH * SIDE
    f.cell((WIDTH - 62, y - side + 0.5), side, f.p.cell)
    f.text((WIDTH, y), f"{CELL_MB} MB", QUIET, anchor="end")


def _name(f, y, item):
    f.text((0, y + 24), item["name"], NAME)
    f.text((0, y + 44), item["version"], QUIET_SMALL)


def _amount(f, at, item, memory, under=""):
    """Draw a reading in cells, and write it behind them."""
    color = f.p.own if is_own(item) else f.p.cell
    x = at[0] + f.field(at, memory, PITCH, color) + 12
    f.text((x, at[1] + (24 if under else 33)), f"{memory:,.0f} MB", NAME)
    if under:
        f.text((x, at[1] + 44), under, QUIET_SMALL)


ONE_X, MANY_X = 150, 356  # where the cells of one task and of 12 begin


def agents_figure(data, palette):
    """Headless commands beside headless commands, alone and 12 at once."""
    single = {item["id"]: item for item in data["cli_single"]["items"]}
    many = by_memory(data["cli_dozen"])
    base = many[0]["peak_rss_mb"]
    spoken = "; ".join(
        f"{item['name']} {mb(single[item['id']]['peak_rss_mb'])} and "
        f"{mb(item['peak_rss_mb'])}"
        for item in many
    )
    f = Figure(
        palette,
        HEAD + ROW * len(many) - 20,
        f"Peak memory of agent commands with one task and with 12 at once: {spoken}",
    )
    f.text((ONE_X, 20), "One task", HEAD_LINE)
    f.text((MANY_X, 20), "12 tasks at once", HEAD_LINE)
    _legend(f, 20)
    for index, item in enumerate(many):
        y = HEAD + index * ROW
        one = single[item["id"]]["peak_rss_mb"]
        _name(f, y, item)
        _amount(f, (ONE_X, y), item, one)
        ratio = "" if is_own(item) else times(item["peak_rss_mb"], base)
        _amount(f, (MANY_X, y), item, item["peak_rss_mb"], ratio)
    return f.render()


APP_X = 214


def desktop_figure(data, palette):
    """Desktop apps beside desktop apps, those in use below a line of words."""
    items = by_memory(data["desktop"])
    fresh = [item for item in items if item["state"] == "fresh"]
    used = [item for item in items if item["state"] != "fresh"]
    spoken = "; ".join(f"{item['name']} {mb(item['footprint_mb'])}" for item in items)
    f = Figure(
        palette,
        HEAD * 2 + ROW * len(items) - 12,
        f"Memory of desktop apps at rest: {spoken}",
    )
    _legend(f, 20)
    y = 0
    for title, group in (
        ("Just opened", fresh),
        ("In use on a working day, so not like for like", used),
    ):
        f.text((APP_X, y + 20), title, HEAD_LINE)
        y += HEAD
        for item in group:
            _name(f, y, item)
            under = _under(item, fresh[0])
            _amount(f, (APP_X, y), item, item["footprint_mb"], under)
            y += ROW
        y += 8
    return f.render()


def _under(item, own):
    count = f"{item['processes']} processes"
    if is_own(item) or item["state"] != own["state"]:
        return count
    return f"{times(item['footprint_mb'], own['footprint_mb'])}, {count}"


class Layer(NamedTuple):
    """One layer: its name, its Go module or package, what it adds, its guide."""

    name: str
    path: str
    adds: str
    guide: str


# From the top down. A layer imports only the ones below it.
LAYERS = (
    Layer(
        "Desktop app",
        "apps/desktop",
        "A native macOS window, drawn in Go",
        "apps/desktop/README.md",
    ),
    Layer(
        "Harness",
        "harness",
        "A Daemon and the gotato command, with tools and rules",
        "docs/harness/README.md",
    ),
    Layer(
        "Adapters",
        "adapters/http, adapters/mcp",
        "An HTTP and SSE API, and the tools of MCP servers",
        "docs/runtime/specs/http.md",
    ),
    Layer(
        "Runtime",
        "runtime",
        "Sessions kept in your store, on many instances",
        "docs/runtime/README.md",
    ),
    Layer(
        "Agent",
        "core",
        "One agent in memory: the loop, its tools, its Context",
        "docs/runtime/README.md",
    ),
    Layer(
        "Models",
        "models",
        "Four provider APIs, on the standard library alone",
        "docs/models/specs/model.md",
    ),
)

# What a person builds, in two short lines, and the top layer it takes.
USES = (
    (("Model", "calls"), "Models"),
    (("One", "agent"), "Agent"),
    (("Go", "service"), "Adapters"),
    (("Command,", "server"), "Harness"),
    (("Desktop", "app"), "Desktop app"),
)

USE_X, USE_STEP = 508, 80
LAYER_SIDE, LAYER_ROW, LAYER_TOP = 44, 50, 62


def takes(top, layer):
    """Say whether a use that reaches up to top takes a layer."""
    names = [each.name for each in LAYERS]
    return names.index(layer) >= names.index(top)


def layers_figure(_, palette):
    """Show the six layers, and how far up each use of Gotato reaches."""
    spoken = "; ".join(
        f"{' '.join(use)}: {', '.join(x.name for x in LAYERS if takes(top, x.name))}"
        for use, top in USES
    )
    height = LAYER_TOP + LAYER_ROW * len(LAYERS)
    f = Figure(palette, height, f"The layers that each use of Gotato takes. {spoken}")
    for column, (use, _) in enumerate(USES):
        for line, word in enumerate(use):
            middle = USE_X + column * USE_STEP + LAYER_SIDE / 2
            f.text((middle, 18 + line * 17), word, SMALL, anchor="middle")
    for row, layer in enumerate(LAYERS):
        y = LAYER_TOP + row * LAYER_ROW
        f.text((0, y + 20), layer.name, NAME)
        f.text((112, y + 20), layer.path, QUIET)
        f.text((112, y + 39), layer.adds, PLAIN)
        for column, (_, top) in enumerate(USES):
            color = f.p.own if takes(top, layer.name) else f.p.empty
            f.cell((USE_X + column * USE_STEP, y), LAYER_SIDE, color)
    return f.render()


FIGURES = {"agents": agents_figure, "desktop": desktop_figure, "layers": layers_figure}
