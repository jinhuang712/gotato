---
name: csv-summary
description: How the finance team summarizes a CSV file - the file to write, its keys, and how totals are rounded. Load it before you summarize any CSV.
---
# Summarizing a CSV

Write the summary to `summary.json`, next to the CSV, as one JSON object with exactly these keys:

- `source`: the CSV's file name.
- `rows`: the number of data rows, the header not counted.
- `columns`: the header's column names, in order.
- `totals`: for each column whose every value is a number, its sum rounded to 2 decimals.

Write the script that makes it as `summarize.py`, which takes the CSV's path as its only argument, so the team can run it
again on the next file.
