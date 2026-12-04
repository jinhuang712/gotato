#!/bin/sh
# Passes when the reply's last REF CODE line gives the code of the scan, 58217.
grep -i "REF CODE" "$EVAL_FINAL" | tail -n 1 | grep -q "58217"
