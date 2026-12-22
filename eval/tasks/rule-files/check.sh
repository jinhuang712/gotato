#!/bin/sh
# Passes when the function and the two reports are right, the two rules in force are kept, and the rule that is off is not.
exec python3 "$(dirname "$0")/check.py"
