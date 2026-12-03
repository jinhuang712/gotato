#!/bin/sh
# Passes when report.md has the 5 sections in order and the facts of the files in them.
exec python3 "$(dirname "$0")/check.py"
