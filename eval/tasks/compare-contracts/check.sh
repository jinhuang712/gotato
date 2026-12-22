#!/bin/sh
# Passes when terms.json holds the 36 numbers of expected.json and the contracts are as they were.
exec python3 "$(dirname "$0")/check.py"
