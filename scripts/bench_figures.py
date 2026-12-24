"""Lay out the figures of the README on the parts of bench_svg.

  desktop_chart   desktop apps beside desktop apps
  cli_chart       headless commands beside headless commands
  runtime_chart   Gotato's own runtime and model layer

Every ratio is worked out here from the readings and is not in the dataset.
"""

from collections.abc import Callable
from typing import NamedTuple

from bench_svg import (
    ACCENT,
    ACCENT_DEEP,
    BASE_RATIO,
    DETAIL,
    FIGURE,
    MARGIN,
    NAME,
    RADIUS,
    SOFT,
    SOURCE,
    WIDTH,
    Box,
    Chart,
    Span,
    Type,
    mb,
    times,
)

BAR_X = 262  # where the bars of both comparisons begin
GROUP = Type(13, "second", 600)


def is_own(item):
    """Say whether an item of the dataset is Gotato itself."""
    return item["id"] == "gotato"


# Desktop apps

APP_ROW = 74
APP_TOP = 98
APP_HEAD = 34  # the room of the line above a group
APP_BAR = 272  # the longest bar
# The right edge of each column.
APP_FOOTPRINT, APP_RATIO, APP_PROCESSES, APP_CPU = 636, 704, 774, 852


def desktop_chart(data, palette):
    """Desktop apps beside desktop apps: footprint, processes and idle CPU."""
    group, meta = data["desktop"], data["meta"]
    fresh = [item for item in group["items"] if item["state"] == "fresh"]
    used = [item for item in group["items"] if item["state"] != "fresh"]
    desc = "; ".join(
        f"{i['name']} {i['version']} ({i['state']}): {mb(i['footprint_mb'])}, "
        f"{i['processes']} processes, {i['idle_cpu_pct']:.2f}% idle CPU"
        for i in fresh + used
    )
    end = APP_TOP + 2 * APP_HEAD + APP_ROW * len(group["items"])
    c = Chart(palette, end + 72, "Desktop apps: memory at rest", desc)
    c.header(
        f"Footprint over {group['sample_s']} s with no input · {meta['machine']}, "
        f"{meta['os']} · {group['date']} · lower is better"
    )
    scale = APP_BAR / max(item["footprint_mb"] for item in group["items"])
    c.columns(
        APP_TOP + 21,
        (
            (APP_FOOTPRINT, "Footprint"),
            (APP_RATIO, "vs Gotato"),
            (APP_PROCESSES, "Processes"),
            (APP_CPU, "Idle CPU"),
        ),
    )
    y = APP_TOP
    for title, items in (
        ("Freshly opened, empty conversation", fresh),
        ("In use during a working day, so not like for like", used),
    ):
        c.text(MARGIN, y + 21, title, GROUP)
        y += APP_HEAD
        for item in items:
            _app_row(c, y, item, scale, fresh[0]["footprint_mb"])
            y += APP_ROW
    noted = next(item for item in group["items"] if "note" in item)
    c.notes(
        end + 26,
        (
            (f"* {noted['name']} {noted['version']}: {noted['note']}", DETAIL),
            (group["command"], SOURCE),
        ),
    )
    return c.render()


def _app_row(c, y, item, scale, base):
    if is_own(item):
        c.highlight(y, APP_ROW - 4)
    c.text(MARGIN, y + 24, item["name"], NAME)
    c.text(MARGIN, y + 42, item["version"], DETAIL)
    c.text(MARGIN, y + 59, item["stack"], Type(12, "muted"))
    _app_bar(c, y, item, scale)
    _app_readings(c, y + 40, item, base)


def _app_bar(c, y, item, scale):
    """Draw the bar of an app, with a legend under it when it has two parts."""
    if item["state"] != "fresh":
        c.open_bar(BAR_X, y + 25, item["footprint_mb"] * scale)
        return
    first, second = (
        (ACCENT, ACCENT_DEEP) if is_own(item) else (c.p["bar"], c.p["bar_part"])
    )
    parts = item.get("footprint_parts")
    if not parts:
        c.bar(BAR_X, y + 25, [(item["footprint_mb"] * scale, first)])
        return
    filled = list(zip(parts, (first, second), strict=True))
    c.bar(BAR_X, y + 14, [(part["mb"] * scale, fill) for part, fill in filled])
    x = BAR_X
    for part, fill in filled:
        label = f"{part['label']} {part['mb']:.0f} MB"
        c.rect(Box(x, y + 45, 9, 9), fill, 2.25)
        c.text(x + 15, y + 54, label, Type(12, "second"))
        x += 15 + len(label) * 6.9 + 16


