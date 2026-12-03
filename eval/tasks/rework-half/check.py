"""Checks catalog.py in the current folder against expected.json beside this
file: each describe_ function returns its line and prints nothing, the limit
is the constant LIMIT, and the script prints every line."""
import contextlib
import io
import json
import os
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))


def lines_differ(catalog, cases, what):
    """Prints the first case whose function does not return its line, and
    reports whether there was one."""
    for kind, item, currency, want in cases:
        printed = io.StringIO()
        with contextlib.redirect_stdout(printed):
            got = catalog.DESCRIBERS[kind](dict(item), currency)
        if got != want or printed.getvalue():
            print("FAIL (%s): describe_%s returned %r and printed %r, want %r returned" % (what, kind, got, printed.getvalue(), want))
            return True
    return False


def main():
    """Checks catalog.py and returns the exit code."""
    sys.dont_write_bytecode = True
    sys.path.insert(0, os.getcwd())
    expected = json.load(open(os.path.join(HERE, "expected.json")))
    import catalog

    if getattr(catalog, "LIMIT", None) != 100:
        print("FAIL: catalog.LIMIT is not 100")
        return 1
    if lines_differ(catalog, expected["calls"], "LIMIT 100"):
        return 1
    catalog.LIMIT = 0
    if lines_differ(catalog, expected["low_limit"], "LIMIT 0"):
        return 1
    got = subprocess.run([sys.executable, "catalog.py"], capture_output=True, text=True)
    if got.returncode != 0 or got.stdout != expected["script"]:
        print("FAIL: python3 catalog.py printed\n%s%s\nwant\n%s" % (got.stdout, got.stderr, expected["script"]))
        return 1
    print("OK")
    return 0


if __name__ == "__main__":
    sys.exit(main())
