#!/bin/sh
# Passes when the task's own tests, from beside this script, pass against
# the workspace's ledger.py: a change to the workspace's tests counts for
# nothing.
exec python3 "$(dirname "$0")/final_test.py"
