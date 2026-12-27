"""Draw a subagent as what it is to the main agent: a tool call and its result.

One call is shown in full. It leaves the main thread with a prompt, a subagent does
the job in separate session, and the reply comes back into the same call, which
has waited for it. Under it are the twelve calls of the whole job, one for each
subagent, and the call above is the first of them. The job is an example, and so
are its tasks.

The page has one drawing for every width. On a phone, the stylesheet moves its groups
into a column, and shows the wires of .spawn-tall for those of .spawn-wide.
"""

from typing import NamedTuple

from figure_ink import Figure, Type, Words, moving

HEAD, BODY = Type(17, bold=True), Type(17)
QUIET, CODE, CODE_QUIET = Type(16, dim=True), Type(16), Type(16, dim=True)
CODE_HEAD = Type(17, bold=True)
MONO = "ui-monospace,SFMono-Regular,Menlo,Consolas,monospace"

# Seconds of the loop. The calls of a group leave one after the other and work side
# by side, and the next group starts when all of their replies are back.
LOOP, GROUP, FIRST, NEXT = 12, 3.6, 0.3, 0.2
TRAVEL, STEP = 0.8, 0.6  # of a dot on its way, and of one step in the trace
RESET = LOOP - 0.4  # all is cleared for the next round

SIDE, DOT = 16, 7  # of a cell, and the radius of a dot
TEXT_X = 30  # of what stands beside the main thread
CALL_Y, STEP_PITCH = 52, 54
RESULT_Y = CALL_Y + 2 * STEP_PITCH
SUB_X, SUB_WIDE = 540, 328
LIST_Y, ROW, COLUMN = 236, 26, 300


class Dot(NamedTuple):
    """What travels on a wire, and where it sits when motion is off."""

    color: str
    rests: tuple | None
    radius: int = DOT


class Group(NamedTuple):
    """Tasks at work side by side, and the seconds that each one takes."""

    name: Words
    tasks: tuple
    works: tuple


GROUPS = (
    Group(
        Words("Explore", "探索"),
        (
            Words("Passkey callers", "通行密钥调用方"),
            Words("Auth code", "登录代码"),
            Words("API docs", "接口文档"),
            Words("Past issues", "历史问题"),
        ),
        (3 * STEP, 1.2, 1.4, 1),
    ),
    Group(
        Words("Build", "实现"),
        (
            Words("Database", "数据库"),
            Words("Server", "服务端"),
            Words("Web page", "网页"),
            Words("Mobile app", "移动端"),
        ),
        (1.2, 1.6, 1, 1.2),
    ),
    Group(
        Words("Check", "验证"),
        (
            Words("Security", "安全审查"),
            Words("Unit tests", "单元测试"),
            Words("UI tests", "界面测试"),
            Words("Docs", "文档"),
        ),
        (1.8, 1, 1.4, 0.8),
    ),
)
STEPS = (
    Words("Search the code", "搜索代码"),
    Words("Read each match", "阅读每处匹配"),
    Words("Write the reply", "写出回复"),
)
PROMPT = Words("Find passkey callers", "查找通行密钥的调用方")
REPLY = Words("Found 3 callers", "找到 3 个调用方")


def _listed(language, comma, colon, stop):
    """Name every task by its group, for who does not see the list."""
    return "".join(
        f"{getattr(group.name, language)}{colon}"
        f"{comma.join(getattr(task, language) for task in group.tasks)}{stop}"
        for group in GROUPS
    )


SPOKEN = Words(
    "To add passkey sign-in, the main agent calls the tool spawn with the prompt "
    f"“{PROMPT.en}”. The mode is wait, the default. A subagent does the job in a "
    f"Session of its own, and its reply, “{REPLY.en}”, comes back to the main agent "
    "as the result of that same call. The whole job has twelve tasks, so it takes "
    "twelve spawn calls, one for each subagent. "
    + _listed("en", ", ", ": ", ". ").strip(),
    f"以添加通行密钥登录为例，主 Agent 调用工具 spawn，prompt 是“{PROMPT.zh}”，"
    "mode 为默认的 wait。子 Agent 在独立会话里完成任务，回复"
    f"“{REPLY.zh}”作为这次调用的结果返回主 Agent。整个工作有十二个任务，"
    "所以要调用十二次 spawn，每次对应一个子 Agent。" + _listed("zh", "、", "：", "。"),
)


