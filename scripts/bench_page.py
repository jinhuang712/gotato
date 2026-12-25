"""Write the parts of the site's page that hold numbers or code.

The page is written by hand but for the parts between <!-- made: name --> and
<!-- /made -->. These come from the dataset, and the code of the quick start
comes from the README, so a reader of either copies code that was tried once.
A part may stand on the page more than once, as a number does in both languages.
"""

import re
from html import escape

from bench_cells import HIGH, cells
from bench_figures import LAYERS, USES, takes
from bench_tables import by_memory, is_own, times

UNIT = 16  # the pitch of a cell in the page's drawings, which it scales
GROW_MS = 24  # for one column of cells, when a figure fills for the first time
GUIDES = "https://github.com/jinhuang712/gotato/blob/main/"
PART = re.compile(r"(<!-- made: ([\w-]+) -->).*?(<!-- /made -->)", re.DOTALL)

# The figures of the README hold the layers and their uses in English alone. This
# is their Chinese: the name of a layer with what it adds, and for each use, by
# the top layer it takes, its two short lines.
LAYER_ZH = {
    "Desktop app": ("桌面应用", "用 Go 绘制的 macOS 原生窗口"),
    "Harness": ("Harness", "Daemon 与 gotato 命令，自带工具和规则"),
    "Adapters": ("适配器", "HTTP 与 SSE 接口，以及 MCP 服务器的工具"),
    "Runtime": ("运行时", "会话保存在你的存储里，可在多个实例上运行"),
    "Agent": ("Agent", "内存中的一个 agent：循环、工具和上下文"),
    "Models": ("模型层", "四种模型接口，只依赖标准库"),
}
USE_ZH = {
    "Models": ("调用", "模型"),
    "Agent": ("单个", "agent"),
    "Adapters": ("Go", "服务"),
    "Harness": ("命令行", "与服务"),
    "Desktop app": ("桌面", "应用"),
}


def filled(page, readme, data):
    """Return the page with every part made again."""
    parts = {
        "agents": _agents(data),
        "desktop": _apps(data),
        "layers": _layers(),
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


def _both(chinese, english):
    """Say the same in both languages; the page shows the one a reader picked."""
    return f'<span class="zh">{chinese}</span><span class="en">{english}</span>'


ONE_TASK, TWELVE_TASKS = (
    _both("1 个任务", "One task"),
    _both("同时 12 个", "12 at once"),
)
PROCESSES = ("个进程", "processes")
JUST_OPENED = _both("刚打开", "Just opened")
IN_USE = _both(
    "已经用了一天，不能直接比较", "In use on a working day, so not like for like"
)


def _field(memory, label="", under=""):
    """Draw one amount of memory, with its number behind it."""
    drawn = cells(memory, UNIT)
    wide, high = drawn.columns * UNIT, HIGH * UNIT
    named = f'<span class="label">{label}</span>' if label else ""
    more = f"<small>{under}</small>" if under else ""
    return (
        f'<div class="amount">{named}'
        f'<svg viewBox="0 0 {wide} {high}" aria-hidden="true" style="--columns:'
        f"{drawn.columns};animation-duration:{drawn.columns * GROW_MS}ms;"
        f'animation-timing-function:steps({drawn.columns})"><path '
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
    shown = {"fresh": [], "in use": []}
    for item in items:
        chinese, english = (f"{item['processes']} {word}" for word in PROCESSES)
        if item["state"] == "fresh" and not is_own(item):
            ratio = times(item["footprint_mb"], base)
            chinese, english = f"{ratio}，{chinese}", f"{ratio}, {english}"
        field = _field(item["footprint_mb"], under=_both(chinese, english))
        shown[item["state"]].append(_row(item, [field]))
    return "".join(
        f'<p class="state">{title}</p><ol class="rows">{"".join(shown[state])}\n</ol>'
        for title, state in ((JUST_OPENED, "fresh"), (IN_USE, "in use"))
    )


def _layers():
    heads = "".join(
        f'<th scope="col">{_both("<br>".join(USE_ZH[top]), "<br>".join(use))}</th>'
        for use, top in USES
    )
    rows = "".join(
        f'\n<tr><th scope="row">{_layer(layer)}</th>'
        + "".join(
            f'<td class="{"on" if (on := takes(top, layer.name)) else "off"}">'
            f'<i class="unseen">{_both("用到", "yes") if on else _both("不用", "no")}'
            "</i></td>"
            for _, top in USES
        )
        + "</tr>"
        for layer in LAYERS
    )
    return (
        '<table class="layers"><thead><tr><td></td>'
        f"{heads}</tr></thead><tbody>{rows}\n</tbody></table>"
    )


def _layer(layer):
    name, adds = LAYER_ZH[layer.name]
    return (
        f'<a class="layer" href="{GUIDES}{layer.guide}">{_both(name, layer.name)}</a>'
        f"<p>{_both(adds, layer.adds)}</p><code>{layer.path}</code>"
    )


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
