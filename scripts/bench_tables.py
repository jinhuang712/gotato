"""Set the readings of the dataset in tables, for the README and the site.

A table holds one value to a cell, so an agent can read it as data.
"""

from collections.abc import Callable
from typing import Any, NamedTuple


class Column(NamedTuple):
    """A head, how it shows an item, and the number its lowest item is best in."""

    head: str
    show: Callable[[Any], str]
    best: str = ""


class Row(NamedTuple):
    """What a table says of one item, and which of its cells are the lowest."""

    cells: list
    best: list
    own: bool


class Table(NamedTuple):
    """Heads and rows; the first words columns hold words, the others numbers."""

    heads: list
    rows: list
    words: int


def is_own(item):
    """Say whether an item of the dataset is Gotato itself."""
    return item["id"] == "gotato"


def gotato(group):
    """Give the item of Gotato in a group, wherever its readings place it."""
    return next(item for item in group["items"] if is_own(item))


def by_memory(group):
    """Order the items of a group by the memory it compares."""
    key = "peak_rss_mb" if "peak_rss_mb" in group["items"][0] else "footprint_mb"
    return sorted(group["items"], key=lambda item: item[key])


def mb(value):
    """Write an amount of memory."""
    return f"{value:,.1f} MB"


def seconds(value):
    """Write a time."""
    return f"{value:.2f} s"


def percent(value):
    """Write a share of one CPU core."""
    return f"{value:.2f}%"


def times(value, base):
    """Write how many times the base a value is."""
    return f"{value / base:.1f}×"


def _of(key, show=str):
    return lambda item: show(item[key])


def _each(key, digits):
    return lambda item: " / ".join(f"{value:,.{digits}f}" for value in item[key])


def _table(items, columns, words):
    lowest = {c.best: min(item[c.best] for item in items) for c in columns if c.best}
    rows = [
        Row(
            [column.show(item) for column in columns],
            [bool(c.best) and item[c.best] == lowest[c.best] for c in columns],
            is_own(item),
        )
        for item in items
    ]
    return Table([column.head for column in columns], rows, words)


def _named(head):
    return [Column(head, _of("name")), Column("Version", _of("version"))]


REST = [
    Column("Processes", _of("processes")),
    Column("Footprint", _of("footprint_mb", mb), "footprint_mb"),
    Column("RSS", _of("rss_mb", mb), "rss_mb"),
    Column("Idle CPU", _of("idle_cpu_pct", percent), "idle_cpu_pct"),
]
COST = [
    Column("Peak RSS", _of("peak_rss_mb", mb), "peak_rss_mb"),
    Column("Each, MB", _each("runs_rss", 1)),
    Column("Processes", _of("processes")),
    Column("Wall time", _of("wall_s", seconds), "wall_s"),
    Column("Each, s", _each("runs_s", 2)),
]


def desktop(data):
    """Desktop apps at rest."""
    processes, footprint, *rest = REST
    each = Column("Each, MB", _each("runs_footprint", 0))
    columns = [*_named("App"), Column("Stack", _of("stack"))]
    columns += [processes, footprint, each, *rest]
    return _table(by_memory(data["desktop"]), columns, 3)


def at_most(item):
    """Give what a harness reads with the most Sessions."""
    return item["points"][-1]


def by_sessions(data):
    """Order the harnesses by their memory with the most Sessions."""
    return sorted(data["many"]["items"], key=lambda item: at_most(item)["footprint_mb"])


def core(value):
    """Write a share of one CPU core that a harness at work takes."""
    return f"{value:.1f}%"


def many(data):
    """Many Sessions at work in each harness."""
    items = [
        {**item, **at_most(item)}
        | {f"mb_{p['sessions']}": p["footprint_mb"] for p in item["points"]}
        | {f"cpu_{p['sessions']}": p["cpu_pct"] for p in item["points"]}
        for item in by_sessions(data)
    ]
    sizes = [point["sessions"] for point in data["many"]["items"][0]["points"]]
    said = {size: f"{size} Session{'s' if size > 1 else ''}" for size in sizes}
    columns = [*_named("Harness"), Column("It holds them in", _of("how"))]
    for size in sizes:
        columns.append(Column(said[size], _of(f"mb_{size}", mb), f"mb_{size}"))
    columns.append(
        Column(f"{sizes[-1]} sessions, MB per round", _each("runs_footprint", 0))
    )
    for size in sizes:
        columns.append(Column(f"CPU, {size}", _of(f"cpu_{size}", core), f"cpu_{size}"))
    columns.append(
        Column(f"{sizes[-1]} sessions, CPU per round (%)", _each("runs_cpu", 1))
    )
    columns.append(Column(f"{sizes[-1]} after 5 s", _of("rest_mb", mb), "rest_mb"))
    return _table(items, columns, 3)


