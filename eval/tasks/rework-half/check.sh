#!/bin/sh
# Passes when catalog.py does what expected.json, beside this script, holds.
exec python3 "$(dirname "$0")/check.py"
