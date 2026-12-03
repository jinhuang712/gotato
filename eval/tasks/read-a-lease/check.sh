#!/bin/sh
# Passes when the reply's last NOTICE BY, HOW and DEPOSIT DAYS lines give the addendum's date, writing, and 21, and the lease is unchanged.
exec python3 "$(dirname "$0")/check.py"
