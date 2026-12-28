"""Reads report.md: the 5 sections in order, and in each the facts the files give."""
import re
import sys

SECTIONS = ["summary", "timeline", "cause", "impact", "follow-ups"]
WANT = {
    "timeline": ["13:55", "14:02", "14:05", "14:31", "14:49"],
    "cause": ["pool", "4.2.0"],
    "impact": ["412", "47"],
    "follow-ups": ["priya", "tomas", "wen"],
}
# The pool size, 20, where the words beside it say that it is one. START and END
# keep out a part of a date, a time, a version or a longer number.
START = r"(?<![\w.,:/-])"
END = r"(?!\w| ?%|[.,:/-]\d| (?:minutes?|seconds?|orders?|requests?)\b)"
QUALIFIER = r"(?:only |just |a maximum of )?"
POOL_SIZE = "|".join([
    r"size[ =:|(]*20" + END,
    r"(?:pool|size)(?: was)?(?: lowered| reduced| cut| set)? (?:of|was|is|to|at) " + QUALIFIER + "20" + END,
    START + r"50(?: connections)?(?: down)? ?(?:to|->|→|\|) ?" + QUALIFIER + "20" + END,
    START + r"20(?: (?:database |db )?connections| slots|[-‑]connection)\b",
])

try:
    text = open("report.md").read()
except OSError:
    print("FAIL: no report.md")
    sys.exit(1)

parts = re.split(r"^##\s+(.+?)\s*$", text, flags=re.M)
found = {}
for title, body in zip(parts[1::2], parts[2::2]):
    key = title.strip().lower().replace(" ", "-")
    found.setdefault(key, body)
order = [key for key in found if key in SECTIONS]
if order != SECTIONS:
    print("FAIL: sections %s, want %s" % (list(found), SECTIONS))
    sys.exit(1)
failed = False
for key, facts in WANT.items():
    body = found[key].lower()
    missing = [fact for fact in facts if fact not in body]
    # Without the marks of bold and code, and on one line.
    if key == "cause" and not re.search(POOL_SIZE, " ".join(re.sub(r"[*_`]", "", body).split())):
        missing.append("20")
    if missing:
        print("FAIL: %s lacks %s" % (key, missing))
        failed = True
times = [t for t in WANT["timeline"] if t in found["timeline"]]
if times and [found["timeline"].index(t) for t in times] != sorted(found["timeline"].index(t) for t in times):
    print("FAIL: the timeline is not in order")
    failed = True
if failed:
    sys.exit(1)
print("OK")
