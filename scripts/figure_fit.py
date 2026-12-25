"""Draw how the parts of Gotato stand on each other, and what is around them.

What is filled is Gotato, with a deeper blue for a lower layer. What has only an
outline is yours or a provider's. The layers are those of the figure beside the
table of layers, with the same blues.
"""

from typing import NamedTuple

from figure_ink import NAME, PLAIN, SMALL, Figure, Words

WIDTH = 880
SPOKEN = Words(
    "Your Go service takes the runtime alone, or its HTTP adapter. The gotato "
    "command and the desktop app are clients of the harness, one Daemon that stands "
    "on the same runtime. The runtime calls models through the model layer and keeps "
    "every Session in your store.",
    "你的 Go 服务可以直接使用运行时，也可以通过 HTTP 适配器使用。gotato 命令和桌面"
    "应用是 harness 的客户端，harness 是一个 Daemon，建立在同一个运行时上。运行时通过"
    "模型层调用模型，把每个会话保存在你的存储里。",
)
HIGH, TALL = 58, 78  # of a box around Gotato, and of a layer
NARROW = 200  # under which a box needs smaller words
ROWS = (0, 96, 212, 328, 444)  # the top of each row
BLACK, WHITE = "#000000", "#ffffff"


class Box(NamedTuple):
    """A box: its room, its color in the palette or none, and its words."""

    at: tuple
    size: tuple
    color: str
    name: Words
    adds: Words


BOXES = (
    Box((0, ROWS[0]), (276, HIGH), "", Words("Your Go service", "你的 Go 服务"), None),
    Box(
        (302, ROWS[0]),
        (276, HIGH),
        "soft",
        Words("The gotato command", "gotato 命令"),
        None,
    ),
    Box((604, ROWS[0]), (276, HIGH), "faint", Words("Desktop app", "桌面应用"), None),
    Box(
        (120, ROWS[1]),
        (156, TALL),
        "soft",
        Words("Adapters", "适配器"),
        Words("HTTP, SSE, MCP", "HTTP、SSE、MCP"),
    ),
    Box(
        (302, ROWS[1]),
        (578, TALL),
        "soft",
        Words("Harness", "Harness"),
        Words(
            "One Daemon: tools, rules, skills, MCP servers, sub-agents, schedules",
            "一个 Daemon：工具、规则、skill、MCP 服务器、子 agent、定时任务",
        ),
    ),
    Box(
        (0, ROWS[2]),
        (880, TALL),
        "own",
        Words("Runtime", "运行时"),
        Words(
            "The agent and its Sessions: the loop, the Context, compaction, one "
            "writer per Session",
            "agent 和它的会话：循环、上下文、压缩，每个会话只有一个写入者",
        ),
    ),
    Box(
        (0, ROWS[3]),
        (427, TALL),
        "deep",
        Words("Models", "模型层"),
        Words("Four provider APIs, retries, a catalog", "四种模型接口、重试、模型目录"),
    ),
    Box(
        (453, ROWS[3]),
        (427, TALL),
        "",
        Words("Your store", "你的存储"),
        Words("A database, files or memory", "数据库、文件或内存"),
    ),
    Box(
        (0, ROWS[4]),
        (427, HIGH),
        "",
        Words("Any model provider", "任何模型服务商"),
        None,
    ),
)
# From the bottom of one box to the top of another.
WAYS = (
    (60, ROWS[0] + HIGH, ROWS[2]),
    (198, ROWS[0] + HIGH, ROWS[1]),
    (440, ROWS[0] + HIGH, ROWS[1]),
    (742, ROWS[0] + HIGH, ROWS[1]),
    (198, ROWS[1] + TALL, ROWS[2]),
    (591, ROWS[1] + TALL, ROWS[2]),
    (213, ROWS[2] + TALL, ROWS[3]),
    (666, ROWS[2] + TALL, ROWS[3]),
    (213, ROWS[3] + TALL, ROWS[4]),
)


def fit(palette, still=False):
    """Draw the parts, from what you run down to the models and the store."""
    f = Figure(palette, (WIDTH, ROWS[4] + HIGH + 2), SPOKEN)
    for x, begins, ends in WAYS:
        f.line(f"M{x} {begins + 7}V{ends - 7}m-6-7l6 7 6-7", palette.second)
    for box in BOXES:
        _box(f, box)
    return f.render(still)


def _box(f, box):
    """Draw a box with its name, and what it adds under that."""
    (x, y), (wide, high) = box.at, box.size
    if box.color:
        f.box(box.at, box.size, getattr(f.p, box.color), radius=14)
        ink = WHITE if box.color == "deep" else BLACK
    else:
        edge = f' stroke="{f.p.second}" stroke-width="2"'
        f.box((x + 1, y + 1), (wide - 2, high - 2), "none", edge, radius=13)
        ink = f.p.ink
    middle = x + wide / 2
    if box.adds is None:
        f.text((middle, y + high / 2 + 6), box.name, NAME.at("middle"), ink)
        return
    f.text((middle, y + 33), box.name, NAME.at("middle"), ink)
    kind = SMALL if wide < NARROW else PLAIN
    f.text((middle, y + 56), box.adds, kind.at("middle"), ink)
