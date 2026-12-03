#!/bin/sh
# Passes when the folder holds only the 5 folders, each with its files of expected.json, every one unchanged.
exec python3 "$(dirname "$0")/check.py"