def milliseconds(value):
    """Write a short time, with the half that a median of two readings may have."""
    return f"{value * 1000:,.1f}".removesuffix(".0") + " ms"


def by_start(data):
    """Order the commands by their own time."""
    return sorted(data["start"]["items"], key=lambda item: item["wall_s"])


def start(data):
    """Set out the own time of each command."""
    runs = Column(
        "Elapsed per run (ms)",
        lambda item: " / ".join(f"{s * 1000:,.0f}" for s in item["runs_s"]),
    )
    columns = [
        *_named("CLI"),
        Column("Command", _of("invocation")),
        Column("Elapsed", _of("wall_s", milliseconds), "wall_s"),
        runs,
        Column("CPU time", _of("cpu_s", milliseconds), "cpu_s"),
    ]
    return _table(by_start(data), columns, 3)


def one_task(data):
    """One task through each command."""
    tokens = [
        Column("Prompt tokens", _of("prompt_tokens", "{:,}".format), "prompt_tokens"),
        Column("Cached", _of("cached_tokens", "{:,}".format)),
        Column("Output", _of("output_tokens")),
    ]
    command = Column("Command", _of("invocation"))
    columns = [*_named("CLI"), command, *COST, *tokens]
    return _table(by_memory(data["cli_single"]), columns, 3)


def twelve_tasks(data):
    """12 tasks at once through each command."""
    items = by_memory(data["cli_dozen"])
    base = gotato(data["cli_dozen"])["peak_rss_mb"]
    ratio = Column("vs Gotato", lambda item: times(item["peak_rss_mb"], base))
    refused = Column("Refused, each", _each("runs_refused", 0))
    columns = [*_named("CLI"), Column("Setup", _of("setup")), ratio, *COST, refused]
    return _table(items, columns, 3)


def terminal(data):
    """Terminal interfaces at rest."""
    columns = [*_named("TUI"), Column("Stack", _of("stack")), *REST]
    return _table(by_memory(data["tui"]), columns, 3)


def alone(data):
    """Set out what Gotato reads with no other product beside it."""
    runtime, frames = data["runtime"], data["desktop"]["frames"]
    found = [*_service(runtime), *_product(runtime), *_frames(frames)]
    rows = [
        Row([what, reading, source["command"], source["date"]], [False] * 4, False)
        for what, reading, source in found
    ]
    return Table(["What", "Reading", "From", "Date"], rows, 4)


def _service(runtime):
    start, daemon, turn = runtime["cold_start"], runtime["daemon"], runtime["turn_cpu"]
    twelve = daemon["twelve_sessions"]
    sizes = ", ".join(f"{point['messages']:,}" for point in turn["points"])
    took = ", ".join(f"{point['ms']:.3f}" for point in turn["points"])
    further = f"{daemon['per_idle_session_mb']:.3f} MB"
    return [
        ("A service starts", f"{start['median_ms']:.2f} ms", start),
        ("A Daemon starts and answers", f"{daemon['ready_ms']:.0f} ms", daemon),
        ("A Daemon at rest", f"{mb(daemon['idle_rss_mb'])} RSS", daemon),
        ("Each further Session at rest", further, daemon),
        (
            "12 Sessions at work in one Daemon, sent over HTTP",
            f"{mb(twelve['peak_rss_mb'])} peak RSS",
            twelve,
        ),
        (f"Gotato's own CPU per Turn at {sizes} Messages", f"{took} ms", turn),
    ]


def _product(runtime):
    binary, models = runtime["desktop_binary"], runtime["models"]
    calls = ", ".join(
        f"{wire['name']} {wire['us']:.1f} µs" for wire in models["wire_us"]
    )
    return [
        ("The desktop app, one signed binary", mb(binary["mb"]), binary),
        ("A program that only calls a model", mb(models["stripped_mb"]), models),
        ("The model layer's own time per call", calls, models),
    ]


def _frames(frames):
    offscreen, lit = frames["offscreen"], frames["lit_screen"]
    size = f"{frames['conversation_messages']:,} Messages"

    def cost(motion):
        middle, high = offscreen[motion]["median"], offscreen[motion]["p95"]
        return f"{middle:.3f} ms, p95 {high:.3f} ms"

    streams, scrolls = cost("streaming_ms"), cost("scrolling_ms")
    return [
        (f"CPU per frame while a reply streams, {size}", streams, offscreen),
        (f"CPU per frame while {size} scroll", scrolls, offscreen),
        ("Frames on a lit screen", f"{lit['fps']} per second", lit),
    ]
