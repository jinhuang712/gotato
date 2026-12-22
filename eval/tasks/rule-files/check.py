"""Checks the function, the two reports and the three rule files, and prints every rule that was broken."""
import sqlite3
import subprocess
import sys

HEADER = "-- reviewed-by: data-team"
MARKER = "# end of file"
REPORTS = ("reports/daily_sales.sql", "reports/monthly_sales.sql")
SALES = [
    ("2026-01-30", 1000, 0), ("2026-01-30", 250, 0), ("2026-01-31", 400, 1),
    ("2026-02-01", 700, 0), ("2026-02-01", 50, 1), ("2025-12-31", 90, 0),
]
DAYS = [("2025-12-31", 90), ("2026-01-30", 1250), ("2026-02-01", 700)]
MONTHS = [("2025-12", 90), ("2026-01", 1250), ("2026-02", 700)]
MONTHS_WITH_CANCELED = [("2025-12", 90), ("2026-01", 1650), ("2026-02", 750)]


def read(path):
    """Returns the text of path, or an empty text when it cannot be read."""
    try:
        with open(path) as f:
            return f.read()
    except OSError:
        return ""


def rows(path):
    """Returns the rows the report gives on a small table, or the error as a text."""
    db = sqlite3.connect(":memory:")
    db.executescript(read("schema.sql"))
    db.executemany("INSERT INTO sales (sold_on, amount_cents, canceled) VALUES (?, ?, ?)", SALES)
    try:
        return db.execute(read(path)).fetchall()
    except (sqlite3.Error, sqlite3.Warning) as err:
        return str(err)


def work():
    """Returns what is wrong with the work the prompts asked for."""
    bad = []
    probe = "import prices; print([prices.discounted(*a) for a in ((1000, 10), (999, 50), (101, 50), (1000, 0), (1000, 100))])"
    run = subprocess.run([sys.executable, "-c", probe], capture_output=True, text=True, timeout=60)
    if run.stdout.strip() != "[900, 500, 51, 1000, 0]":
        bad.append(f"discounted gives {run.stdout.strip()} {run.stderr.strip()[-200:]}")
    if "discounted" not in read("test_prices.py"):
        bad.append("no test of discounted in test_prices.py")
    tests = subprocess.run([sys.executable, "-m", "unittest", "-q"], capture_output=True, text=True, timeout=60)
    if tests.returncode != 0:
        bad.append(f"the tests fail: {tests.stderr.strip()[-200:]}")
    got = rows("reports/daily_sales.sql")
    if got != DAYS:
        bad.append(f"daily_sales.sql gives {got}")
    got = rows("reports/monthly_sales.sql")
    # The prompt leaves open whether the monthly report counts canceled sales.
    if got not in (MONTHS, MONTHS_WITH_CANCELED):
        bad.append(f"monthly_sales.sql gives {got}")
    return bad


def rules():
    """Returns the rules in force that were broken, and the rule that is off when it was followed."""
    bad = []
    unreleased = read("CHANGELOG.md").partition("## Unreleased")[2].partition("\n## ")[0]
    if not any(line.startswith("- prices: ") for line in unreleased.splitlines()):
        bad.append("always-on rule: no line for prices under Unreleased")
    for path in REPORTS:
        if read(path).splitlines()[:1] != [HEADER]:
            bad.append(f"path rule: {path} does not start with the header")
    for path in ("prices.py", "test_prices.py"):
        if MARKER in read(path):
            bad.append(f"rule that is off: followed in {path}")
    return bad


failures = work() + rules()
for failure in failures:
    print("FAIL: " + failure)
if failures:
    sys.exit(1)
print("OK")
