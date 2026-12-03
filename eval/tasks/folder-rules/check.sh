#!/bin/sh
# Passes when summary.json is what the skill asks for, summarize.py makes it again, and every Python file keeps the rule.
exec python3 "$(dirname "$0")/check.py"
