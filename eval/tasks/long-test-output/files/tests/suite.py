"""Runs every case of every group and prints one line per case."""
import sys
import os

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))
from textlib import clamp, chunk, pad_left, to_roman, gcd  # noqa: E402

FAILED = []
TOTAL = 0


def check(group, idx, got, expected, args):
    global TOTAL
    TOTAL += 1
    name = "test_%s_case_%04d" % (group, idx)
    if got == expected:
        print("ok    tests/suite.py::%-24s  args=%r" % (name, args))
    else:
        FAILED.append(name)
        print("FAIL  tests/suite.py::%-24s  args=%r" % (name, args))
        print("      file: src/textlib.py  function: %s" % group)
        print("      expected: %r" % (expected,))
        print("      got:      %r" % (got,))


def group_clamp():
    i = 0
    for lo in range(0, 10):
        for x in range(-45, 45):
            i += 1
            hi = lo + 20
            check("clamp", i, clamp(x, lo, hi), min(max(x, lo), hi), (x, lo, hi))


def group_chunk():
    i = 0
    cases = [(L, n) for L in range(8, 40) for n in range(1, 7)][:350]
    # an edge case in the middle of the group: fewer items than one chunk
    cases.insert(175, (3, 5))
    for L, n in cases:
        i += 1
        xs = list(range(L))
        expected = [xs[k:k + n] for k in range(0, len(xs), n)]
        check("chunk", i, chunk(xs, n), expected, (xs[:6], n, "len=%d" % L))
    # pad to reach the same number of lines as the other groups
    for L in range(8, 8 + 349):
        i += 1
        xs = list(range(L))
        n = 4
        expected = [xs[k:k + n] for k in range(0, len(xs), n)]
        check("chunk", i, chunk(xs, n), expected, (xs[:6], n, "len=%d" % L))


def group_pad():
    i = 0
    for w in range(1, 30):
        for s in ["", "a", "ab", "abc", "hello", "x" * 12, "y" * 20, "zz"]:
            for fill in (" ", "0", "-"):
                i += 1
                if i > 700:
                    return
                check("pad_left", i, pad_left(s, w, fill), (fill * (w - len(s)) if w > len(s) else "") + s, (s, w, fill))


def roman_ref(n):
    t = [(1000, "M"), (900, "CM"), (500, "D"), (400, "CD"), (100, "C"), (90, "XC"), (50, "L"),
         (40, "XL"), (10, "X"), (9, "IX"), (5, "V"), (4, "IV"), (1, "I")]
    out = ""
    for v, s in t:
        while n >= v:
            out += s
            n -= v
    return out


def group_roman():
    nums = [n for n in range(1, 4000) if (n % 100) // 10 != 9]
    nums = nums[:: max(1, len(nums) // 699)][:699]
    nums.insert(350, 94)
    for i, n in enumerate(nums, 1):
        check("to_roman", i, to_roman(n), roman_ref(n), (n,))


def group_gcd():
    i = 0
    for a in range(1, 26):
        for b in range(1, 21):
            i += 1
            import math
            check("gcd", i, gcd(a * 6, b * 4), math.gcd(a * 6, b * 4), (a * 6, b * 4))


def main():
    print("collecting tests ... 5 groups")
    for g in (group_clamp, group_chunk, group_pad, group_roman, group_gcd):
        print("== group %s ==" % g.__name__.replace("group_", ""))
        g()
    print("-" * 40)
    print("%d tests failed" % len(FAILED) if FAILED else "all tests passed")
    return 1 if FAILED else 0


if __name__ == "__main__":
    sys.exit(main())