def spawn(palette, still=False):
    """Draw one spawn call from prompt to reply, and the twelve of a whole job."""
    f = Figure(palette, (880, 380), SPOKEN)
    # What grows does so around its own middle.
    f.moves.append(".spawn-cell{transform-box:fill-box;transform-origin:center}")
    f.marks.append('<g class="spawn-all">')
    _wide_wires(f)
    if f.on_page:
        _tall_wires(f)
    _call(f)
    _subagent(f)
    _result(f)
    _list(f)
    f.marks.append("</g>")
    drawn = f.render(still)
    if f.on_page:
        # The column of a phone is higher than the drawing, and starts at its top.
        drawn = drawn.replace("<svg ", '<svg preserveAspectRatio="xMinYMin" ', 1)
    return drawn


def _call(f):
    """Write the call as the main agent makes it."""
    f.text((0, 16), Words("Main agent", "主 Agent"), HEAD)
    job = Words("Add passkey sign-in", "添加通行密钥登录")
    f.text((100, 16), job, QUIET)
    f.turns(
        "spawn-call",
        LOOP,
        (
            (0, "transform:none"),
            (FIRST - 0.1, "transform:scale(1.35)"),
            (FIRST + 0.25, "transform:none"),
        ),
    )
    _square(f, (8, CALL_Y), f.p.tool, moving("spawn-call", LOOP))
    _code(f, (TEXT_X, CALL_Y + 6), "spawn", CODE_HEAD)
    _code(f, (TEXT_X, CALL_Y + 32), "prompt", CODE_QUIET)
    quoted = Words(*(f'"{line}"' for line in PROMPT))
    _code(f, (TEXT_X + 72, CALL_Y + 32), quoted, CODE)
    _code(f, (TEXT_X, CALL_Y + 56), "mode", CODE_QUIET)
    _code(f, (TEXT_X + 72, CALL_Y + 56), '"wait"', CODE)
    f.text((TEXT_X + 140, CALL_Y + 56), Words("default", "默认"), QUIET)


def _subagent(f):
    """Draw the Session that does the job, with the steps it goes through."""
    f.marks.append('<g class="spawn-sub">')
    f.text((SUB_X, 16), Words("Subagent", "子 Agent"), HEAD)
    own = Words("separate session", "独立会话")
    f.text((SUB_X + 98, 16), own, QUIET)
    size = (SUB_WIDE, RESULT_Y - CALL_Y + 44)
    f.box((SUB_X, CALL_Y - 22), size, f.p.empty, radius=14)
    x = SUB_X + 28
    f.line(f"M{x} {CALL_Y}V{RESULT_Y}", f.p.soft)
    for number, step in enumerate(STEPS):
        y = CALL_Y + number * STEP_PITCH
        starts = FIRST + TRAVEL + number * STEP
        _filling(f, (x, y), f.p.soft, starts, starts + STEP)
        f.text((x + 24, y + 6), step, BODY)
    f.marks.append("</g>")


def _result(f):
    """Write the reply where the call that waited for it goes on."""
    lands = FIRST + 2 * TRAVEL + len(STEPS) * STEP
    f.turns(
        "spawn-result",
        LOOP,
        ((0, "opacity:.25"), (lands, "opacity:1"), (RESET, "opacity:.25")),
    )
    f.marks.append('<g class="spawn-back">')
    _filling(f, (8, RESULT_Y), f.p.deep, lands, lands)
    f.marks.append(f"<g{moving('spawn-result', LOOP)}>")
    f.text((TEXT_X, RESULT_Y + 6), REPLY, HEAD)
    returned = Words("what this spawn returned", "这次 spawn 的返回结果")
    f.text((TEXT_X, RESULT_Y + 29), returned, QUIET)
    f.marks.append("</g>\n</g>")


