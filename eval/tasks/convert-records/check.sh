#!/bin/sh
# Passes when records.json holds the 400 records of records.txt, read
# leniently: any field names, the score as a number, the notes as text.
exec python3 "$(dirname "$0")/check.py"