def _app_readings(c, y, item, base):
    """Write the readings of an app; only a fresh one is held against Gotato."""
    c.text(APP_FOOTPRINT, y, mb(item["footprint_mb"]), FIGURE)
    if is_own(item):
        c.text(APP_RATIO - 27, y, "1×", BASE_RATIO)
    elif item["state"] == "fresh":
        c.ratio(APP_RATIO, y, times(item["footprint_mb"], base), 54)
    plain = Type(14, "second", anchor="end")
    c.text(APP_PROCESSES, y, str(item["processes"]), plain)
    cpu = f"{item['idle_cpu_pct']:.2f}%"
    if "note" in item:
        c.rect(Box(APP_CPU - 65, y - 16, 72, 23), c.p["warn"], RADIUS, SOFT)
        c.text(APP_CPU, y, f"{cpu}*", Type(14, "warn", 600, "end"))
    else:
        c.text(APP_CPU, y, cpu, plain)


# Headless commands

CLI_ROW = 52
CLI_TOP = 130


class Panel(NamedTuple):
    """The rows of one of the two comparisons of the commands."""

    items: list
    top: int
    bar: int  # the longest bar
    detail: str  # the key of what stands beside the version


class Column(NamedTuple):
    """One reading of a command: where it ends, its key, its form and its size."""

    x: int
    key: str
    show: Callable
    size: int = 14


def seconds(value):
    """Write a time, as 6.19 s."""
    return f"{value:.2f} s"


def by_memory(group):
    """Order the items of a group by their peak memory, the lowest first."""
    return sorted(group["items"], key=lambda item: item["peak_rss_mb"])


def cli_chart(data, palette):
    """Headless commands beside each other: one task, and twelve at once."""
    single, dozen, meta = data["cli_single"], data["cli_dozen"], data["meta"]
    one, many = by_memory(single), by_memory(dozen)
    first_end = CLI_TOP + CLI_ROW * len(one)
    second = first_end + 86
    end = second + CLI_ROW * len(many)
    c = Chart(
        palette,
        end + 72,
        "Headless CLIs: peak memory at work",
        _cli_desc(one, many),
    )
    c.header(
        f"Every run on {meta['model']}, each harness in an empty home · "
        f"{meta['machine']} · {single['date']} · lower is better"
    )
    _single_panel(c, Panel(one, CLI_TOP, 272, "invocation"))
    c.notes(first_end + 20, ((f"{single['conditions']} · {passed(single)}", DETAIL),))
    _dozen_panel(c, Panel(many, second, 236, "setup"))
    c.notes(
        end + 24,
        (
            (f"{dozen['conditions']} · {passed(dozen)}", DETAIL),
            (
                "Memory is resident and summed over all processes of a CLI, "
                "a shared server included · Bold is the lowest of a column",
                SOURCE,
            ),
        ),
    )
    return c.render()


def passed(group):
    """Say how many tasks of a group ended with the right file."""
    return f"{group['passed']} of {group['total']} tasks passed"


def _cli_desc(single, dozen):
    one = "; ".join(
        f"{i['name']} {i['version']}: {mb(i['peak_rss_mb'])}, {i['wall_s']:.2f} s, "
        f"{i['prompt_tokens']:,} prompt tokens"
        for i in single
    )
    many = "; ".join(
        f"{i['name']} {i['version']}: {mb(i['peak_rss_mb'])}, "
        f"{i['processes']} processes, {i['wall_s']:.2f} s"
        for i in dozen
    )
    return f"One task: {one}. Twelve tasks at once: {many}"


def _single_panel(c, panel):
    y = panel.top - 14
    c.text(MARGIN, y, "1 task", NAME)
    c.columns(y, ((632, "Peak memory"), (732, "Wall time"), (852, "Prompt tokens")))
    for y, item in _cli_rows(c, panel):
        _reading(c, y, panel, item, Column(632, "peak_rss_mb", mb, 15))
        _reading(c, y, panel, item, Column(732, "wall_s", seconds))
        _reading(c, y, panel, item, Column(852, "prompt_tokens", "{:,}".format))


def _dozen_panel(c, panel):
    y = panel.top - 14
    c.text(MARGIN, y, "12 tasks at once", NAME)
    c.columns(
        y,
        (
            (604, "Peak memory"),
            (682, "vs Gotato"),
            (764, "Processes"),
            (852, "Wall time"),
        ),
    )
    base = next(item for item in panel.items if is_own(item))["peak_rss_mb"]
    for y, item in _cli_rows(c, panel):
        _reading(c, y, panel, item, Column(604, "peak_rss_mb", mb, 15))
        if is_own(item):
            c.text(682 - 29, y, "1×", BASE_RATIO)
        else:
            c.ratio(682, y, times(item["peak_rss_mb"], base), 58)
        _reading(c, y, panel, item, Column(764, "processes", str))
        _reading(c, y, panel, item, Column(852, "wall_s", seconds))


