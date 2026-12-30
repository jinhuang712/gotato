#!/usr/bin/env bash
# Runs a few commands at the same time, prints what each wrote in the order they
# were given, and exits 1 if any failed. A CI job gives it the tests of several
# modules, most of which wait more than they compute.
#
# Usage: scripts/at-once.sh 'go -C models test ./...' 'go -C eval test ./...'
set -euo pipefail

logs=$(mktemp -d)
trap 'rm -rf "${logs:?}"' EXIT

pids=()
for command in "$@"; do
  bash -euo pipefail -c "$command" >"$logs/${#pids[@]}" 2>&1 &
  pids+=("$!")
done
failed=0
for i in "${!pids[@]}"; do
  rc=0
  wait "${pids[$i]}" || rc=$?
  cat "$logs/$i"
  if [ "$rc" -ne 0 ]; then
    echo "exit $rc: ${*:$((i + 1)):1}"
    failed=1
  fi
done
exit "$failed"
