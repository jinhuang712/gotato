#!/usr/bin/env python3
"""Draw the benchmark charts of the README from one dataset.

Reads site/data/benchmarks.json and writes site/data/benchmarks.js, which
hands the same data to the site when it is opened from a file:// path, and
three charts in a light and a dark variant:

  assets/bench-desktop.svg        desktop apps beside desktop apps
  assets/bench-cli-headless.svg   headless CLIs beside headless CLIs
  assets/bench-runtime.svg        Gotato's own runtime and model layer

The output depends on the dataset alone, so a second run changes nothing.
Every ratio is worked out here from the readings and is not in the dataset.
It says nothing when it succeeds.

Usage: scripts/bench-charts.py
"""

import json
import pathlib
from collections.abc import Callable
from typing import NamedTuple

from bench_svg import (
    ACCENT,
    ACCENT_DEEP,
    BASE_RATIO,
    DARK,
    DETAIL,
    FIGURE,
    LIGHT,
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

ROOT = pathlib.Path(__file__).resolve().parent.parent
DATA = ROOT / "site" / "data" / "benchmarks.json"
DATA_JS = ROOT / "site" / "data" / "benchmarks.js"
ASSETS = ROOT / "assets"

BAR_X = 262  # where the bars of both comparisons begin


def _is_own(item):
    return item["id"] == "gotato"


# Desktop apps

APP_ROW = 74
APP_TOP = 112
APP_BAR = 272  # the longest bar
# The right edge of each column.
APP_FOOTPRINT, APP_RATIO, APP_PROCESSES, APP_CPU = 636, 704, 774, 852


def desktop_chart(data, palette):
    """Desktop apps beside desktop apps: footprint, processes and idle CPU."""
    group, meta = data["desktop"], data["meta"]
    items = group["items"]
    desc = "; ".join(
        f"{i['name']} {i['version']}: {mb(i['footprint_mb'])}, "
        f"{i['processes']} processes, {i['idle_cpu_pct']:.2f}% idle CPU"
        for i in items
    )
    end = APP_TOP + APP_ROW * len(items)
    c = Chart(palette, end + 92, "Desktop apps: idle memory footprint", desc)
    c.header(
        f"{group['sample_s']} s idle sample · {meta['machine']}, {meta['os']} · "
        f"{group['date']} · lower is better"
    )
    c.columns(
        APP_TOP - 12,
        (
            (APP_FOOTPRINT, "Footprint"),
            (APP_RATIO, "vs Gotato"),
            (APP_PROCESSES, "Processes"),
            (APP_CPU, "Idle CPU"),
        ),
    )
    most = max(item["footprint_mb"] for item in items)
    for index, item in enumerate(items):
        y = APP_TOP + index * APP_ROW
        _app_label(c, y, item)
        _app_bar(c, y, item, APP_BAR / most)
        _app_readings(c, y + 40, item, items[0]["footprint_mb"])
    noted = next(item for item in items if "note" in item)
    c.notes(
        end + 30,
        (
            (
                f"* {noted['name']} {noted['version']}: its Rune UI process held "
                "about 100% of one CPU core for over 2 min while idle.",
                DETAIL,
            ),
            (
                "Fresh: newly opened on an empty conversation. Active day: measured as "
                "it stood during a day of use.",
                DETAIL,
            ),
            (group["command"], SOURCE),
        ),
    )
    return c.render()


def _app_label(c, y, item):
    if _is_own(item):
        c.highlight(y, APP_ROW - 4)
    state = Span(item["state"], Type(12, "muted"), 8)
    c.text_with(MARGIN, y + 24, item["name"], NAME, state)
    c.text(MARGIN, y + 42, item["version"], DETAIL)
    c.text(MARGIN, y + 59, item["stack"], Type(12, "muted"))


def _app_bar(c, y, item, scale):
    """Draw the bar of an app, and a legend under it when it has two parts."""
    first, second = (
        (ACCENT, ACCENT_DEEP) if _is_own(item) else (c.p["bar"], c.p["bar_part"])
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
    """Write the readings of an app, a noted idle CPU in the warning color."""
    c.text(APP_FOOTPRINT, y, mb(item["footprint_mb"]), FIGURE)
    if _is_own(item):
        c.text(APP_RATIO - 27, y, "1×", BASE_RATIO)
    else:
        c.ratio(APP_RATIO, y, times(item["footprint_mb"], base), 54)
    plain = Type(14, "second", anchor="end")
    c.text(APP_PROCESSES, y, str(item["processes"]), plain)
    cpu = f"{item['idle_cpu_pct']:.2f}%"
    if "note" in item:
        c.rect(Box(APP_CPU - 65, y - 16, 72, 23), c.p["warn"], RADIUS, SOFT)
        c.text(APP_CPU, y, f"{cpu}*", Type(14, "warn", 600, "end"))
    else:
        c.text(APP_CPU, y, cpu, plain)


# Headless CLIs

CLI_ROW = 52
CLI_TOP = 130


class Panel(NamedTuple):
    """The rows of one of the two comparisons of the CLIs."""

    items: list
    top: int
    bar: int  # the longest bar
    detail: str  # the key of what stands beside the version


class Column(NamedTuple):
    """One reading of a CLI: where it ends, its key, how it is written and its size."""

    x: int
    key: str
    show: Callable
    size: int = 14


def _seconds(value):
    return f"{value:.2f} s"


def cli_chart(data, palette):
    """Headless CLIs beside headless CLIs: one task, and twelve at once."""
    single, dozen, meta = data["cli_single"], data["cli_dozen"], data["meta"]
    first_end = CLI_TOP + CLI_ROW * len(single["items"])
    second = first_end + 86
    end = second + CLI_ROW * len(dozen["items"])
    c = Chart(
        palette,
        end + 112,
        "Headless CLIs: peak memory of the same task",
        _cli_desc(single["items"], dozen["items"]),
    )
    c.header(
        f"Every run on {meta['model']} · {meta['machine']} · {single['date']} · "
        "lower is better"
    )
    _single_panel(c, Panel(single["items"], CLI_TOP, 272, "invocation"))
    passed = f"{single['passed']} of {single['total']} runs passed"
    c.notes(first_end + 20, ((f"{single['conditions']} · {passed}", DETAIL),))
    _dozen_panel(c, Panel(dozen["items"], second, 236, "setup"))
    dozen_passed = (
        f"{dozen['passed']} of {dozen['total']} tasks passed across "
        f"{len(dozen['items'])} CLIs"
    )
    c.notes(
        end + 24,
        (
            (f"{dozen['conditions']} · {dozen_passed}", DETAIL),
            (
                "Gotato's timer starts after its Daemon is up (HTTP, no client); "
                "OpenCode's includes opencode serve start and stop",
                DETAIL,
            ),
            (
                "Non-Gotato process counts include 1 wrapper shell · "
                "RSS is summed over all processes of a CLI",
                DETAIL,
            ),
            ("Bold marks the lowest reading in each column", SOURCE),
        ),
    )
    return c.render()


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
    return f"One task: {one}. Twelve concurrent tasks: {many}"


def _single_panel(c, panel):
    y = panel.top - 14
    c.text(MARGIN, y, "1 task", NAME)
    c.columns(y, ((632, "Peak RSS"), (732, "Wall time"), (852, "Prompt tokens")))
    for y, item in _cli_rows(c, panel):
        _reading(c, y, panel, item, Column(632, "peak_rss_mb", mb, 15))
        _reading(c, y, panel, item, Column(732, "wall_s", _seconds))
        _reading(c, y, panel, item, Column(852, "prompt_tokens", "{:,}".format))


def _dozen_panel(c, panel):
    y = panel.top - 14
    c.text(MARGIN, y, "12 concurrent tasks", NAME)
    c.columns(
        y,
        ((604, "Peak RSS"), (682, "vs Gotato"), (764, "Processes"), (852, "Wall time")),
    )
    base = panel.items[0]["peak_rss_mb"]
    for y, item in _cli_rows(c, panel):
        _reading(c, y, panel, item, Column(604, "peak_rss_mb", mb, 15))
        if _is_own(item):
            c.text(682 - 29, y, "1×", BASE_RATIO)
        else:
            c.ratio(682, y, times(item["peak_rss_mb"], base), 58)
        _reading(c, y, panel, item, Column(764, "processes", str))
        _reading(c, y, panel, item, Column(852, "wall_s", _seconds))


def _cli_rows(c, panel):
    """Draw the label and the bar of each CLI; yield its baseline and the CLI."""
    most = max(item["peak_rss_mb"] for item in panel.items)
    for index, item in enumerate(panel.items):
        y = panel.top + index * CLI_ROW
        if _is_own(item):
            c.highlight(y, CLI_ROW - 4)
        c.text(MARGIN, y + 21, item["name"], NAME)
        c.text(MARGIN, y + 38, f"{item['version']} · {item[panel.detail]}", DETAIL)
        width = item["peak_rss_mb"] / most * panel.bar
        c.bar(BAR_X, y + 14, [(width, ACCENT if _is_own(item) else c.p["bar"])])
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
        "Gotato Runtime, Daemon and model layer",
        "; ".join(f"{t.label}: {t.value} {t.unit}, {t.line} {t.source}" for t in tiles),
    )
    c.header(
        f"Gotato's own readings · {meta['machine']}, {meta['os']} · "
        f"Go {meta['go']} · {meta['commit']} (dates per tile)"
    )
    for index, tile in enumerate(tiles):
        x = MARGIN + (index % 3) * (TILE_WIDTH + TILE_GAP)
        y = TILE_TOP + (index // 3) * (TILE_HEIGHT + TILE_GAP)
        _draw_tile(c, x, y, tile)
    return c.render()


def _service_tiles(runtime):
    start, daemon, turn = runtime["cold_start"], runtime["daemon"], runtime["turn_cpu"]
    few, some, many = turn["points"]
    return [
        Tile(
            "Reference service cold start",
            f"{start['median_ms']:.2f}",
            "ms",
            "Process start to /healthz 200, median",
            f"BenchmarkStartup · {start['date']}",
        ),
        Tile(
            "Idle Session in a Daemon",
            f"{daemon['per_idle_session_mb']:.3f}",
            "MB",
            f"{daemon['rss_at_10_mb']} MB at 10 Sessions, {daemon['rss_at_110_mb']} at 110",
            f"Daemon RSS · {daemon['date']}",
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
            "Desktop binary",
            f"{binary['mb']:.1f}",
            "MB",
            f"Signed, zero cgo, {binary['target']}",
            f"desktop-app.sh · {binary['date']}",
        ),
        Tile(
            "Model layer alone",
            f"{models['stripped_mb']:.1f}",
            f"MB / {models['external_deps']} deps",
            f"{min(calls)}–{max(calls)} µs per call, {len(models['wire_us'])} wire APIs",
            f"Stripped binary · {models['date']}",
        ),
        Tile(
            "Native Desktop frames",
            f"{lit['fps']}",
            f"FPS / {offscreen['scrolling_ms']['median']:.2f} ms",
            f"Rate on a lit screen · {lit['date']}",
            f"CPU per scroll frame · {offscreen['date']}",
        ),
    ]


def _draw_tile(c, x, y, tile):
    c.rect(Box(x, y, TILE_WIDTH, TILE_HEIGHT), c.p["fill"])
    c.rect(Box(x + 18, y + 20, 9, 9), ACCENT, 2.25)
    c.text(x + 35, y + 29, tile.label, Type(13, "second", 600))
    unit = Span(tile.unit, Type(15, "second", 600), 6)
    c.text_with(x + 18, y + 74, tile.value, Type(29, weight=600), unit)
    c.text(x + 18, y + 102, tile.line, DETAIL)
    c.text(x + 18, y + 121, tile.source, SOURCE)


CHARTS = {
    "bench-desktop": desktop_chart,
    "bench-cli-headless": cli_chart,
    "bench-runtime": runtime_chart,
}


def main():
    """Write the data of the site and the six charts."""
    data = json.loads(DATA.read_text(encoding="utf-8"))
    packed = json.dumps(data, ensure_ascii=False, separators=(",", ":"))
    DATA_JS.write_text(
        "// Generated by scripts/bench-charts.py from benchmarks.json. Do not edit.\n"
        f"window.GOTATO_BENCHMARKS = {packed};\n",
        encoding="utf-8",
    )
    for name, draw in CHARTS.items():
        for suffix, palette in (("", LIGHT), ("-dark", DARK)):
            path = ASSETS / f"{name}{suffix}.svg"
            path.write_text(draw(data, palette), encoding="utf-8")


if __name__ == "__main__":
    main()
