"""Write the benchmark section of the README from the dataset.

bench_readme.tmpl holds the words, and this module fills in the numbers.
"""

import pathlib
from string import Template

import bench_tables as tables
from bench_tables import by_memory

TEMPLATE = pathlib.Path(__file__).with_name("bench_readme.tmpl")


def section(data):
    """Return the body of the README's section Benchmarks."""
    meta, many = data["meta"], by_memory(data["cli_dozen"])
    single, dozen = data["cli_single"], data["cli_dozen"]
    words = {
        **{name: meta[name] for name in ("machine", "os", "go", "model")},
        "passed": single["passed"] + dozen["passed"],
        "total": single["total"] + dozen["total"],
        "agents_memory": f"{many[0]['peak_rss_mb']:.0f} MB",
        "agents_least": f"{many[1]['peak_rss_mb']:,.0f}",
        "agents_most": f"{many[-1]['peak_rss_mb']:,.0f} MB",
        "agents_date": dozen["date"],
        "app_memory": f"{by_memory(data['desktop'])[0]['footprint_mb']:.0f} MB",
        "app_date": data["desktop"]["date"],
        "app_note": data["desktop"]["note"],
        "terminal_date": data["tui"]["date"],
        "one_task": _markdown(tables.one_task(data)),
        "twelve_tasks": _markdown(tables.twelve_tasks(data)),
        "desktop": _markdown(tables.desktop(data)),
        "terminal": _markdown(tables.terminal(data)),
        "alone": _markdown(tables.alone(data)),
    }
    return Template(TEMPLATE.read_text(encoding="utf-8").strip()).substitute(words)


def _markdown(table):
    rule = ["---" if at < table.words else "---:" for at in range(len(table.heads))]
    rows = [table.heads, rule, *(_cells(row) for row in table.rows)]
    return "\n".join(f"| {' | '.join(row)} |" for row in rows)


def _cells(row):
    """Set Gotato's name and the lowest number of each column in bold."""
    return [
        f"**{cell}**" if best or (row.own and at == 0) else cell
        for at, (cell, best) in enumerate(zip(row.cells, row.best, strict=True))
    ]
