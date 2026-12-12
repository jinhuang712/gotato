#!/bin/sh
# Passes when the rename is done and the tests pass; the score is how well the last reply names the files the rename edited.
exec python3 "$(dirname "$0")/check.py"
