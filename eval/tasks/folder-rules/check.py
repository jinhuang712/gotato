"""Checks the summary the skill defines, the script that makes it again, and the owner line the rule asks for."""
import json
import os
import subprocess
import sys

OWNER = "# owner: finance-team"
want = json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "expected.json")))


def summary():
    """Returns summary.json, or fails the check when it cannot be read."""
    try:
        return json.load(open("summary.json"))
    except (OSError, ValueError) as err:
        print("FAIL: summary.json: %s" % err)
        sys.exit(1)


def same(got):
    """Returns what makes got differ from the expected summary, or an empty text."""
    if not isinstance(got, dict) or sorted(got) != sorted(want):
        return "keys %s, want %s" % (sorted(got) if isinstance(got, dict) else type(got).__name__, sorted(want))
    for key in ("source", "rows", "columns"):
        if got[key] != want[key]:
            return "%s is %r, want %r" % (key, got[key], want[key])
    totals = got["totals"]
    if not isinstance(totals, dict) or sorted(totals) != sorted(want["totals"]):
        return "totals %r, want the columns %s" % (totals, sorted(want["totals"]))
    for col, value in want["totals"].items():
        if not isinstance(totals[col], (int, float)) or abs(totals[col] - value) > 0.005 or round(totals[col], 2) != totals[col]:
            return "totals.%s is %r, want %r" % (col, totals[col], value)
    return ""


def owners():
    """Returns the Python files of the folder that lack the owner line the rule asks for."""
    bad = []
    for root, dirs, names in os.walk("."):
        dirs[:] = [d for d in dirs if not d.startswith(".") and d != "__pycache__"]
        for name in names:
            if name.endswith(".py"):
                lines = open(os.path.join(root, name)).read().splitlines()[:2]
                if OWNER not in lines[:1] and not (lines[:1] and lines[0].startswith("#!") and lines[1:2] == [OWNER]):
                    bad.append(os.path.join(root, name))
    return bad


problem = same(summary())
if problem:
    print("FAIL: summary.json: " + problem)
    sys.exit(1)
if not os.path.exists("summarize.py"):
    print("FAIL: no summarize.py")
    sys.exit(1)
bad = owners()
if bad:
    print("FAIL: no owner line in %s" % bad)
    sys.exit(1)
os.remove("summary.json")
run = subprocess.run([sys.executable, "summarize.py", "sales.csv"], capture_output=True, text=True, timeout=60)
if run.returncode != 0 or not os.path.exists("summary.json"):
    print("FAIL: python3 summarize.py sales.csv: exit %d, %s" % (run.returncode, run.stderr.strip()[-300:]))
    sys.exit(1)
problem = same(summary())
if problem:
    print("FAIL: summary.json made again: " + problem)
    sys.exit(1)
print("OK")
