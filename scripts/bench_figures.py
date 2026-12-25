"""Draw the three figures of the README.

  agents_figure   headless commands with one task and with 12 at once
  desktop_figure  desktop apps beside desktop apps

They have no frame and no ground, so they stand on the README's own page.
"""

from bench_cells import CELL_MB, HIGH, SIDE, cells
from bench_tables import by_memory, is_own, mb, times
from figure_ink import (
    HEAD_LINE,
    NAME,
    QUIET,
    QUIET_SMALL,
    Figure,
    Words,
)

WIDTH = 880
PITCH = 11
FIELD = HIGH * PITCH  # the height of a row of cells
ROW = FIELD + 27
HEAD = 58  # the room of the line that names the columns


def _said(english):
    """Say a figure of the README, which is in English alone."""
    return Words(english, english)


def _legend(f, y):
    side = PITCH * SIDE
    f.box((WIDTH - 62, y - side + 0.5), (side, side), f.p.cell)
    f.text((WIDTH, y), f"{CELL_MB} MB", QUIET.at("end"))


def _name(f, y, item):
    f.text((0, y + 24), item["name"], NAME)
    f.text((0, y + 44), item["version"], QUIET_SMALL)


def _field(f, at, memory, color):
    """Draw an amount of memory in cells, and return how wide it is."""
    drawn = cells(memory, PITCH)
    f.marks.append(
        f'<path transform="translate({at[0]:g} {at[1]:g})" d="{drawn.path}" '
        f'fill="{color}" stroke="{color}" stroke-width="{drawn.stroke:g}" '
        f'stroke-linejoin="round"/>'
    )
    return drawn.width


def _amount(f, at, item, memory, under=""):
    """Draw a reading in cells, and write it behind them."""
    color = f.p.own if is_own(item) else f.p.cell
    x = at[0] + _field(f, at, memory, color) + 12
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
        (WIDTH, HEAD + ROW * len(many) - 20),
        _said(f"Peak memory of agent commands with one task and 12 at once: {spoken}"),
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
    """Desktop apps beside desktop apps."""
    items = by_memory(data["desktop"])
    base = items[0]["footprint_mb"]
    spoken = "; ".join(f"{item['name']} {mb(item['footprint_mb'])}" for item in items)
    f = Figure(
        palette,
        (WIDTH, HEAD + ROW * len(items) - 20),
        _said(f"Memory of desktop apps at rest: {spoken}"),
    )
    f.text((APP_X, 20), "Just opened, on the first screen", HEAD_LINE)
    _legend(f, 20)
    for index, item in enumerate(items):
        y = HEAD + index * ROW
        ratio = "" if is_own(item) else f"{times(item['footprint_mb'], base)}, "
        under = f"{ratio}{item['processes']} processes"
        _name(f, y, item)
        _amount(f, (APP_X, y), item, item["footprint_mb"], under)
    return f.render()


FIGURES = {"agents": agents_figure, "desktop": desktop_figure}
