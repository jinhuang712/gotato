"""Write the benchmark section of the README from the dataset.

bench_readme.tmpl holds the words, and this module fills in the numbers.
"""

import pathlib
from string import Template

import bench_tables as tables
from bench_tables import at_most, gotato, is_own

TEMPLATE = pathlib.Path(__file__).with_name("bench_readme.tmpl")


def section(data):
    """Return the body of the README's section Benchmarks."""
    meta = data["meta"]
    single, dozen = data["cli_single"], data["cli_dozen"]
    many = [i for i in tables.by_memory(dozen) if not is_own(i)]
    crowd = at_most(gotato(data["many"]))
    others = [i for i in tables.by_sessions(data) if not is_own(i)]
    words = {
        **{name: meta[name] for name in ("machine", "os", "go", "model")},
        "passed": single["passed"] + dozen["passed"],
        "total": single["total"] + dozen["total"],
        "agents_memory": f"{gotato(dozen)['peak_rss_mb']:.0f} MB",
        "agents_least": f"{many[0]['peak_rss_mb']:,.0f}",
        "agents_most": f"{many[-1]['peak_rss_mb']:,.0f} MB",
        "agents_date": dozen["date"],
        "app_memory": f"{gotato(data['desktop'])['footprint_mb']:.0f} MB",
        "app_date": data["desktop"]["date"],
        "terminal_date": data["tui"]["date"],
        "one_task": _markdown(tables.one_task(data)),
        "many_sessions": crowd["sessions"],
        "many_memory": f"{crowd['footprint_mb']:.0f} MB",
        "many_least": f"{at_most(others[0])['footprint_mb']:,.0f}",
        "many_most": f"{at_most(others[-1])['footprint_mb']:,.0f} MB",
        "many_cpu": tables.core(crowd["cpu_pct"]),
        "start_time": tables.milliseconds(gotato(data["start"])["wall_s"]),
        "many_date": data["many"]["date"],
        "many": _markdown(tables.many(data)),
        "start_date": data["start"]["date"],
        "start": _markdown(tables.start(data)),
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