def _wide_wires(f):
    """Lead the call to the right and its reply back to the left."""
    f.marks.append('<g class="spawn-wide">')
    _thread(f, RESULT_Y)
    middle = 436
    out, back = ((108, CALL_Y), (531, CALL_Y)), ((531, RESULT_Y), (186, RESULT_Y))
    _trip(f, "spawn-wide", out, back, (middle, middle))
    f.marks.append("</g>")


def _tall_wires(f):
    """Lead the call down to the subagent and its reply further down."""
    f.marks.append('<g class="spawn-tall" display="none">')
    result_y, right = 346, 344  # as spawn.css sets them
    _thread(f, result_y)
    out = ((108, CALL_Y), (right, CALL_Y), (right, 147))
    back = ((right, 317), (right, result_y), (186, result_y))
    _trip(f, "spawn-tall", out, back, (226, 265))
    f.marks.append("</g>")


def _thread(f, result_y):
    """Draw the main thread: it runs, waits from the call to its result, and runs."""
    starts, ends = FIRST, FIRST + 2 * TRAVEL + len(STEPS) * STEP
    if len(f.moves) and not any("spawn-wait" in move for move in f.moves):
        first, last = (100 * each / LOOP for each in (starts, ends))
        f.moves.append(
            f"@keyframes spawn-wait{{0%,{first:.4g}%{{stroke-dashoffset:0}}"
            f"{last:.4g}%,100%{{stroke-dashoffset:-72}}}}"
        )
    f.line(f"M8 28V{CALL_Y - 13}", f.p.own)
    waits = ' stroke-dasharray="1 8"' + moving("spawn-wait", LOOP)
    f.line(f"M8 {CALL_Y + 17}V{result_y - 14}", f.p.own, waits)
    f.line(f"M8 {result_y + 13}V{result_y + 32}", f.p.own)


def _trip(f, name, out, back, label_x):
    """Draw both ways of one call, what each carries, and a dot on each."""
    leaves = FIRST + TRAVEL + len(STEPS) * STEP
    ways = (
        ("out", out, FIRST, f.p.tool, Words("prompt", "prompt")),
        ("back", back, leaves, f.p.deep, Words("reply", "回复")),
    )
    for (way, path, starts, color, words), x in zip(ways, label_x, strict=True):
        _wire(f, path)
        level = path[0][1] if way == "out" else path[-1][1]
        f.text((x, level - 12), words, QUIET.at("middle"))
        _dot(f, f"{name}-{way}", path, starts, Dot(color, (x, level)))


def _list(f):
    """Set the twelve calls in their three groups, one line for each."""
    f.marks.append('<g class="spawn-list">')
    f.text((0, LIST_Y), Words("12 tasks, 12 spawn calls", "12 个任务，12 次 spawn"), HEAD)
    f.text((216, LIST_Y), Words("one subagent each", "每次一个子 Agent"), QUIET)
    f.marks.append("</g>")
    for number, group in enumerate(GROUPS):
        x = number * COLUMN
        f.marks.append(f'<g class="spawn-group spawn-group{number + 1}">')
        f.marks.append('<g class="spawn-name">')
        f.text((x, LIST_Y + 32), group.name, HEAD)
        f.marks.append("</g>")
        for lane, task in enumerate(group.tasks):
            called = FIRST + number * GROUP + lane * NEXT
            y = LIST_Y + 54 + lane * ROW
            _task(f, (x, y), task, called, group.works[lane])
        f.marks.append("</g>")


