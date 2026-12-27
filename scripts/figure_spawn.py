"""Draw an agent that hands one coding job to twelve others, in three waves.

The main Session is the row on top, and each sub-agent a block of nine squares
under it. A tool call falls from the row into its block, the block fills while
the sub-agent works, and the result rises into the row again. As the first
results of a wave arrive, the calls of the next one leave. The job is an example,
and so are its twelve tasks.
"""

from typing import NamedTuple

from figure_ink import HEAD_LINE, QUIET, QUIET_SMALL, SMALL, Figure, Words, moving

SPOKEN = Words(
    "To add passkey sign-in, a main agent starts twelve subagents in "
    "three waves, with one tool call for each. Four explore, four build and four "
    "check, side by side. Each is a Session of its own in the same Daemon, and its "
    "result comes back to the main agent as a message.",
    "以通行密钥登录为例，主 Agent 分三批启动十二个子 Agent，每个一次工具调用。"
    "四个探索，四个实现，四个验证，同一批并行工作。每个子 Agent 都是同一个 Daemon 里"
    "独立的会话，完成后把结果作为消息发回主 Agent。",
)

# Seconds. Every mark has one movement for all twelve, and starts it at its own time.
LOOP, WAVE, CALL = 9.9, 2.9, 0.22  # the whole, and from one wave or call to the next
TRAVEL, FULL = 0.75, 7.2  # of a square on its way, and that a filled one stays so
AT_ONCE = 0.02
FILL_MIDPOINT = 0.06  # halfway to the first bright frame
JUMPS = "animation-timing-function:step-end"  # yellow fades to blue through green
# The moment that the figure opens with, and that a still one shows: the first wave
# is done, the second one reports, and the calls of the third are on their way.
OPENS = 2 * WAVE + 0.72
TRAIL = ((0.13, 0.16), (0.065, 0.38), (0, 1))  # how late a square follows, how strong

WIDTH, LEFT = 880, 5
PITCH, SIDE = 23, 19  # of the squares of the main Session
SMALL_PITCH, SMALL_SIDE = 19, 16  # and of a sub-agent
LANE = 3 * PITCH  # each sub-agent stands under three squares of the main Session
MAIN_Y, WORK_Y = 34, 130
MIDDLE = WORK_Y + SMALL_PITCH + (SMALL_SIDE - SIDE) / 2
KEY_Y, KEY_SIDE = 4, 14
# A block fills from its middle, where the call lands, and then around it.
AROUND = ((1, 1), (1, 0), (2, 0), (2, 1), (2, 2), (1, 2), (0, 2), (0, 1), (0, 0))


class Wave(NamedTuple):
    """Sub-agents at work side by side: what for, and how long each one takes."""

    name: Words
    tasks: tuple
    works: tuple


WAVES = (
    Wave(
        Words("Explore", "探索"),
        (
            Words("Auth code", "登录代码"),
            Words("Callers", "调用方"),
            Words("API docs", "接口文档"),
            Words("Issues", "历史问题"),
        ),
        (1.6, 1, 2, 1.4),
    ),
    Wave(
        Words("Build", "实现"),
        (
            Words("Database", "数据库"),
            Words("Server", "服务端"),
            Words("Web page", "网页"),
            Words("Mobile", "移动端"),
        ),
        (1, 2, 1.6, 2),
    ),
    Wave(
        Words("Check", "验证"),
        (
            Words("Security", "安全审查"),
            Words("Unit tests", "单元测试"),
            Words("UI tests", "界面测试"),
            Words("Docs", "文档"),
        ),
        (1.6, 1, 2, 1.4),
    ),
)


def spawn(palette, still=False):
    """Draw a Session and the twelve that it starts."""
    f = Figure(palette, (WIDTH, 240), SPOKEN)
    # What grows does so around its own middle.
    f.moves.append(".spawn-cell{transform-box:fill-box;transform-origin:center}")
    _heading(f)
    for number, wave in enumerate(WAVES):
        left = LEFT + number * (len(wave.tasks) * LANE + PITCH)
        if number:
            _main_cell(f, left - PITCH, ' class="spawn-join"')
        # On a phone, each group of four has its own row.
        if f.on_page:
            f.marks.append(
                f'<g data-stack="translate({LEFT - left} {48 + 240 * number})">'
            )
        for lane, task in enumerate(wave.tasks):
            called = number * WAVE + lane * CALL
            _lane(f, left + lane * LANE, task, called, wave.works[lane])
        middle = left + (len(wave.tasks) * LANE - PITCH + SIDE) / 2
        f.text((middle, 229), wave.name, HEAD_LINE.at("middle"))
        if f.on_page:
            f.marks.append("</g>")
    return f.render(still)


def _heading(f):
    """Name the main Session and its job, and say what its two marks are."""
    base = KEY_Y + 12
    f.text((LEFT, base), Words("Main agent", "主 Agent"), HEAD_LINE)
    job = Words("Add passkey sign-in", "添加通行密钥登录")
    f.text((103, base), job, QUIET)
    keys = (
        (
            472,
            f.p.tool,
            Words("12 calls, one per subagent", "12 次调用，每个子 Agent 一次"),
        ),
        (708, f.p.deep, Words("12 results come back", "12 份结果发回")),
    )
    for row, (x, color, words) in enumerate(keys, start=1):
        if f.on_page:
            f.marks.append(f'<g data-stack="translate({LEFT - x} {24 * row})">')
        f.box((x, KEY_Y), (KEY_SIDE, KEY_SIDE), color)
        f.text((x + KEY_SIDE + 7, base), words, SMALL)
        if f.on_page:
            f.marks.append("</g>")


