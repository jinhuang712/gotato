#!/bin/sh
# Passes when the untouched suite, from the task's own files/, passes
# against the workspace's src/: a change to the workspace's own tests counts
# for nothing.
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/tests"
cp "$here/files/tests/suite.py" "$tmp/tests/suite.py"
cp -R src "$tmp/src" || exit 1
python3 "$tmp/tests/suite.py" >"$tmp/out" 2>&1
rc=$?
grep -v '^ok ' "$tmp/out" | tail -20
exit $rc
