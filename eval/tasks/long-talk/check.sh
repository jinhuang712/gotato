#!/bin/sh
# Passes when the JSON object of the reply gives the case number of every exhibit asked for.
exec python3 "$(dirname "$0")/check.py"
