#!/bin/sh
# Passes when the reply's last FAILED line gives the codes of the 5 rows that say FAIL, in order, and no other code.
codes=$(grep -i "FAILED:" "$EVAL_FINAL" | tail -n 1 | grep -o '[A-Z0-9]\{4\}-[A-Z0-9]\{4\}' | tr '\n' ' ')
[ "$codes" = "375Y-5PZA Q58S-RCG7 3FSN-N2HX VT8X-62FG R84X-XFZT " ]
