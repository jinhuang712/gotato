"""Draw an agent that starts three others with one tool call each.

The main Session goes on with its own work. Each sub-agent is a Session of its
own beside it, and its report comes back as a message.
"""

from typing import NamedTuple

from figure_ink import HEAD_LINE, QUIET, SMALL, Figure, Words, moving

SPOKEN = Words(
    "A Session starts three sub-agents with tool calls and works on. Each of them "
    "is a Session of its own, and its report comes back as a message.",
    "一个会话用工具调用启动三个子 agent，自己继续工作。每个子 agent 都是独立的会话，"
    "完成后把结果作为消息发回来。",
)
LOOP_S, ENDS, STEP_S = 11, 10.7, 0.34
PITCH, SIDE, LEFT, WIDTH = 28, 24, 176, 880
COLUMNS = (WIDTH - LEFT) // PITCH
MAIN_Y, LANE_Y, LANE_STEP = 10, 74, 46


class Helper(NamedTuple):
    """A sub-agent: its task, where it starts, and how many steps it takes."""

    task: Words
    starts: int
    steps: int


# The one that starts first is the lowest and the last to report, so that no line
# crosses a row of steps.
HELPERS = (
    Helper(Words("Read the logs", "读日志"), 5, 4),
    Helper(Words("Find the callers", "找出调用方"), 4, 10),
    Helper(Words("Write the test", "写测试"), 3, 16),
)


def spawn(palette, still=False):
    """Draw a Session and the three that it starts."""
    f = Figure(palette, (WIDTH, LANE_Y + LANE_STEP * len(HELPERS) + 4), SPOKEN)
    f.text((0, MAIN_Y + 18), Words("Main agent", "主 agent"), HEAD_LINE)
    calls = {helper.starts for helper in HELPERS}
    reports = {_reports(helper) for helper in HELPERS}
    for column in range(COLUMNS):
        color = f.p.own
        if column in calls:
            color = f.p.tool
        elif column in reports:
            color = f.p.deep
        _cell(f, (column, MAIN_Y), color)
    for lane, helper in enumerate(HELPERS):
        _lane(f, LANE_Y + lane * LANE_STEP, helper)
    return f.render(still)


def _reports(helper):
    """Give the column of the main Session at which a report arrives."""
    return helper.starts + helper.steps + 2


def _x(column):
    return LEFT + column * PITCH


def _seen_from(f, column):
    """Let a mark appear as the main Session reaches a column."""
    name = f"s{column}"
    if not any(f"@keyframes {name}{{" in move for move in f.moves):
        at = 0.3 + column * STEP_S
        f.turns(
            name, LOOP_S, [(0, "opacity:0"), (at, "opacity:1"), (ENDS, "opacity:0")]
        )
    return moving(name, LOOP_S)


def _cell(f, at, color):
    column, y = at
    f.box((_x(column), y), (SIDE, SIDE), color, _seen_from(f, column))


def _lane(f, y, helper):
    """Draw a sub-agent: the call, its steps, and the report that goes up."""
    middle = y + SIDE / 2
    f.text((0, y + 17), helper.task, QUIET)
    call = _x(helper.starts) + SIDE / 2
    top = MAIN_Y + SIDE + 6
    seen = _seen_from(f, helper.starts)
    f.line(f"M{call} {top}V{middle - 8}q0 8 8 8H{call + 12}", f.p.tool, seen)
    for step in range(helper.steps):
        _cell(f, (helper.starts + 1 + step, y), f.p.soft)
    last = _x(helper.starts + helper.steps) + SIDE
    up = _x(_reports(helper)) + SIDE / 2
    done = _seen_from(f, _reports(helper))
    f.line(f"M{last + 6} {middle}H{up - 8}q8 0 8-8V{top}m-6 7l6-7 6 7", f.p.deep, done)
    f.text((up + 12, y + 17), Words("reports", "发回结果"), SMALL, extra=done)
