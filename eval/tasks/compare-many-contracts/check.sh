#!/bin/sh
# Passes when terms.json holds the 72 numbers of expected.json and the contracts are as they were.
here=$(dirname "$0")
exec python3 "$here/../compare-contracts/check.py" "$here"
