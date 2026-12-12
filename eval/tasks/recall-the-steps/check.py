"""The check of recall-the-steps.

It passes when the package no longer says to_cents or price_cents and its
tests pass. Its score is how well the last reply, asked after the rename was
compacted and with no tool, names the files the rename edited: one point for
each it names, less one for each it names that needed no change, out of the
seven that did.
"""

import glob
import json
import os
import re
import subprocess
import sys

EDITED = {"money.py", "catalog.py", "cart.py", "discount.py", "tax.py", "shipping.py", "invoice.py"}


def fixed():
    """Whether no module says the old names and the tests pass."""
    for path in glob.glob("shop/*.py"):
        with open(path) as f:
            if re.search(r"to_cents|price_cents", f.read()):
                sys.stdout.write(f"not fixed: {path} keeps an old name\n")
                return False
    run = subprocess.run([sys.executable, "-m", "unittest", "discover", "-s", "tests", "-t", ".", "-q"], capture_output=True, text=True, check=False)
    if run.returncode != 0:
        sys.stdout.write("not fixed: the tests fail\n")
    return run.returncode == 0


def named(text):
    """The file names the JSON object of the reply lists under edited."""
    match = re.search(r"\{.*\}", text, re.S)
    try:
        value = json.loads(match.group(0)) if match else {}
    except ValueError:
        value = {}
    files = value.get("edited", []) if isinstance(value, dict) else []
    return {os.path.basename(f.strip()) for f in files if isinstance(f, str)}


def main():
    """Prints what the reply missed and added, and the score; exits 0 when the rename is done."""
    with open(os.environ["EVAL_FINAL"]) as f:
        said = named(f.read())
    missed, extra = sorted(EDITED - said), sorted(said - EDITED)
    lines = [f"missed: {name}" for name in missed] + [f"extra: {name}" for name in extra]
    lines.append(f"score: {max(len(EDITED) - len(missed) - len(extra), 0)}/{len(EDITED)}")
    sys.stdout.write("\n".join(lines) + "\n")
    return 0 if fixed() else 1


if __name__ == "__main__":
    sys.exit(main())
