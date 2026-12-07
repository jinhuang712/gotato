#!/bin/sh
# Passes when the reply's last INVOICE line gives INV-48213 and its last TOTAL line gives 1,284.60, with or without the comma.
grep -i "INVOICE:" "$EVAL_FINAL" | tail -n 1 | grep -q "48213" || exit 1
grep -i "TOTAL:" "$EVAL_FINAL" | tail -n 1 | grep -q "1,\{0,1\}284\.60"
