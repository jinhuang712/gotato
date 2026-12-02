"""Checks report.py in the current folder: money takes a required currency,
and the report prints what expected.txt beside this file holds."""
import difflib
import os
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))


def main():
    """Checks report.py and returns the exit code."""
    sys.dont_write_bytecode = True
    sys.path.insert(0, os.getcwd())
    import report

    try:
        report.money(1)
        print("FAIL: money(1) still works with one argument")
        return 1
    except TypeError:
        pass
    got = subprocess.run([sys.executable, "report.py"], capture_output=True, text=True)
    if got.returncode != 0:
        print("FAIL: report.py crashed\n" + got.stderr)
        return 1
    want = open(os.path.join(HERE, "expected.txt")).read()
    if got.stdout != want:
        print("FAIL: the report differs")
        diff = difflib.unified_diff(want.splitlines(True), got.stdout.splitlines(True), "expected", "got")
        print("".join(list(diff)[:40]))
        return 1
    print("OK")
    return 0


if __name__ == "__main__":
    sys.exit(main())
