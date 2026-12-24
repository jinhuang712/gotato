"""Write the benchmark section of the README from the dataset.

bench_readme.tmpl holds the words, and this module fills in the numbers. A
table holds one value to a cell, so an agent can read it as data.
"""

import pathlib
from string import Template

from bench_figures import by_memory, is_own, passed, seconds
from bench_svg import mb, times

TEMPLATE = pathlib.Path(__file__).with_name("bench_readme.tmpl")


def section(data):
    """Return the body of the README's section Benchmarks."""
    meta = data["meta"]
    words = {name: meta[name] for name in ("machine", "os", "go", "model")}
    words |= _desktop(data["desktop"])
    words |= _cli(data["cli_single"], data["cli_dozen"])
    words |= _tui(data["tui"])
    words |= _runtime(data["runtime"], data["desktop"]["frames"])
    template = Template(TEMPLATE.read_text(encoding="utf-8").strip())
    return template.substitute(words)


def _source(name, group):
    keys = ("command", "date", "conditions")
    return {f"{name}_{key}": group[key] for key in keys}


def _table(items, columns, words=2):
    """Write a table; a column is a head and how it shows an item."""
    rule = ["---"] * words + ["---:"] * (len(columns) - words)
    rows = [[head for head, _ in columns], rule]
    rows += [[str(show(item)) for _, show in columns] for item in items]
    return "\n".join(f"| {' | '.join(row)} |" for row in rows)


def _name(item):
    name = f"{item['name']} `{item['version']}`"
    return f"**{name}**" if is_own(item) else name


def _of(key, show=str):
    return lambda item: show(item[key])


def _runs(key, digits):
    return lambda item: " / ".join(f"{value:.{digits}f}" for value in item[key])


def _percent(value):
    return f"{value:.2f}%"


def _readings(items, key):
    return ", ".join(f"{item['name']} {mb(item[key])}" for item in items)


REST = [
    ("Processes", _of("processes")),
    ("Footprint", _of("footprint_mb", mb)),
    ("RSS", _of("rss_mb", mb)),
    ("Idle CPU", _of("idle_cpu_pct", _percent)),
]


def _desktop(group):
    items = group["items"]
    fresh = [item for item in items if item["state"] == "fresh"]
    noted = next(item for item in items if "note" in item)
    columns = [("App", _name), ("Stack", _of("stack")), ("State", _of("state")), *REST]
    return _source("desktop", group) | {
        "desktop_alt": _readings(fresh, "footprint_mb"),
        "desktop_table": _table(items, columns, words=3),
        "desktop_parts": "; ".join(map(_parts, fresh[:2])),
        "desktop_note": f"{noted['name']} `{noted['version']}`: {noted['note']}",
    }


def _parts(item):
    parts = [f"{part['label']} {part['mb']:.0f} MB" for part in item["footprint_parts"]]
    return f"{item['name']} is {' and '.join(parts)}"


def _cli(single, dozen):
    one, many = by_memory(single), by_memory(dozen)
    base = next(item for item in many if is_own(item))["peak_rss_mb"]

    def ratio(item):
        return "1×" if is_own(item) else times(item["peak_rss_mb"], base)

    cost = [
        ("Peak RSS", _of("peak_rss_mb", mb)),
        ("Each, MB", _runs("runs_rss", 1)),
        ("Processes", _of("processes")),
        ("Wall time", _of("wall_s", seconds)),
        ("Each, s", _runs("runs_s", 2)),
    ]
    tokens = [
        ("Prompt tokens", _of("prompt_tokens", "{:,}".format)),
        ("Cached", _of("cached_tokens", "{:,}".format)),
        ("Output", _of("output_tokens")),
    ]
    command = ("Command", _of("invocation", "`{}`".format))
    setup = [("CLI", _name), ("Setup", _of("setup")), ("vs Gotato", ratio)]
    refused = ("Refused, each", _runs("runs_refused", 0))
    return (
        _source("one", single)
        | _source("many", dozen)
        | {
            "stagger": dozen["stagger_s"],
            "one_alt": _readings(one, "peak_rss_mb"),
            "many_alt": _readings(many, "peak_rss_mb"),
            "one_passed": passed(single),
            "many_passed": passed(dozen),
            "one_table": _table(one, [("CLI", _name), command, *cost, *tokens]),
            "many_table": _table(many, [*setup, *cost, refused]),
        }
    )


def _tui(group):
    items = sorted(group["items"], key=lambda item: item["footprint_mb"])
    columns = [("TUI", _name), ("Stack", _of("stack")), *REST]
    return _source("tui", group) | {"tui_table": _table(items, columns)}


def _runtime(runtime, frames):
    start, twelve = runtime["cold_start"], runtime["daemon"]["twelve_sessions"]
    binary = runtime["desktop_binary"]
    rows = [*_service_rows(runtime), *_product_rows(runtime), *_frame_rows(frames)]
    columns = [
        ("What", lambda row: row[0]),
        ("Reading", lambda row: row[1]),
        ("From", lambda row: f"`{row[2]['command']}`"),
        ("Date", lambda row: row[2]["date"]),
    ]
    return {
        "runtime_table": _table(rows, columns, words=4),
        "runtime_alt": f"a service starts in {start['median_ms']:.2f} ms, 12 Sessions "
        f"work in {mb(twelve['peak_rss_mb'])}, the desktop app is {mb(binary['mb'])}",
    }


def _service_rows(runtime):
    start, daemon, turn = runtime["cold_start"], runtime["daemon"], runtime["turn_cpu"]
    twelve = daemon["twelve_sessions"]
    sizes = ", ".join(f"{point['messages']:,}" for point in turn["points"])
    times_ms = ", ".join(f"{point['ms']:.3f}" for point in turn["points"])
    return [
        ("Cold start of the reference service", f"{start['median_ms']:.2f} ms", start),
        ("Daemon at rest, alone", f"{mb(daemon['idle_rss_mb'])} RSS", daemon),
        ("Daemon start to first answer", f"{daemon['ready_ms']:.0f} ms", daemon),
        (
            "Each further Session at rest",
            f"{daemon['per_idle_session_mb']:.3f} MB",
            daemon,
        ),
        (
            "12 Sessions at work in one Daemon, sent over HTTP",
            f"{mb(twelve['peak_rss_mb'])} peak RSS",
            twelve,
        ),
        (f"Runtime CPU per Turn at {sizes} Messages", f"{times_ms} ms", turn),
    ]


def _product_rows(runtime):
    binary, models = runtime["desktop_binary"], runtime["models"]
    calls = ", ".join(
        f"{wire['name']} {wire['us']:.1f} µs" for wire in models["wire_us"]
    )
    return [
        ("Desktop app, one signed binary", mb(binary["mb"]), binary),
        (
            "Program that only calls a model, stripped",
            mb(models["stripped_mb"]),
            models,
        ),
        ("The model layer's own time per call", calls, models),
    ]


def _frame_rows(frames):
    offscreen, lit = frames["offscreen"], frames["lit_screen"]
    size = f"{frames['conversation_messages']:,} Messages"

    def cost(motion):
        middle, high = offscreen[motion]["median"], offscreen[motion]["p95"]
        return f"{middle:.3f} ms, p95 {high:.3f} ms"

    return [
        (
            f"CPU per frame while a reply streams, {size}",
            cost("streaming_ms"),
            offscreen,
        ),
        (f"CPU per frame while {size} scroll", cost("scrolling_ms"), offscreen),
        ("Frames on a lit screen", f"{lit['fps']} FPS", lit),
    ]
