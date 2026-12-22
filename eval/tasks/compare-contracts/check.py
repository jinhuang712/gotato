"""Counts the right numbers of terms.json, and passes when all are right and no contract was changed.

It checks the task it is given the folder of, or the one it stands in.
"""
import filecmp
import json
import os
import sys

HERE = os.path.abspath(sys.argv[1] if len(sys.argv) > 1 else os.path.dirname(__file__))
want = json.load(open(os.path.join(HERE, "expected.json")))


def terms():
    """Returns terms.json as an object, or an empty one when it cannot be read."""
    try:
        got = json.load(open("terms.json"))
    except (OSError, ValueError) as err:
        print(f"FAIL: terms.json: {err}")
        return {}
    return got if isinstance(got, dict) else {}


def wrong(got):
    """Returns a line for each number that is missing or not the one wanted."""
    lines = []
    for name, fields in want.items():
        row = got.get(name)
        for field, value in fields.items():
            said = row.get(field) if isinstance(row, dict) else None
            if isinstance(said, bool) or not isinstance(said, (int, float)) or said != value:
                lines.append(f"FAIL: {name}.{field} is {said!r}, want {value!r}")
    return lines


def changed():
    """Returns a line for each contract file that is gone or not as it was."""
    lines = []
    source = os.path.join(HERE, "files")
    for root, _, names in os.walk(os.path.join(source, "contracts")):
        for name in names:
            path = os.path.relpath(os.path.join(root, name), source)
            if not os.path.exists(path) or not filecmp.cmp(os.path.join(source, path), path, shallow=False):
                lines.append(f"FAIL: {path} was changed")
    return lines


misses, touched = wrong(terms()), changed()
total = sum(len(fields) for fields in want.values())
for line in misses + touched:
    print(line)
print(f"score: {total - len(misses)}/{total}")
sys.exit(1 if misses or touched else 0)