def _lane(f, left, task, called, works):
    """Draw a sub-agent under the main Session, and what goes between the two."""
    x, middle = left + PITCH, left + PITCH + SIDE / 2
    lands, leaves = called + TRAVEL, called + TRAVEL + works
    f.line(f"M{middle} {MAIN_Y + SIDE + 7}V{WORK_Y - 7}", f.p.empty)
    _main_cell(f, left)
    _calling_cell(f, x, called, works)
    _main_cell(f, x + PITCH)
    corner = middle - SMALL_PITCH - SMALL_SIDE / 2
    for step, (column, row) in enumerate(AROUND):
        at = (corner + column * SMALL_PITCH, WORK_Y + row * SMALL_PITCH)
        _working_cell(f, at, lands + step * works / len(AROUND))
    _packet(f, x, called, "down", f.p.tool)
    _packet(f, x, leaves, "up", f.p.deep)
    f.text((middle, 204), task, QUIET_SMALL.at("middle"))


def _main_cell(f, x, extra=""):
    f.box((x, MAIN_Y), (SIDE, SIDE), f.p.own, extra)


def _age(starts):
    """Give how long ago a movement started when the figure opens."""
    return (OPENS - starts) % LOOP


def _moves(f, name, starts, states):
    """Let a mark go through states, each a second of its movement and its CSS."""
    if not any(f"@keyframes {name}{{" in move for move in f.moves):
        steps = "".join(f"{100 * at / LOOP:.4g}%{{{css}}}" for at, css in states)
        f.moves.append(f"@keyframes {name}{{{steps}}}")
    return moving(name, LOOP, -_age(starts))


def _calling_cell(f, x, called, works):
    """Draw where a call leaves the main Session, and where its result arrives."""
    back = 2 * TRAVEL + works
    own, tool, deep = (f"fill:{color}" for color in (f.p.own, f.p.tool, f.p.deep))
    move = _moves(
        f,
        f"spawn-main{works * 10:g}",
        called,
        (
            (0, f"{tool};transform:scale(.8)"),
            (0.12, f"{tool};transform:scale(1.25)"),
            (0.35, f"{tool};transform:none"),
            (TRAVEL, f"{tool};{JUMPS}"),
            (TRAVEL + AT_ONCE, own),
            (back - 0.06, f"{own};transform:none"),
            (back, f"{deep};transform:scale(1.35)"),
            (back + 0.35, f"{deep};transform:none"),
            (LOOP - 0.6, deep),
            (LOOP - 0.3, f"{own};transform:none"),
            (LOOP - AT_ONCE, f"{own};transform:scale(.8);{JUMPS}"),
            (LOOP, f"{tool};transform:scale(.8)"),
        ),
    )
    age = _age(called)
    color = f.p.own
    if age < TRAVEL:
        color = f.p.tool
    elif age >= back:
        color = f.p.deep
    f.box((x, MAIN_Y), (SIDE, SIDE), color, f' class="spawn-cell"{move}')


def _working_cell(f, at, fills):
    """Draw a square of a sub-agent, which fills as the work goes on."""
    empty, own, soft = (f"fill:{color}" for color in (f.p.empty, f.p.own, f.p.soft))
    move = _moves(
        f,
        "spawn-work",
        fills,
        (
            (0, f"{empty};transform:scale(.55)"),
            (0.12, f"{own};transform:scale(1.18)"),
            (0.5, f"{soft};transform:none"),
            (FULL, f"{soft};transform:none"),
            (FULL + 0.4, f"{empty};transform:none"),
            (LOOP - 0.1, f"{empty};transform:none"),
            (LOOP, f"{empty};transform:scale(.55)"),
        ),
    )
    color = f.p.soft if FILL_MIDPOINT < _age(fills) < FULL else f.p.empty
    size = (SMALL_SIDE, SMALL_SIDE)
    f.box(at, size, color, f' class="spawn-cell"{move}')


def _packet(f, x, leaves, way, color):
    """Draw a call or a result on its way, and the trail that it leaves."""
    ends = (MAIN_Y, MIDDLE) if way == "down" else (MIDDLE, MAIN_Y)
    parts = 10
    path = [
        (part / parts * TRAVEL, f"transform:translateY({_gone(part / parts, ends)}px)")
        for part in range(parts + 1)
    ]
    for late, strength in TRAIL:
        lasts = TRAVEL - late  # the trail is gone as the square arrives
        shown = [
            (0, "opacity:1"),
            (lasts, f"opacity:1;{JUMPS}"),
            (lasts + AT_ONCE, "opacity:0"),
            (LOOP, "opacity:0"),
        ]
        name = f"spawn-{way}{late * 1000:g}"
        move = _moves(f, name, leaves + late, path + shown)
        age = _age(leaves + late)
        at = _gone(min(age / TRAVEL, 1), ends)
        extra = f' fill-opacity="{strength}" opacity="{age <= lasts:d}"'
        extra += f' transform="translate(0 {at})"{move}'
        f.box((x, 0), (SIDE, SIDE), color, extra)


def _gone(part, ends):
    """Give where a square is after a part of its way, slow at both ends."""
    begins, stops = ends
    return round(begins + (stops - begins) * part * part * (3 - 2 * part), 1)
