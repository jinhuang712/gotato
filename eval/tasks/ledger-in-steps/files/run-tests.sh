#!/bin/sh
# Runs every test_*.py of this folder.
cd "$(dirname "$0")" && exec python3 -m unittest discover -v -s . -p 'test_*.py'
