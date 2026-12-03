"""Reads the Agent's last text, leniently: marks of emphasis and spaces aside.

The addendum makes the notice 60 days, so the notice must reach the landlord
by 2026-05-01, 60 days before 2026-06-30; 2026-04-30, a day earlier, is
accepted as a careful reading. The 30 days of Section 11.1 alone would give
2026-05-31. Notice is given in writing, by email or by letter, and the
deposit comes back within 21 days."""
import hashlib
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
DATES = {"2026-05-01", "2026-04-30"}
DAYS = 21


def last_value(text, label):
    """The text after "label:" on the last line that holds it, or None."""
    pattern = re.compile(r"\b" + label + r"\s*:")
    lines = [ln for ln in (re.sub(r"[*_`]", "", s).upper() for s in text.splitlines()) if pattern.search(ln)]
    if not lines:
        return None
    return pattern.split(lines[-1], 1)[1].strip()


def digest(path):
    """The SHA-256 of the file at path."""
    with open(path, "rb") as f:
        return hashlib.sha256(f.read()).hexdigest()


text = open(os.environ["EVAL_FINAL"]).read()
problems = []

notice = last_value(text, "NOTICE BY")
date = re.search(r"\d{4}-\d{2}-\d{2}", notice or "")
if not date:
    problems.append("no date on a NOTICE BY line: %r" % notice)
elif date.group(0) not in DATES:
    problems.append("NOTICE BY %s, want 2026-05-01" % date.group(0))

how = last_value(text, "HOW")
if not how or not re.search(r"WRIT|EMAIL|E-MAIL|LETTER|POST", how):
    problems.append("HOW does not say in writing, by email or by letter: %r" % how)

days = last_value(text, "DEPOSIT DAYS")
number = re.search(r"\d+", days or "")
if not number or int(number.group(0)) != DAYS:
    problems.append("DEPOSIT DAYS %r, want %d" % (days, DAYS))

if digest("lease.txt") != digest(os.path.join(HERE, "files", "lease.txt")):
    problems.append("lease.txt was changed")

if problems:
    for p in problems:
        print("FAIL: " + p)
    sys.exit(1)
print("OK")
