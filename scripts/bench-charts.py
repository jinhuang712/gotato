#!/usr/bin/env python3
"""Make the figures of the README and of the site, and all that shows a reading.

The readings are in site/data/benchmarks.json. From them come the README's
figures of memory in assets/, in a light and a dark variant, its section
Benchmarks, whose text pmo keeps, and the readings on the site's page. The
figures that explain Gotato are drawn once and go to both. The site takes its
logos from assets/ and the code of its quick start from the README. A second run
changes nothing.

The groups many and start are published whole or not at all. Until each
harness in them has a version and every round, --take is the only mode that works.

Usage: scripts/bench-charts.py            write the figures and the parts of the page
       scripts/bench-charts.py --readme   print the section of the README, for pmo
       scripts/bench-charts.py --check    fail when one of them is out of date
       scripts/bench-charts.py --take DIR put the readings of bench-compare.py in it
"""

import collections
import itertools
import json
import pathlib
import statistics
import sys

import bench_page
import bench_readme
from bench_figures import FIGURES
from figure_fit import fit
from figure_handover import handover
from figure_ink import DARK, LIGHT
from figure_spawn import spawn

ROOT = pathlib.Path(__file__).resolve().parent.parent
DATA = ROOT / "site" / "data" / "benchmarks.json"
README = ROOT / "README.md"
PAGE = ROOT / "site" / "index.html"
# The group of the dataset that each mode of bench-compare.py reads.
GROUPS = {
    "cli": "cli_single",
    "dozen": "cli_dozen",
    "tui": "tui",
    "apps": "desktop",
}
# The logos of the site, which serves its own folder alone.
LOGOS = (
    "mygo.svg",
    "mygo.LICENSE",
    "gotato-icon.svg",
    "gotato-icon-dark.svg",
    "gotato-logo-still.svg",
    "gotato-logo-dark-still.svg",
)
# The figures that hold no reading. All but the last move, and have a still twin.
DRAWN = {"handover": handover, "spawn": spawn, "fit": fit}
STILL = ("handover", "spawn")
# What an item keeps of every round, and the number of a reading it comes from.
RUNS = {
    "runs_rss": "peak_rss_mb",
    "runs_footprint": "footprint_mb",
    "runs_s": "wall_s",
    "runs_refused": "refused",
    "runs_cpu": "cpu_pct",
}
# The groups that are published whole or not at all, and what they keep of a round.
WHOLE = {
    "many": ("runs_footprint", "runs_cpu"),
    "start": ("runs_s",),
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


def refuse_gaps(data):
    """Stop when a group that is published whole does not hold every round."""
    gaps = [
        f"{name}: {item['name']} {gap}"
        for name, kept in WHOLE.items()
        for item in data[name]["items"]
        if (gap := _gap(data[name], item, kept))
    ]
    if gaps:
        ask = "measure these again, then run scripts/bench-charts.py --take DIR:"
        raise SystemExit("\n".join([ask, *gaps]))


def _gap(group, item, kept):
    """Say why the readings of an item cannot be published, or nothing."""
    if item.get("version", "") in ("", "preview"):
        return "has no measured version"
    first = group["items"][0]
    if _sizes(item) != sorted(set(_sizes(first))):
        return f"does not have each size of {first['name']} once, in order"
    middle = _between if "runs_s" in kept else statistics.median_high
    for point in item.get("points", [item]):
        for runs in kept:
            read = point.get(runs, [])
            if len(read) != group["rounds"]:
                return f"has {len(read)} of {group['rounds']} rounds in {runs}"
            if point[RUNS[runs]] != middle(read):
                return f"has a {RUNS[runs]} that is not the median of {runs}"
    return None


def _sizes(item):
    return [point["sessions"] for point in item.get("points", [])]


def take(data, folder):
    """Put the medians of the readings in folder into the dataset."""
    for mode, name in GROUPS.items():
        readings = folder / f"{mode}.jsonl"
        if readings.exists():
            _take_group(data[name], _rows(readings))
    if (many := folder / "many.jsonl").exists():
        _take_many(data["many"], _rows(many))
    if (start := folder / "start.jsonl").exists():
        _take_start(data["start"], _rows(start))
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
        _take_item(item, own)
        item["version"] = own[0]["version"]
    if "passed" in group:
        group["passed"] = sum(row["passed"] for row in rows)


def _take_item(item, rows):
    """Put the median of the rows into an item, and what each of them read."""
    item.update(_medians(rows, item.keys() & rows[0].keys() - {"id", "version"}))
    for runs in RUNS.keys() & item.keys():
        item[runs] = [row[RUNS[runs]] for row in rows]


def _own(group, item, rows):
    """Return the rows of an item, which are all of one version."""
    own = [row for row in rows if row["id"] == item["id"]]
    if not own:
        raise SystemExit(f"no reading of {item['name']}")
    versions = sorted({row["version"] for row in own})
    if len(versions) > 1:
        _refuse(group, item, f"has readings of versions {', '.join(versions)}")
    return own


def _each_once(group, item, rows, keys, wanted):
    """Return the rows in the order of wanted, without omissions or duplicates."""
    at = [tuple(map(row.get, keys)) for row in rows]
    found, counts = dict(zip(at, rows, strict=True)), collections.Counter(at)
    for one in [*wanted, *found]:
        if counts[one] != (due := int(one in wanted)):
            named = ", ".join(map("{} {}".format, keys, one))
            why = f"has {counts[one]} usable readings of {named}, not {due}"
            _refuse(group, item, why)
    return [found[one] for one in wanted]


def _refuse(group, item, why):
    again = f"run {group['command']} again with an empty folder"
    raise SystemExit(f"{item['name']} {why}; {again}")


def _numbers(group):
    return range(1, group["rounds"] + 1)


def _take_many(group, rows):
    """Take the readings of each harness, which has one for each size."""
    for item in group["items"]:
        wanted = list(itertools.product(_numbers(group), _sizes(item)))
        own = _own(group, item, rows)
        own = _each_once(group, item, own, ("round", "sessions"), wanted)
        item.update(version=own[0]["version"], how=own[0]["how"])
        for point in item["points"]:
            size = point["sessions"]
            _take_item(point, [row for row in own if row["sessions"] == size])


def _take_start(group, rows):
    """Take the readings of each command, which has one for each run."""
    wanted = [(run,) for run in _numbers(group)]
    for item in group["items"]:
        own = _each_once(group, item, _own(group, item, rows), ("run",), wanted)
        item.update(_medians(own, ("wall_s", "cpu_s"), _between))
        item.update(version=own[0]["version"], runs_s=[row["wall_s"] for row in own])


def _between(times):
    """Take the median of times read to 1 ms, which may lie between two of them."""
    return round(statistics.median(times), 4)


def _medians(rows, keys, middle=statistics.median_high):
    """Take the middle of each number, whole when every reading is whole."""
    return {key: middle(row[key] for row in rows) for key in sorted(keys)}


def main():
    """Do what the command line asks for."""
    data = json.loads(_read(DATA))
    match sys.argv[1:]:
        case []:
            refuse_gaps(data)
            for path, content in outputs(data):
                path.write_text(content, encoding="utf-8")
        case ["--readme"]:
            refuse_gaps(data)
            sys.stdout.write(bench_readme.section(data) + "\n")
        case ["--check"]:
            refuse_gaps(data)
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
