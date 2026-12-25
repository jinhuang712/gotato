"""Draw the Sessions that one Daemon works on, step by step.

A row is a Session and a cell is a step of it. A step is light while the model
replies and yellow while a tool runs, and it is blue once it is stored. When a
row is long enough it is compacted into its first cell, and the Session goes on.
The Sessions do not wait for each other, so every row has a pace of its own.
"""

from typing import NamedTuple

from figure_ink import PAGE, SMALL, Figure, Words, moving

# Who asked for the Sessions, and how many of the 12 are theirs.
ASKERS = (
    (Words("HTTP API", "HTTP 接口"), 4),
    (Words("Command", "命令行"), 2),
    (Words("Desktop app", "桌面应用"), 3),
    (Words("Schedule", "定时任务"), 1),
    (Words("Sub-agents", "子 agent"), 2),
)
STATES = (
    ("soft", Words("Model replies", "模型回复")),
    ("tool", Words("Tool runs", "工具运行")),
    ("own", Words("Stored", "已写入存储")),
    ("deep", Words("Compacted", "压缩成摘要")),
)
SPOKEN = Words(
    "12 Sessions at work in one Daemon, each at its own pace. A step is stored "
    "before the next begins, and a long Session is compacted and goes on.",
    "一个 Daemon 里有 12 个会话在工作，各走各的节奏。每一步写入存储后才开始下一步，"
    "太长的会话压缩后继续。",
)
WORKS = 0.88  # of a row's time, after which it is compacted
STEP_S = 0.62  # for one step of the quickest row
SLOWER_S = 0.055  # that each next pace adds to a step
PACES = (3, 0, 5, 8, 2, 6, 1, 7, 4, 9, 0, 6)  # of the rows, so no two that touch agree
CYCLE, TOOLS = 11, 4  # about so many of a cycle's steps run a tool
SIDE = 0.86  # of a pitch, that a cell takes
APART = 9  # between the Sessions of two askers


class Board(NamedTuple):
    """The measures of a board."""

    columns: int  # in a row
    pitch: float  # from one cell to the next
    names: float  # the room of the names
    legend: float  # where the legend begins


FILE = Board(columns=34, pitch=22, names=132, legend=132)
IN_PAGE = Board(columns=17, pitch=24, names=112, legend=0)


def _tool(row, column):
    """Tell whether a step runs a tool."""
    return (row * 7 + column * 5 + row * column) % CYCLE < TOOLS


def _phase(row, board):
    """Give how far into its time a row is as the figure begins."""
    return (0.31 + row * 0.377) % WORKS + 0.5 / board.columns


def _states(figure, board, column, kind):
    """List what a step goes through, over a time of 1."""
    step = WORKS / board.columns
    begins = column * step
    return [
        (0, figure.p.empty),
        (begins, figure.p.tool if kind == "t" else figure.p.soft),
        (begins + step, figure.p.own),
        (WORKS + 0.03 + 0.03 * column / board.columns, figure.p.empty),
    ]


def _now(states, phase):
    return [color for start, color in states if start <= phase][-1]


def board(palette, still=False):
    """Draw 12 Sessions at work in one Daemon."""
    size = IN_PAGE if palette is PAGE else FILE
    rows = sum(count for _, count in ASKERS)
    high = rows * size.pitch + APART * (len(ASKERS) - 1) + 40
    wide = size.names + size.columns * size.pitch
    f = Figure(palette, (wide, high), SPOKEN)
    _name_the_moves(f, size)
    row, y = 0, 0.0
    for asker, count in ASKERS:
        f.text((0, y + size.pitch * 0.68), asker, SMALL)
        for _ in range(count):
            _session(f, size, row, y)
            row, y = row + 1, y + size.pitch
        y += APART
    _legend(f, size, high - 6)
    return f.render(still)


def _name_the_moves(f, size):
    for column in range(1, size.columns):
        for kind in "mt":
            states = _states(f, size, column, kind)
            # The movement is written over a hundred seconds, and runs in those
            # of its row.
            f.turns(
                f"b{kind}{column}",
                100,
                [(100 * start, f"fill:{color}") for start, color in states],
            )


def _session(f, size, row, y):
    """Draw one Session: what was compacted, and then its steps."""
    side = (size.pitch * SIDE,) * 2
    seconds = size.columns * (STEP_S + SLOWER_S * PACES[row]) / WORKS
    phase = _phase(row, size)
    f.box((size.names, y), side, f.p.deep)
    for column in range(1, size.columns):
        kind = "t" if _tool(row, column) else "m"
        now = _now(_states(f, size, column, kind), phase)
        moves = moving(
            f"b{kind}{column}", round(seconds, 2), -round(phase * seconds, 2)
        )
        f.box((size.names + column * size.pitch, y), side, now, moves)


def _legend(f, size, y):
    """Name the colors under the board, one after the other."""
    x, step = size.legend, (f.size[0] - size.legend) / len(STATES)
    for name, words in STATES:
        f.box((x, y - 11), (12, 12), getattr(f.p, name))
        f.text((x + 18, y), words, SMALL._replace(dim=True))
        x += step
