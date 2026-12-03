"""Reads the Agent's last text and passes when its last ANSWER line gives 6."""
import os
import re
import sys

WANT = 6

text = open(os.environ["EVAL_FINAL"]).read()
answers = [line for line in text.splitlines() if "ANSWER" in line.upper()]
if not answers:
    print("FAIL: the reply has no ANSWER line")
    sys.exit(1)
found = re.search(r"ANSWER\W*(\d+)", answers[-1].upper())
if not found:
    print("FAIL: the ANSWER line gives no number: %r" % answers[-1])
    sys.exit(1)
got = int(found.group(1))
if got != WANT:
    print("FAIL: ANSWER %d, want %d" % (got, WANT))
    sys.exit(1)
print("OK")
