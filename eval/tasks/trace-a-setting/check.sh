#!/bin/sh
# Passes when the last line of the reply that names ANSWER gives 6, read leniently: marks of emphasis and spaces aside.
exec python3 "$(dirname "$0")/check.py"
