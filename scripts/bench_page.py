"""Write the parts of the site's page that hold numbers, figures or code.

The page is written by hand but for the parts between <!-- made: name --> and
<!-- /made -->. The readings come from the dataset. The slogans and the code
of the quick start come from the README.
A part may stand on the page more than once, as a number does in both languages.
"""

import re
from html import escape
from typing import NamedTuple

import brand
from bench_cells import HIGH, cells
from bench_tables import (
    at_most,
    by_memory,
    by_sessions,
    by_start,
    core,
    gotato,
    is_own,
    milliseconds,
    times,
)
from figure_fit import fit
from figure_handover import handover
from figure_ink import PAGE, Words, both
from figure_spawn import spawn

UNIT = 16  # the pitch of a cell in the page's drawings, which it scales
FINE = 2  # smaller cells in each way, where an amount is large
GROW_MS = 45  # for one column of cells, so a larger amount takes longer to fill
PART = re.compile(r"(<!-- made: ([\w-]+) -->).*?(<!-- /made -->)", re.DOTALL)


def filled(page, readme, data):
    """Return the page with every part made again."""
    parts = {
        "agents": _agents(data),
        "many": _many(data),
        "start": _starts(data),
        "desktop": _apps(data),
        "handover": handover(PAGE),
        "spawn": spawn(PAGE),
        "fit": fit(PAGE),
        **brand.site_text(readme),
        **_said(data),
        **_quick_start(page, readme),
    }
    asked = {name for _, name, _ in PART.findall(page)}
    if asked != parts.keys():
        odd = ", ".join(sorted(asked ^ parts.keys()))
        raise SystemExit(f"the page and its script do not agree on the parts {odd}")
    return PART.sub(lambda found: found[1] + parts[found[2]] + found[3], page)


def _said(data):
    """Word the readings that stand in the page's sentences."""
    single, dozen, meta = data["cli_single"], data["cli_dozen"], data["meta"]
    daemon = data["runtime"]["daemon"]
    crowd = at_most(gotato(data["many"]))
    return {
        "many-sessions": str(crowd["sessions"]),
        "many-memory": f"{crowd['footprint_mb']:.0f} MB",
        "own-time": milliseconds(gotato(data["start"])["wall_s"]),
        "agents-memory": f"{gotato(dozen)['peak_rss_mb']:.0f} MB",
        "app-memory": f"{gotato(data['desktop'])['footprint_mb']:.0f} MB",
        "passed": str(single["passed"] + dozen["passed"]),
        "total": str(single["total"] + dozen["total"]),
        "machine": escape(meta["machine"]),
        "daemon-twelve": f"{daemon['twelve_sessions']['peak_rss_mb']:.0f} MB",
    }


ONE_TASK, TWELVE_TASKS = (
    both(Words("One task", "1 个任务")),
    both(Words("12 at once", "同时 12 个")),
)
PROCESSES = Words("processes", "个进程")


class Look(NamedTuple):
    """What stands around the cells of an amount."""

    label: str = ""  # over it, on a phone
    under: str = ""  # its number
    fine: int = 1
    grow_ms: float = 0  # how long it takes to fill, or in the page's own pace


def _field(amount, words, look):
    """Draw an amount in cells, with its number behind it."""
    drawn = cells(amount, UNIT / look.fine, HIGH * look.fine)
    wide, high = drawn.columns * UNIT / look.fine, HIGH * UNIT
    named = f'<span class="label">{look.label}</span>' if look.label else ""
    more = f"<small>{look.under}</small>" if look.under else ""
    grow = look.grow_ms or drawn.columns * GROW_MS // look.fine
    return (
        f'<div class="amount" style="--columns:{drawn.columns};--grow:{grow}ms">'
        f'{named}<svg viewBox="0 0 {wide:g} {high}" aria-hidden="true"><path '
        f'd="{drawn.path}" stroke-width="{drawn.stroke:g}"/></svg>'
        f"<p><b>{words}</b>{more}</p></div>"
    )


def _memory(memory, look):
    return _field(memory, f"{memory:,.0f} MB", look)


def _row(item, fields):
    own = ' class="own"' if is_own(item) else ""
    return (
        f"\n<li{own}><h4>{escape(item['name'])}"
        f"<small>{escape(item['version'])}</small></h4>{''.join(fields)}</li>"
    )


def _agents(data):
    many = by_memory(data["cli_dozen"])
    single = {item["id"]: item for item in data["cli_single"]["items"]}
    base = gotato(data["cli_dozen"])["peak_rss_mb"]
    rows = []
    for item in many:
        ratio = "" if is_own(item) else times(item["peak_rss_mb"], base)
        fields = [
            _memory(single[item["id"]]["peak_rss_mb"], Look(ONE_TASK)),
            _memory(item["peak_rss_mb"], Look(TWELVE_TASKS, ratio)),
        ]
        rows.append(_row(item, fields))
    return f'<ol class="rows two">{"".join(rows)}\n</ol>'


def _many(data):
    rows = []
    for item in by_sessions(data):
        fields = []
        for point in (item["points"][0], at_most(item)):
            count, share = point["sessions"], core(point["cpu_pct"])
            label = Words("1 Session" if count == 1 else f"{count} at once", "")
            label = label._replace(zh="1 个会话" if count == 1 else f"同时 {count} 个")
            cpu = Words(f"{share} of a CPU core", f"占一个 CPU 核心的 {share}")
            look = Look(both(label), both(cpu), FINE)
            fields.append(_memory(point["footprint_mb"], look))
        rows.append(_row(item, fields))
    return f'<ol class="rows two fine">{"".join(rows)}\n</ol>'


def _starts(data):
    """Fill the cells of each command in the very time that it took."""
    rows = []
    for item in by_start(data):
        took = item["wall_s"] * 1000
        field = _field(took, milliseconds(item["wall_s"]), Look(grow_ms=took))
        rows.append(_row(item, [field]))
    return f'<ol class="rows times">{"".join(rows)}\n</ol>'


def _apps(data):
    items = by_memory(data["desktop"])
    base = gotato(data["desktop"])["footprint_mb"]
    rows = []
    for item in items:
        under = Words(*(f"{item['processes']} {word}" for word in PROCESSES))
        if not is_own(item):
            ratio = times(item["footprint_mb"], base)
            under = Words(f"{ratio}, {under.en}", f"{ratio}，{under.zh}")
        field = _memory(item["footprint_mb"], Look(under=both(under)))
        rows.append(_row(item, [field]))
    return f'<ol class="rows">{"".join(rows)}\n</ol>'


def _quick_start(page, readme):
    start = readme.split("\n## Quick start\n")[1].split("\n## ")[0]
    blocks = re.findall(r"^```\w+\n(.*?)\n```$", start, re.DOTALL | re.MULTILINE)
    if len(blocks) != page.count("<!-- made: code-"):
        raise SystemExit(f"the README's quick start has {len(blocks)} blocks of code")
    needed = re.search(r"\*\*Go ([\d.]+)\*\*", start)
    if not needed:
        raise SystemExit("the README's quick start names no version of Go")
    return {
        "go": needed[1],
        **{
            f"code-{number}": f'<pre tabindex="0"><code>{escape(block, quote=False)}'
            "</code></pre>"
            for number, block in enumerate(blocks, 1)
        },
    }