def _cli_rows(c, panel):
    """Draw the label and the bar of each command; yield its baseline and item."""
    most = max(item["peak_rss_mb"] for item in panel.items)
    for index, item in enumerate(panel.items):
        y = panel.top + index * CLI_ROW
        if is_own(item):
            c.highlight(y, CLI_ROW - 4)
        c.text(MARGIN, y + 21, item["name"], NAME)
        c.text(MARGIN, y + 38, f"{item['version']} · {item[panel.detail]}", DETAIL)
        width = item["peak_rss_mb"] / most * panel.bar
        c.bar(BAR_X, y + 14, [(width, ACCENT if is_own(item) else c.p["bar"])])
        yield y + 29, item


def _reading(c, y, panel, item, column):
    """Write one reading, in bold when it is the lowest of its column."""
    value = item[column.key]
    lowest = value == min(other[column.key] for other in panel.items)
    face = (
        Type(column.size, "ink", 600, "end")
        if lowest
        else Type(column.size, "second", 400, "end")
    )
    c.text(column.x, y, column.show(value), face)


# Gotato's own readings

TILE_GAP = 16
TILE_TOP = 88
TILE_HEIGHT = 142
TILE_WIDTH = (WIDTH - 2 * MARGIN - 2 * TILE_GAP) / 3


class Tile(NamedTuple):
    """One reading of Gotato's own, with what it means and where it is from."""

    label: str
    value: str
    unit: str
    line: str
    source: str


def runtime_chart(data, palette):
    """Gotato's own readings, six tiles with no other product beside them."""
    meta = data["meta"]
    tiles = _service_tiles(data["runtime"])
    tiles += _product_tiles(data["runtime"], data["desktop"]["frames"])
    c = Chart(
        palette,
        TILE_TOP + 2 * TILE_HEIGHT + TILE_GAP + MARGIN,
        "Gotato's runtime, Daemon and model layer",
        "; ".join(f"{t.label}: {t.value} {t.unit}, {t.line} {t.source}" for t in tiles),
    )
    c.header(
        f"Gotato's own readings, beside no other product · {meta['machine']}, "
        f"{meta['os']} · Go {meta['go']}"
    )
    for index, tile in enumerate(tiles):
        x = MARGIN + (index % 3) * (TILE_WIDTH + TILE_GAP)
        y = TILE_TOP + (index // 3) * (TILE_HEIGHT + TILE_GAP)
        _draw_tile(c, x, y, tile)
    return c.render()


def _service_tiles(runtime):
    start, daemon, turn = runtime["cold_start"], runtime["daemon"], runtime["turn_cpu"]
    few, some, many = turn["points"]
    twelve = daemon["twelve_sessions"]
    return [
        Tile(
            "Cold start of a service",
            f"{start['median_ms']:.2f}",
            "ms",
            "From process start to a healthy answer",
            f"Reference service · {start['date']}",
        ),
        Tile(
            "12 Sessions at work in a Daemon",
            f"{twelve['peak_rss_mb']:.1f}",
            "MB",
            f"One process, {twelve['idle_rss_mb']:.1f} MB before they start",
            f"Peak RSS, over HTTP · {twelve['date']}",
        ),
        Tile(
            "Runtime CPU per Turn",
            f"{few['ms']:.3f}–{many['ms']:.3f}",
            "ms",
            f"{few['messages']} to {many['messages']:,} Messages in a Session",
            f"{some['ms']:.3f} ms at {some['messages']} · {turn['date']}",
        ),
    ]


def _product_tiles(runtime, frames):
    binary, models = runtime["desktop_binary"], runtime["models"]
    lit, offscreen = frames["lit_screen"], frames["offscreen"]
    calls = [wire["us"] for wire in models["wire_us"]]
    return [
        Tile(
            "Desktop app, window and Daemon",
            f"{binary['mb']:.1f}",
            "MB",
            "One signed binary with no cgo",
            f"{binary['target']} · {binary['date']}",
        ),
        Tile(
            "Program that only calls a model",
            f"{models['stripped_mb']:.1f}",
            "MB",
            f"{min(calls)}–{max(calls)} µs of its own per call",
            f"Stripped, {models['external_deps']} dependencies · {models['date']}",
        ),
        Tile(
            "Frames of the native window",
            f"{lit['fps']}",
            "FPS",
            f"{offscreen['streaming_ms']['median']:.2f} ms of CPU per streaming frame",
            f"Lit screen · {lit['date']}",
        ),
    ]


def _draw_tile(c, x, y, tile):
    c.rect(Box(x, y, TILE_WIDTH, TILE_HEIGHT), c.p["fill"])
    c.text(x + 18, y + 30, tile.label, Type(13, "second", 600))
    unit = Span(tile.unit, Type(15, "second", 600), 6)
    c.text_with(x + 18, y + 74, tile.value, Type(29, weight=600), unit)
    c.text(x + 18, y + 102, tile.line, DETAIL)
    c.text(x + 18, y + 121, tile.source, SOURCE)


CHARTS = {
    "bench-desktop": desktop_chart,
    "bench-cli-headless": cli_chart,
    "bench-runtime": runtime_chart,
}
