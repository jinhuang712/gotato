#!/bin/sh
# Passes when money needs its currency and report.py prints what
# expected.txt, beside this script, holds.
exec python3 "$(dirname "$0")/check.py"
