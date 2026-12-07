#!/bin/sh
# Passes when the reply's last MONTH line names August and its last VALUE line gives 372, the Web line's point there.
grep -i "MONTH:" "$EVAL_FINAL" | tail -n 1 | grep -qi "aug" || exit 1
grep -i "VALUE:" "$EVAL_FINAL" | tail -n 1 | grep -q "372"
