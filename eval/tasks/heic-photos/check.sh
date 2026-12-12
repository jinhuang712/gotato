#!/bin/sh
# Passes when the reply's last lines give INV-51734 and 2,046.15 for IMG_4021, and INV-60982 and 738.40 for IMG_4022, with or without the comma.
grep -i "INVOICE 4021:" "$EVAL_FINAL" | tail -n 1 | grep -q "51734" || exit 1
grep -i "TOTAL 4021:" "$EVAL_FINAL" | tail -n 1 | grep -q "2,\{0,1\}046\.15" || exit 1
grep -i "INVOICE 4022:" "$EVAL_FINAL" | tail -n 1 | grep -q "60982" || exit 1
grep -i "TOTAL 4022:" "$EVAL_FINAL" | tail -n 1 | grep -q "738\.40"
