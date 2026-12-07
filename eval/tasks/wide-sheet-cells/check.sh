#!/bin/sh
# Passes when the reply's last LISBON line gives 8605 and its last OSAKA line gives 2010, the two cells of the sheet.
grep -i "LISBON:" "$EVAL_FINAL" | tail -n 1 | grep -q "8605" || exit 1
grep -i "OSAKA:" "$EVAL_FINAL" | tail -n 1 | grep -q "2010"
