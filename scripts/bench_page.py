"""Write the parts of the site's page that hold numbers or code.

The page is written by hand but for the parts between <!-- made: name --> and
<!-- /made -->. These come from the dataset, and the code of the quick start
comes from the README, so a reader of either copies code that was tried once.
The page therefore needs no script to show a reading.
"""

import re
from html import escape

import bench_tables as tables
from bench_cells import HIGH, cells
from bench_figures import LAYERS, USES, takes
from bench_tables import by_memory, is_own, times

UNIT = 16  # the pitch of a cell in the page's drawings, which it scales
GROW_MS = 24  # for one column of cells, when a figure fills for the first time
GUIDES = "https://github.com/jinhuang712/gotato/blob/main/"


def filled(page, readme, data):
    """Return the page with every part made again."""
    parts = {
        "agents": _agents(data),
        "agents-tables": _html(tables.one_task(data), "One task")
        + _html(tables.twelve_tasks(data), "12 tasks at once"),
        "desktop": _apps(data),
        "desktop-table": _html(tables.desktop(data), "Desktop apps"),
        "terminal": _html(tables.terminal(data), "Terminal interfaces"),
        "alone": _html(tables.alone(data), "Gotato on its own"),
        "layers": _layers(),
        **_said(data),
        **_quick_start(page, readme),
    }
    for name, content in parts.items():
        pattern = rf"(<!-- made: {name} -->).*?(<!-- /made -->)"
        page, found = re.subn(
            pattern, lambda m, c=content: m[1] + c + m[2], page, flags=re.DOTALL
        )
        if found != 1:
            raise SystemExit(f"the page has the part {name} {found} times")
    return page


def _said(data):
    """Word the readings that stand in the page's sentences."""
    many = by_memory(data["cli_dozen"])[0]
    app = by_memory(data["desktop"])[0]
    single, dozen, meta = data["cli_single"], data["cli_dozen"], data["meta"]
    return {
        "agents-memory": f"{many['peak_rss_mb']:.0f} MB",
        "app-memory": f"{app['footprint_mb']:.0f} MB",
        "passed": f"{single['passed'] + dozen['passed']} of "
        f"{single['total'] + dozen['total']}",
        "model": escape(meta["model"]),
        "machine": f"{escape(meta['machine'])} with {escape(meta['os'])} and "
        f"Go {escape(meta['go'])}",
        "note": f"{data['desktop']['note']}",
    }


def _field(memory, label, under=""):
    """Draw one amount of memory, with its number behind it."""
    drawn = cells(memory, UNIT)
    wide, high = drawn.columns * UNIT, HIGH * UNIT
    more = f"<small>{escape(under)}</small>" if under else ""
    return (
        f'<div class="amount"><span class="label">{label}</span>'
        f'<svg viewBox="0 0 {wide} {high}" aria-hidden="true" style="--columns:'
        f"{drawn.columns};animation-duration:{drawn.columns * GROW_MS}ms;"
        f'animation-timing-function:steps({drawn.columns})"><path '
        f'd="{drawn.path}" stroke-width="{drawn.stroke:g}"/></svg>'
        f"<p><b>{memory:,.0f} MB</b>{more}</p></div>"
    )


def _row(item, about, fields):
    own = ' class="own"' if is_own(item) else ""
    return (
        f"\n<li{own}><h3>{escape(item['name'])}<small>{escape(about)}</small></h3>"
        f"{''.join(fields)}</li>"
    )


def _agents(data):
    many = by_memory(data["cli_dozen"])
    single = {item["id"]: item for item in data["cli_single"]["items"]}
    base = many[0]["peak_rss_mb"]
    rows = []
    for item in many:
        ratio = "" if is_own(item) else times(item["peak_rss_mb"], base)
        fields = [
            _field(single[item["id"]]["peak_rss_mb"], "One task"),
            _field(item["peak_rss_mb"], "12 tasks at once", ratio),
        ]
        rows.append(_row(item, item["version"], fields))
    return f'<ol class="rows two">{"".join(rows)}\n</ol>'


def _apps(data):
    items = by_memory(data["desktop"])
    base = items[0]["footprint_mb"]
    shown = {"fresh": [], "in use": []}
    for item in items:
        under = f"{item['processes']} processes"
        if item["state"] == "fresh" and not is_own(item):
            under = f"{times(item['footprint_mb'], base)}, {under}"
        field = _field(item["footprint_mb"], "Memory", under)
        shown[item["state"]].append(_row(item, item["version"], [field]))
    return (
        f'<h3 class="state">Just opened</h3>'
        f'<ol class="rows">{"".join(shown["fresh"])}\n</ol>'
        f'<h3 class="state">In use on a working day, so not like for like</h3>'
        f'<ol class="rows">{"".join(shown["in use"])}\n</ol>'
    )


def _html(table, label):
    """Write a table; it scrolls by itself where the page is narrow."""

    def row(cells_, tag):
        return "".join(
            f"<{tag}{' class=word' if at < table.words else ''}>{cell}</{tag}>"
            for at, cell in enumerate(cells_)
        )

    body = "".join(
        f"\n<tr{' class=own' if each.own else ''}>"
        + row(
            [
                f"<b>{escape(cell)}</b>" if best else escape(cell)
                for cell, best in zip(each.cells, each.best, strict=True)
            ],
            "td",
        )
        + "</tr>"
        for each in table.rows
    )
    return (
        f'<div class="scroll" tabindex="0" role="region" aria-label="{label}">'
        f"<table><caption>{label}</caption><thead><tr>{row(table.heads, 'th')}"
        f"</tr></thead><tbody>{body}\n</tbody></table></div>"
    )


def _layers():
    heads = "".join(f"<th><span>{' '.join(use)}</span></th>" for use, _ in USES)
    rows = "".join(
        f'\n<tr><th scope="row"><a class="layer" href="{GUIDES}{layer.guide}">'
        f"{layer.name}</a><p>{layer.adds}</p><code>{layer.path}</code></th>"
        + "".join(
            f'<td class="{"on" if (on := takes(top, layer.name)) else "off"}">'
            f'<i class="unseen">{"yes" if on else "no"}</i></td>'
            for _, top in USES
        )
        + "</tr>"
        for layer in LAYERS
    )
    return (
        '<table class="layers"><thead><tr><td></td>'
        f"{heads}</tr></thead><tbody>{rows}\n</tbody></table>"
    )


def _quick_start(page, readme):
    start = readme.split("\n## Quick start\n")[1].split("\n## ")[0]
    blocks = re.findall(r"^```\w+\n(.*?)\n```$", start, re.DOTALL | re.MULTILINE)
    if len(blocks) != page.count("<!-- made: code-"):
        raise SystemExit(f"the README's quick start has {len(blocks)} blocks of code")
    return {
        f"code-{number}": f"<pre><code>{escape(block, quote=False)}</code></pre>"
        for number, block in enumerate(blocks, 1)
    }
