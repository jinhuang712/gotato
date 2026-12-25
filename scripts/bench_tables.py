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
    state = {"fresh": "just opened", "in use": "in use"}
    stood = Column("State", lambda item: state[item["state"]])
    processes, footprint, *rest = REST
    each = Column("Each, MB", _each("runs_footprint", 0))
    columns = [*_named("App"), Column("Stack", _of("stack")), stood]
    columns += [processes, footprint, each, *rest]
    return _table(by_memory(data["desktop"]), columns, 4)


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
    base = next(item for item in items if is_own(item))["peak_rss_mb"]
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
