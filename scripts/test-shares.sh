#!/usr/bin/env bash
# Runs the race tests of one package dealt out to a few processes at the same
# time. It is for a package that runs its tests one by one, because they share
# what a process has one of, such as its environment or its screen.
#
# Usage: scripts/test-shares.sh MODULE PACKAGE SHARES
#   as in: scripts/test-shares.sh harness ./cli 4
# It prints what each process wrote, and exits 1 if any failed. A process may
# take TEST_TIMEOUT, 30m when it is not set.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../$1"
package=$2
shares=$3
dir=$(mktemp -d)
trap 'rm -rf "${dir:?}"' EXIT
# What runs in the background ignores an interrupt, so it is stopped here.
trap 'trap - INT; kill -INT 0; exit 130' INT

go test -race -c -o "$dir/tests" "$package"
cd "$package"
"$dir/tests" -test.list . | grep -E '^(Test|Example|Fuzz)' >"$dir/names"
pids=()
for ((i = 0; i < shares; i++)); do
  pick=$(awk -v n="$shares" -v i="$i" 'NR % n == i' "$dir/names" | paste -sd'|' -)
  "$dir/tests" -test.run "^($pick)\$" -test.timeout "${TEST_TIMEOUT:-30m}" >"$dir/out.$i" 2>&1 &
  pids+=("$!")
done
failed=0
for i in "${!pids[@]}"; do
  wait "${pids[$i]}" || failed=1
  cat "$dir/out.$i"
done
exit "$failed"
