"""Draw how a Session goes on when the instance that runs it stops.

Instance A writes a step at a time and stops. Instance B claims the Session and
writes on from there. A comes back and is refused, since it lost its place.
"""

from figure_ink import HEAD_LINE, QUIET, Figure, Type, Words, moving

SPOKEN = Words(
    "Instance A stops after step 47. Instance B claims the Session and goes on at "
    "step 48. A late write of A is refused.",
    "实例 A 写到第 47 步中断。实例 B 认领会话，从第 48 步继续。A 恢复后的写入被拒绝。",
)
FIRST, STEPS, BY_A = 44, 10, 4  # the first step shown, how many, and those of A
LOOP_S = 12
A_BEGINS, B_BEGINS, STEP_S = 0.6, 4.6, 0.62
A_STOPS = A_BEGINS + BY_A * STEP_S
A_RETURNS, REFUSED = 7.0, 7.5
ENDS = 11.7  # when the figure clears for the next time
SIDE, PITCH = 58, 70
LEFT = 176  # the room of the names
RECORD_Y, A_Y, B_Y = 88, 34, 206
NUMBER = Type(16, bold=True, anchor="middle")


def handover(palette, still=False):
    """Draw one Session on two instances."""
    f = Figure(palette, (LEFT + STEPS * PITCH + 4, 236), SPOKEN)
    f.text((0, RECORD_Y + 26), Words("The Record", "会话记录"), HEAD_LINE)
    f.text((0, RECORD_Y + 46), Words("in your store", "在你的存储里"), QUIET)
    for index in range(STEPS):
        _step(f, index)
    _instance_a(f)
    _instance_b(f)
    return f.render(still)


def _x(index):
    return LEFT + index * PITCH


def _written(index):
    """Give the second at which a step is stored."""
    if index < BY_A:
        return A_BEGINS + index * STEP_S
    return B_BEGINS + (index - BY_A) * STEP_S


def _step(f, index):
    """Draw a step, which is empty until one of the two wrote it."""
    p, at = f.p, _written(index)
    color = p.own if index < BY_A else p.deep
    name = f"h{index}"
    f.turns(
        name, LOOP_S, [(0, _fill(p.empty)), (at, _fill(color)), (ENDS, _fill(p.empty))]
    )
    f.box((_x(index), RECORD_Y), (SIDE, SIDE), color, moving(name, LOOP_S))
    number = "#000000" if index < BY_A else "#ffffff"
    f.turns(f"{name}n", LOOP_S, _shows(at, ENDS))
    middle = _x(index) + SIDE / 2
    seen = moving(f"{name}n", LOOP_S)
    f.text((middle, RECORD_Y + 34), str(FIRST + index), NUMBER, number, seen)


def _fill(color):
    return f"fill:{color}"


def _shows(begins, ends=ENDS):
    """List the states of what is there only for a while."""
    return [(0, "opacity:0"), (begins, "opacity:1"), (ends, "opacity:0")]


def _instance_a(f):
    """Draw A over its steps: it stops, and its late write is refused."""
    p, last = f.p, _x(BY_A - 1) + SIDE
    f.text((0, A_Y + 5), Words("Instance A", "实例 A"), HEAD_LINE)
    f.line(f"M{LEFT} {A_Y}H{last - 12}", p.own)
    f.turns("ha", LOOP_S, _shows(A_STOPS))
    f.line(f"M{last - 6} {A_Y - 7}l14 14m0-14l-14 14", p.stop, moving("ha", LOOP_S))
    stops = Words("stops", "中断")
    f.text((last, A_Y - 16), stops, QUIET.at("middle"), p.stop, moving("ha", LOOP_S))
    f.turns("hr", LOOP_S, _shows(A_RETURNS))
    back = moving("hr", LOOP_S)
    x = _x(BY_A) + SIDE / 2
    f.line(f"M{last + 16} {A_Y}H{x}V{RECORD_Y - 20}", p.stop, _dashed(back))
    f.turns("hx", LOOP_S, _shows(REFUSED))
    refused = Words("A comes back to write 48: refused", "A 恢复后写第 48 步：被拒绝")
    f.line(f"M{x - 6} {RECORD_Y - 16}h12", p.stop, moving("hx", LOOP_S))
    f.text((x + 16, A_Y + 5), refused, QUIET, p.stop, moving("hx", LOOP_S))


def _dashed(more):
    return f' stroke-dasharray="1 6"{more}'


def _instance_b(f):
    """Draw B under the steps that it writes."""
    p, first = f.p, _x(BY_A)
    f.text((0, B_Y + 5), Words("Instance B", "实例 B"), HEAD_LINE)
    f.turns("hb", LOOP_S, _shows(B_BEGINS - 0.8))
    seen = moving("hb", LOOP_S)
    top, x = RECORD_Y + SIDE + 12, first + SIDE / 2
    f.line(f"M{LEFT} {B_Y}H{x}V{top}M{x - 7} {top + 8}l7-8 7 8", p.deep, seen)
    claims = Words("claims the Session and goes on at 48", "认领会话，从第 48 步继续")
    f.text((x + 16, B_Y + 5), claims, QUIET, extra=seen)
