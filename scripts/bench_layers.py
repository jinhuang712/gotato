"""Write the site's table of layers, and which of them each use of Gotato takes."""

from typing import NamedTuple

from figure_ink import Words, both

GUIDES = "https://github.com/jinhuang712/gotato/blob/main/"


class Layer(NamedTuple):
    """One layer: its name, its modules or packages, what it adds, its guide."""

    name: Words
    path: str
    adds: Words
    guide: str
    color: str  # in the palette: a deeper blue is a lower layer


DESKTOP = Layer(
    Words("Desktop app", "桌面应用"),
    "apps/desktop",
    Words("A native macOS window, drawn in Go", "用 Go 绘制的 macOS 原生窗口"),
    "apps/desktop/README.md",
    "faint",
)
HARNESS = Layer(
    Words("Harness", "Harness"),
    "harness",
    Words(
        "A Daemon and the gotato command, with tools and rules",
        "Daemon 与 gotato 命令，自带工具和规则",
    ),
    "docs/harness/README.md",
    "soft",
)
ADAPTERS = Layer(
    Words("Adapters", "适配器"),
    "adapters/http, adapters/mcp",
    Words(
        "An HTTP and SSE API, and the tools of MCP servers",
        "HTTP 与 SSE 接口，以及 MCP 服务器的工具",
    ),
    "docs/runtime/specs/http.md",
    "soft",
)
RUNTIME = Layer(
    Words("Runtime", "运行时"),
    "core, runtime",
    Words(
        "The agent and its Sessions, in memory or in your store",
        "agent 和它的会话，保存在内存或你的存储里",
    ),
    "docs/runtime/README.md",
    "own",
)
MODELS = Layer(
    Words("Models", "模型层"),
    "models",
    Words(
        "Four provider APIs, on the standard library alone",
        "四种模型接口，只依赖标准库",
    ),
    "docs/models/specs/model.md",
    "deep",
)
# From the top down. A layer imports only the ones below it.
LAYERS = (DESKTOP, HARNESS, ADAPTERS, RUNTIME, MODELS)
# What a person builds, in two short lines, and the top layer it takes.
USES = (
    (Words("Model<br>calls", "调用<br>模型"), MODELS),
    (Words("One<br>agent", "单个<br>agent"), RUNTIME),
    (Words("Go<br>service", "Go<br>服务"), ADAPTERS),
    (Words("Command,<br>server", "命令行<br>与服务"), HARNESS),
    (Words("Desktop<br>app", "桌面<br>应用"), DESKTOP),
)
TAKEN, LEFT_OUT = Words("yes", "用到"), Words("no", "不用")


def table():
    """Return the table: a row for a layer, and a column for a use."""
    heads = "".join(f'<th scope="col">{both(use)}</th>' for use, _ in USES)
    rows = "".join(
        f'\n<tr><th scope="row">{_named(layer)}</th>'
        f"{''.join(_cell(layer, top) for _, top in USES)}</tr>"
        for layer in LAYERS
    )
    return (
        '<table class="layers"><thead><tr><td></td>'
        f"{heads}</tr></thead><tbody>{rows}\n</tbody></table>"
    )


def _cell(layer, top):
    """Fill the cell of a layer when a use that reaches up to top takes it."""
    taken = LAYERS.index(layer) >= LAYERS.index(top)
    color, said = (layer.color, TAKEN) if taken else ("off", LEFT_OUT)
    return f'<td class="{color}"><i class="unseen">{both(said)}</i></td>'


def _named(layer):
    return (
        f'<a class="layer" href="{GUIDES}{layer.guide}">{both(layer.name)}</a>'
        f"<p>{both(layer.adds)}</p><code>{layer.path}</code>"
    )
