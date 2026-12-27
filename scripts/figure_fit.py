"""Draw the four parts of Gotato on each other, and what is around them.

What is filled is Gotato, with a deeper blue for a lower layer, and the four
parts have the larger names. A dashed blue edge is what you may leave out. What
has a gray outline is yours or a provider's. The layers are those of the figure
beside the table of layers, with the same blues.
"""

from typing import NamedTuple

from figure_ink import HEAD_LINE, PLAIN, SMALL, Figure, Type, Words

WIDTH = 880
SPOKEN = Words(
    "Gotato has four parts. Desktop is the harness in an app window, and the gotato "
    "command is the harness in a terminal. Harness is one Daemon that stands on "
    "Runtime. Runtime, made of core and runtime, runs the agent and keeps every "
    "Session in your store. Models is a gateway to model APIs inside the same "
    "process. It speaks four protocols and retries with backoff when a provider "
    "limits the rate. Your Go service can use Runtime with no Daemon, directly or "
    "through the optional HTTP and MCP adapters.",
    "Gotato 有四个部分。桌面应用是窗口里的 harness，gotato 命令是终端里的 harness。"
    "Harness 是一个 Daemon，建立在运行时上。运行时由 core 和 runtime 组成，负责运行 "
    "agent，并把每个会话保存在你的存储里。模型层是同一进程内的模型 API 网关，支持四种"
    "协议，遇到服务商限流时退避重试。你的 Go 服务不需要 Daemon，可以直接使用运行时，"
    "也可以通过可选的 HTTP 和 MCP 适配器使用。",
)
TALL, LOW = 78, 46  # of a box with two lines, and of one with its name alone
NARROW = 200  # under which a box needs smaller words
ROWS = (0, 112, 224, 336, 448)  # the top of each row
BLACK, WHITE = "#000000", "#ffffff"
PART = Type(19, bold=True)
OPTIONAL = "optional"  # in place of a color


class Box(NamedTuple):
    """A box: its room, its color in the palette or none, and its words."""

    at: tuple
    size: tuple
    color: str
    name: Words
    adds: Words
    kind: Type = HEAD_LINE


BOXES = (
    Box(
        (0, ROWS[0]),
        (276, TALL),
        "",
        Words("Your Go service", "你的 Go 服务"),
        Words("Imports Runtime, no Daemon", "直接引入运行时，不需要 Daemon"),
    ),
    Box(
        (302, ROWS[0]),
        (276, TALL),
        "soft",
        Words("gotato command", "gotato 命令"),
        Words("The harness in a terminal", "在终端里使用 harness"),
    ),
    Box(
        (604, ROWS[0]),
        (276, TALL),
        "faint",
        Words("Desktop", "桌面应用"),
        Words("The harness in an app window", "在应用窗口里使用 harness"),
        PART,
    ),
    Box(
        (120, ROWS[1]),
        (156, TALL),
        OPTIONAL,
        Words("Adapters", "适配器"),
        Words("HTTP, MCP (optional)", "HTTP、MCP（可选）"),
    ),
    Box(
        (302, ROWS[1]),
        (578, TALL),
        "soft",
        Words("Harness", "Harness"),
        Words(
            "One daemon manages tools, rules, skills, MCP servers and subagents",
            "一个 Daemon 管理工具、规则、技能、MCP 服务器和子 Agent",
        ),
        PART,
    ),
    Box(
        (0, ROWS[2]),
        (880, TALL),
        "own",
        Words("Runtime", "运行时"),
        Words(
            "core runs the agent loop. runtime saves sessions and compacts context.",
            "core 驱动 Agent 循环，runtime 保存会话、压缩上下文",
        ),
        PART,
    ),
    Box(
        (0, ROWS[3]),
        (578, TALL),
        "deep",
        Words("Models", "模型层"),
        Words(
            "An in-process API gateway with four protocols and backoff on rate limits",
            "进程内的模型 API 网关，支持四种协议，遇到限流时退避重试",
        ),
        PART,
    ),
    Box(
        (604, ROWS[3]),
        (276, TALL),
        "",
        Words("Your store", "你的存储"),
        Words("A database, files or memory", "数据库、文件或内存"),
    ),
    Box(
        (0, ROWS[4]),
        (578, LOW),
        "",
        Words("Model provider", "模型服务商"),
        None,
    ),
)
# From the bottom of one box to the top of another.
WAYS = (
    (60, ROWS[0] + TALL, ROWS[2]),
    (198, ROWS[0] + TALL, ROWS[1]),
    (440, ROWS[0] + TALL, ROWS[1]),
    (742, ROWS[0] + TALL, ROWS[1]),
    (198, ROWS[1] + TALL, ROWS[2]),
    (591, ROWS[1] + TALL, ROWS[2]),
    (289, ROWS[2] + TALL, ROWS[3]),
    (742, ROWS[2] + TALL, ROWS[3]),
    (289, ROWS[3] + TALL, ROWS[4]),
)


def fit(palette, still=False):
    """Draw the parts, from what you run down to the models and the store."""
    f = Figure(palette, (WIDTH, ROWS[4] + LOW), SPOKEN)
    for x, begins, ends in WAYS:
        f.line(f"M{x} {begins + 7}V{ends - 7}m-6-7l6 7 6-7", palette.second)
    for box in BOXES:
        _box(f, box)
    return f.render(still)


def _box(f, box):
    """Draw a box with its name, and what it adds under that."""
    (x, y), (wide, high) = box.at, box.size
    if box.color and box.color != OPTIONAL:
        f.box(box.at, box.size, getattr(f.p, box.color), radius=14)
        ink = WHITE if box.color == "deep" else BLACK
    else:
        color = f.p.own if box.color else f.p.second
        dashes = ' stroke-dasharray="6 5"' if box.color else ""
        edge = f' stroke="{color}" stroke-width="2"{dashes}'
        f.box((x + 1, y + 1), (wide - 2, high - 2), "none", edge, radius=13)
        ink = f.p.ink
    middle = x + wide / 2
    if box.adds is None:
        f.text((middle, y + high / 2 + 5), box.name, box.kind.at("middle"), ink)
        return
    f.text((middle, y + 34), box.name, box.kind.at("middle"), ink)
    kind = SMALL if wide < NARROW else PLAIN
    f.text((middle, y + 58), box.adds, kind.at("middle"), ink)