def _task(f, at, task, called, works):
    """Draw one call of the list, its subagent and what it is to do."""
    x, y = at
    traced = task is GROUPS[0].tasks[0]
    _code(f, (x, y + 6), "spawn", CODE if traced else CODE_QUIET)
    begins, ends = (x + 58, y), (x + 94, y)
    _wire(f, (begins, ends))
    _dot(f, "spawn-call-out", (begins, ends), called, Dot(f.p.tool, begins, 5))
    _dot(f, "spawn-call-back", (ends, begins), called + TRAVEL + works, Dot(f.p.deep, None, 5))
    _filling(f, (x + 109, y), f.p.soft, called + TRAVEL, called + TRAVEL + works)
    f.text((x + 125, y + 6), task, HEAD if traced else BODY)


def _code(f, at, words, kind):
    font = "var(--mono)" if f.on_page else MONO
    f.text(at, words, kind, extra=f' font-family="{font}"')


def _square(f, middle, color, move):
    at = (middle[0] - SIDE / 2, middle[1] - SIDE / 2)
    f.box(at, (SIDE, SIDE), color, f' class="spawn-cell"{move}')


def _filling(f, middle, color, starts, ends):
    """Draw a cell that is at work from one moment on, and done from another."""
    name = f"spawn-fill{round(starts * 100)}-{round(ends * 100)}"
    if not any(f"@keyframes {name}{{" in move for move in f.moves):
        states = [(0, f"fill:{f.p.cell};transform:none")]
        if ends > starts:
            states.append((starts, f"fill:{f.p.own};transform:scale(1.2)"))
        states.append((ends, f"fill:{color};transform:none"))
        states.append((RESET, f"fill:{f.p.cell};transform:none"))
        f.turns(name, LOOP, states)
    _square(f, middle, color, moving(name, LOOP))


def _wire(f, path):
    """Draw a way with a head where it ends."""
    (x, y), (from_x, from_y) = path[-1], path[-2]
    across, down = (x > from_x) - (x < from_x), (y > from_y) - (y < from_y)
    back_x, back_y = x - 6 * across, y - 6 * down
    head = (
        f"M{back_x - 5 * down:g} {back_y - 5 * across:g}L{x:g} {y:g}"
        f"L{back_x + 5 * down:g} {back_y + 5 * across:g}"
    )
    way = "L".join(f"{each_x:g} {each_y:g}" for each_x, each_y in path)
    f.line(f"M{way}{head}", f.p.cell)


def _dot(f, name, path, starts, dot):
    """Send a dot along a way; without movement it rests at a point, or is not there."""
    color, rests, radius = dot
    begins = path[0]
    if not any(f"@keyframes {name}{{" in move for move in f.moves):
        f.moves.append(f"@keyframes {name}{{{_along(path)}}}")
    x, y = rests or begins
    extra = f' opacity="{int(rests is not None)}"'
    extra += f' transform="translate({x - begins[0]:g} {y - begins[1]:g})"'
    # It is under way already as the figure opens, so that nothing shows too early.
    extra += moving(name, LOOP, starts - LOOP)
    corner = (begins[0] - radius, begins[1] - radius)
    f.box(corner, (2 * radius, 2 * radius), color, extra, radius)


def _along(path):
    """Give the states of a dot that goes along a way, and is gone after it."""
    lengths = [
        abs(x - from_x) + abs(y - from_y)
        for (from_x, from_y), (x, y) in zip(path, path[1:], strict=False)
    ]
    gone, states = 0, []
    for index, (x, y) in enumerate(path):
        at = 100 * TRAVEL / LOOP * gone / sum(lengths)
        way = f"translate({x - path[0][0]:g}px,{y - path[0][1]:g}px)"
        ease = "step-end" if index == len(lengths) else "ease-in-out"
        if len(lengths) > 1 and index < len(lengths):
            ease = "ease-out" if index else "ease-in"
        states.append(
            f"{at:.4g}%{{opacity:1;transform:{way};animation-timing-function:{ease}}}"
        )
        gone += lengths[index] if index < len(lengths) else 0
    after = 100 * (TRAVEL + 0.05) / LOOP
    return f"{''.join(states)}{after:.4g}%,100%{{opacity:0;transform:{way}}}"
