"""Write the parts of the site's page that hold numbers, figures or code.

The page is written by hand but for the parts between <!-- made: name --> and
<!-- /made -->. These come from the dataset, and the code of the quick start
comes from the README, so a reader of either copies code that was tried once.
A part may stand on the page more than once, as a number does in both languages.
"""

import re
from html import escape

from bench_cells import HIGH, cells
from bench_layers import table
from bench_tables import by_memory, is_own, times
from figure_board import board
from figure_fit import fit
from figure_handover import handover
from figure_ink import PAGE, Words, both
from figure_spawn import spawn

UNIT = 16  # the pitch of a cell in the page's drawings, which it scales
GROW_MS = 45  # for one column of cells, so a larger amount takes longer to fill
PART = re.compile(r"(<!-- made: ([\w-]+) -->).*?(<!-- /made -->)", re.DOTALL)


def filled(page, readme, data):
    """Return the page with every part made again."""
    parts = {
        "agents": _agents(data),
        "desktop": _apps(data),
        "layers": table(),
        "board": board(PAGE),
        "handover": handover(PAGE),
        "spawn": spawn(PAGE),
        "fit": fit(PAGE),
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
    return {
        "agents-memory": f"{by_memory(dozen)[0]['peak_rss_mb']:.0f} MB",
        "app-memory": f"{by_memory(data['desktop'])[0]['footprint_mb']:.0f} MB",
        "passed": str(single["passed"] + dozen["passed"]),
        "total": str(single["total"] + dozen["total"]),
        "machine": escape(meta["machine"]),
        "daemon-twelve": f"{daemon['twelve_sessions']['peak_rss_mb']:.0f} MB",
        "further-session": f"{daemon['per_idle_session_mb']:.3f} MB",
    }


ONE_TASK, TWELVE_TASKS = (
    both(Words("One task", "1 个任务")),
    both(Words("12 at once", "同时 12 个")),
)
PROCESSES = Words("processes", "个进程")


def _field(memory, label="", under=""):
    """Draw one amount of memory, with its number behind it."""
    drawn = cells(memory, UNIT)
    wide, high = drawn.columns * UNIT, HIGH * UNIT
    named = f'<span class="label">{label}</span>' if label else ""
    more = f"<small>{under}</small>" if under else ""
    return (
        f'<div class="amount" style="--columns:{drawn.columns};'
        f'--grow:{drawn.columns * GROW_MS}ms">{named}'
        f'<svg viewBox="0 0 {wide} {high}" aria-hidden="true"><path '
        f'd="{drawn.path}" stroke-width="{drawn.stroke:g}"/></svg>'
        f"<p><b>{memory:,.0f} MB</b>{more}</p></div>"
    )


def _row(item, fields):
    own = ' class="own"' if is_own(item) else ""
    return (
        f"\n<li{own}><h4>{escape(item['name'])}"
        f"<small>{escape(item['version'])}</small></h4>{''.join(fields)}</li>"
    )


def _agents(data):
    many = by_memory(data["cli_dozen"])
    single = {item["id"]: item for item in data["cli_single"]["items"]}
    base = many[0]["peak_rss_mb"]
    rows = []
    for item in many:
        ratio = "" if is_own(item) else times(item["peak_rss_mb"], base)
        fields = [
            _field(single[item["id"]]["peak_rss_mb"], ONE_TASK),
            _field(item["peak_rss_mb"], TWELVE_TASKS, ratio),
        ]
        rows.append(_row(item, fields))
    return f'<ol class="rows two">{"".join(rows)}\n</ol>'


def _apps(data):
    items = by_memory(data["desktop"])
    base = items[0]["footprint_mb"]
    rows = []
    for item in items:
        under = Words(*(f"{item['processes']} {word}" for word in PROCESSES))
        if not is_own(item):
            ratio = times(item["footprint_mb"], base)
            under = Words(f"{ratio}, {under.en}", f"{ratio}，{under.zh}")
        field = _field(item["footprint_mb"], under=both(under))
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
