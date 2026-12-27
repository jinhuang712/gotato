"""Draw an agent that hands one coding job to twelve others, in three waves.

The main Session makes one tool call for each of them and goes on with its own
work. Each sub-agent is a Session of its own in the same Daemon, and its result
comes back as a message. The job is an example, and so are its twelve tasks.
"""

from typing import NamedTuple

from figure_ink import HEAD_LINE, QUIET, SMALL, Figure, Words, moving

SPOKEN = Words(
    "To add passkey sign-in, a main agent starts twelve subagents in "
    "three waves, with one tool call for each. Four explore, four build and four "
    "check, side by side. Each is a Session of its own in the same Daemon, and its "
    "result comes back to the main agent as a message.",
    "以通行密钥登录为例，主 Agent 分三批启动十二个子 Agent，每个一次工具调用。"
    "四个探索，四个实现，四个验证，同一批并行工作。每个子 Agent 都是同一个 Daemon 里"
    "独立的会话，完成后把结果作为消息发回主 Agent。",
)
# The figure opens as it stands at the end, and holds that before it plays again.
LOOP_S, HOLD_S, STEP_S = 12.5, 2.2, 0.27
WAITING = "opacity:.22"  # so that the whole job shows while it plays
PITCH, SIDE, WIDTH = 26, 22, 880
COLUMNS = (WIDTH + PITCH - SIDE) // PITCH
MAIN_Y, NAME_Y, LANE_Y = 34, 94, 106
KEY_Y, KEY_SIDE = 4, 14


class Wave(NamedTuple):
    """Sub-agents at work side by side: what for, and when each one is done.

    The first to report is the highest, so that no line crosses a row of steps.
    """

    name: Words
    starts: int  # the column of the first call; each task has one
    works: int  # how many columns later the work begins
    tasks: tuple
    steps: tuple


WAVES = (
    Wave(
        Words("Explore", "探索"),
        0,
        5,
        (
            Words("Auth code", "登录代码"),
            Words("Callers", "调用方"),
            Words("API docs", "接口文档"),
            Words("Past issues", "历史问题"),
        ),
        (2, 3, 4, 5),
    ),
    Wave(
        Words("Build", "实现"),
        11,
        5,
        (
            Words("Database", "数据库"),
            Words("Server API", "服务端接口"),
            Words("Web page", "网页"),
            Words("Mobile app", "移动应用"),
        ),
        (2, 3, 5, 6),
    ),
    Wave(
        Words("Check", "验证"),
        23,
        4,
        (
            Words("Security", "安全审查"),
            Words("Unit tests", "单元测试"),
            Words("UI tests", "界面测试"),
            Words("Docs", "文档"),
        ),
        (2, 3, 4, 5),
    ),
)
LANES = max(len(wave.tasks) for wave in WAVES)


def spawn(palette, still=False):
    """Draw a Session and the twelve that it starts."""
    f = Figure(palette, (WIDTH, LANE_Y + LANES * PITCH), SPOKEN)
    _heading(f)
    each = [(wave, lane) for wave in WAVES for lane in range(len(wave.tasks))]
    calls = {wave.starts + lane for wave, lane in each}
    reports = {_reports(wave, lane) for wave, lane in each}
    for column in range(COLUMNS):
        color = f.p.own
        if column in calls:
            color = f.p.tool
        elif column in reports:
            color = f.p.deep
        _cell(f, (column, MAIN_Y), color)
    for wave in WAVES:
        _wave(f, wave)
    return f.render(still)


def _heading(f):
    """Name the main Session and its job, and say what its two marks are."""
    base = KEY_Y + 12
    f.text((0, base), Words("Main agent", "主 Agent"), HEAD_LINE)
    job = Words("Add passkey sign-in", "添加通行密钥登录")
    f.text((98, base), job, QUIET)
    keys = (
        (
            452,
            f.p.tool,
            Words("12 calls, one per subagent", "12 次调用，每个子 Agent 一次"),
        ),
        (694, f.p.deep, Words("12 results come back", "12 份结果发回")),
    )
    for x, color, words in keys:
        f.box((x, KEY_Y), (KEY_SIDE, KEY_SIDE), color)
        f.text((x + KEY_SIDE + 7, base), words, SMALL)


def _reports(wave, lane):
    """Give the column of the main Session at which a result arrives."""
    return wave.starts + wave.works + wave.steps[lane]


def _x(column):
    return column * PITCH


def _seen_from(f, column):
    """Let a mark light up as the main Session reaches a column."""
    name = f"s{column}"
    if not any(f"@keyframes {name}{{" in move for move in f.moves):
        at = HOLD_S + 0.3 + column * STEP_S
        f.turns(name, LOOP_S, [(0, "opacity:1"), (HOLD_S, WAITING), (at, "opacity:1")])
    return moving(name, LOOP_S)


def _cell(f, at, color):
    column, y = at
    f.box((_x(column), y), (SIDE, SIDE), color, _seen_from(f, column))


def _wave(f, wave):
    """Draw a wave: its calls, the steps of each sub-agent, and its results."""
    half, last = SIDE / 2, len(wave.tasks) - 1
    trunk, under = _x(wave.starts) + half, MAIN_Y + SIDE + 5
    rail, foot = under + 9, LANE_Y + last * PITCH + half
    # One path, since lines that lie on each other would show while they wait.
    calls = [f"M{trunk} {under}V{foot - 6}q0 6 6 6h4"]
    calls += [f"M{trunk + lane * PITCH} {under}V{rail}" for lane in range(1, last + 1)]
    calls.append(f"M{trunk} {rail}H{trunk + last * PITCH}")
    calls += [f"M{trunk} {LANE_Y + lane * PITCH + half}h10" for lane in range(last)]
    f.line("".join(calls), f.p.tool, _seen_from(f, wave.starts + last))
    f.text((trunk + 16, NAME_Y), wave.name, HEAD_LINE)
    for lane, task in enumerate(wave.tasks):
        y = LANE_Y + lane * PITCH
        f.text((trunk + 16, y + 16), task, QUIET)
        for step in range(wave.steps[lane]):
            _cell(f, (wave.starts + wave.works + step, y), f.p.soft)
        up = _x(_reports(wave, lane)) + half
        done = _seen_from(f, _reports(wave, lane))
        path = f"M{up - half} {y + half}h{half - 7}q7 0 7-7V{under}m-5 6l5-6 5 6"
        f.line(path, f.p.deep, done)
