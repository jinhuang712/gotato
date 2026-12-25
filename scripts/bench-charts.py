#!/usr/bin/env python3
"""Make the figures of the README and of the site, and all that shows a reading.

The readings are in site/data/benchmarks.json. From them come the README's
figures of memory in assets/, in a light and a dark variant, its section
Benchmarks, whose text pmo keeps, and the readings on the site's page. The
figures that explain Gotato are drawn once and go to both. The site takes its
logos from assets/ and the code of its quick start from the README. A second run
changes nothing.

Usage: scripts/bench-charts.py            write the figures and the parts of the page
       scripts/bench-charts.py --readme   print the section of the README, for pmo
       scripts/bench-charts.py --check    fail when one of them is out of date
       scripts/bench-charts.py --take DIR put the readings of bench-compare.py in it
"""

import json
import pathlib
import statistics
import sys

import bench_page
import bench_readme
from bench_figures import FIGURES
from figure_board import board
from figure_fit import fit
from figure_handover import handover
from figure_ink import DARK, LIGHT
from figure_spawn import spawn

ROOT = pathlib.Path(__file__).resolve().parent.parent
DATA = ROOT / "site" / "data" / "benchmarks.json"
README = ROOT / "README.md"
PAGE = ROOT / "site" / "index.html"
# The group of the dataset that each mode of bench-compare.py reads.
GROUPS = {"cli": "cli_single", "dozen": "cli_dozen", "tui": "tui", "apps": "desktop"}
# The logos of the site, which serves its own folder alone.
LOGOS = (
    "gotato-icon.svg",
    "gotato-icon-dark.svg",
    "gotato-logo-still.svg",
    "gotato-logo-dark-still.svg",
)
# The figures that hold no reading. All but the last move, and have a still twin.
DRAWN = {"board": board, "handover": handover, "spawn": spawn, "fit": fit}
STILL = ("board", "handover", "spawn")
# What an item keeps of every round, and the number of a reading it comes from.
RUNS = {
    "runs_rss": "peak_rss_mb",
    "runs_footprint": "footprint_mb",
    "runs_s": "wall_s",
    "runs_refused": "refused",
}


def outputs(data):
    """Yield every file that is made of another one, with its content."""
    for name in LOGOS:
        yield ROOT / "site" / "assets" / name, _read(ROOT / "assets" / name)
    yield PAGE, bench_page.filled(_read(PAGE), _read(README), data)
    for suffix, palette in (("", LIGHT), ("-dark", DARK)):
        for name, draw in FIGURES.items():
            yield ROOT / "assets" / f"{name}{suffix}.svg", draw(data, palette)
        for name, draw in DRAWN.items():
            yield ROOT / "assets" / f"{name}{suffix}.svg", draw(palette)
        for name in STILL:
            still = DRAWN[name](palette, still=True)
            yield ROOT / "assets" / f"{name}{suffix}-still.svg", still


def _read(path):
    return path.read_text(encoding="utf-8")


def stale(data):
    """List the files that do not hold what their source says."""
    old = [
        path
        for path, content in outputs(data)
        if not path.exists() or _read(path) != content
    ]
    if bench_readme.section(data) not in _read(README):
        old.append(README)
    return [str(path.relative_to(ROOT)) for path in old]


def take(data, folder):
    """Put the medians of the readings in folder into the dataset."""
    for mode, name in GROUPS.items():
        readings = folder / f"{mode}.jsonl"
        if readings.exists():
            _take_group(data[name], _rows(readings))
    alone = folder / "daemon.jsonl"
    if alone.exists():
        rows = _rows(alone)
        twelve = data["runtime"]["daemon"]["twelve_sessions"]
        twelve.update(_medians(rows, ("idle_rss_mb", "peak_rss_mb", "wall_s")))


def _rows(readings):
    return [json.loads(line) for line in _read(readings).splitlines()]


def _take_group(group, rows):
    for item in group["items"]:
        own = [row for row in rows if row["id"] == item["id"]]
        if not own:
            raise SystemExit(f"no reading of {item['name']}")
        item.update(_medians(own, item.keys() & own[0].keys() - {"id", "version"}))
        item["version"] = own[0]["version"]
        for runs in RUNS.keys() & item.keys():
            item[runs] = [row[RUNS[runs]] for row in own]
    if "passed" in group:
        group["passed"] = sum(row["passed"] for row in rows)


def _medians(rows, keys):
    """Take the middle of each number, whole when every reading is whole."""
    return {
        key: statistics.median_high(row[key] for row in rows) for key in sorted(keys)
    }


def main():
    """Do what the command line asks for."""
    data = json.loads(_read(DATA))
    match sys.argv[1:]:
        case []:
            for path, content in outputs(data):
                path.write_text(content, encoding="utf-8")
        case ["--readme"]:
            sys.stdout.write(bench_readme.section(data) + "\n")
        case ["--check"]:
            if old := stale(data):
                raise SystemExit(f"run scripts/bench-charts.py: {', '.join(old)}")
        case ["--take", folder]:
            take(data, pathlib.Path(folder))
            text = json.dumps(data, ensure_ascii=False, indent=2)
            DATA.write_text(text + "\n", encoding="utf-8")
        case _:
            raise SystemExit(
                "usage: scripts/bench-charts.py [--readme|--check|--take DIR]"
            )


if __name__ == "__main__":
    main()
