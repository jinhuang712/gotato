#!/bin/sh
# Runs the whole suite.
cd "$(dirname "$0")" && exec python3 tests/suite.py
