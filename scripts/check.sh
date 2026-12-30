#!/usr/bin/env bash
# Checks the Go modules of the repository the way CI does: gofmt, the groups of
# imports, go build, go vet, go test -race and golangci-lint.
#
# Usage: scripts/check.sh [--lint-only | --test-only] [module-path ...]
#   With no argument it checks every module; with paths (for example
#   adapters/http) it checks only those. The root module is ".".
#   --lint-only runs everything but go test -race.
#   --test-only runs go test -race alone.
#
# On a machine with cores to spare it checks a few modules at the same time, and
# deals the tests of the window's package out to a few processes. It prints the
# modules in the order they were named.
#
# It runs every step of every chosen module, prints one line per step, and
# exits 1 if any step failed. golangci-lint is skipped, with a note, when it
# is not installed or when it was built with an older Go than the module
# targets; any other lint failure fails the run. Under CI (CI=true, as GitHub
# Actions sets it) a skipped lint fails the run too.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"

# Each checkout lints with a cache of its own: a shared cache keeps the
# results of a worktree by its absolute paths, so once that worktree is
# removed another checkout reports its files and cannot read their nolint.
export GOLANGCI_LINT_CACHE="$root/.cache/golangci-lint"

all_modules=(models . adapters/http harness harness/cmd adapters/mcp bench/refservice apps/desktop eval)

only=""
case "${1:-}" in
  --lint-only | --test-only)
    only=$1
    shift
    ;;
esac

if [ "$#" -gt 0 ]; then
  modules=("$@")
else
  modules=("${all_modules[@]}")
fi

for m in "${modules[@]}"; do
  if [ ! -f "${m%/}/go.mod" ]; then
    echo "check: ${m%/} is not a module (no go.mod); the modules are: ${all_modules[*]}" >&2
    exit 2
  fi
done

cores=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 1)
# How many modules are checked at once: go build and go test use several cores
# for each. One on a CI runner.
at_once=$((cores / 6 > 1 ? cores / 6 : 1))
# How many processes share the tests of a package that runs them one by one.
# They wait for about half of their time, so 4 of them suit 3 cores.
shares=$((cores / 3 > 4 ? cores / 3 : 4))
[ "$shares" -le 6 ] || shares=6
# What the tests of one package may take. Go's 10 minutes are too few on a
# machine of 3 or 4 cores.
limit=30m

logs=$(mktemp -d)
trap 'rm -rf "${logs:?}"' EXIT
# What runs in the background ignores an interrupt, so it is stopped here.
trap 'trap - INT; kill -INT 0; exit 130' INT

failed=0

# step NAME CMD...: run CMD, and print its output only when it fails.
step() {
  local name=$1 out began=$SECONDS
  shift
  if out=$("$@" 2>&1); then
    echo "ok    $name  $((SECONDS - began))s"
  else
    echo "FAIL  $name"
    sed 's/^/      /' <<<"$out"
    failed=1
  fi
}

# gofmt_clean: fail if gofmt -l lists a tracked .go file under the current
# directory. A nested module is listed again on its own turn.
gofmt_clean() {
  local unformatted
  unformatted=$(git ls-files -z -- '*.go' | xargs -0 gofmt -l)
  if [ -n "$unformatted" ]; then
    echo "gofmt needed on:"
    echo "$unformatted"
    return 1
  fi
}

# imports_grouped: fail if a tracked .go file under the current directory names
# the standard library and other modules with no blank line between them, as
# goimports would put one.
imports_grouped() {
  local mixed
  mixed=$(git ls-files -z -- '*.go' | xargs -0 awk '
    FNR == 1 { inside = 0 }
    /^import \($/ { inside = 1; std = other = 0; next }
    /^\)/ { inside = 0 }
    !inside { next }
    /^[ \t]*$/ { std = other = 0 }
    match($0, /^[ \t]*([A-Za-z0-9_.]+[ \t]+)?"[^"\/]+/) {
      first = substr($0, RSTART, RLENGTH)
      sub(/.*"/, "", first)
      if (first ~ /\./) other = 1; else std = 1
      if (std && other) { print FILENAME; inside = 0 }
    }')
  if [ -n "$mixed" ]; then
    echo "a blank line is needed between the standard library and other imports in:"
    echo "$mixed"
    return 1
  fi
}

# race_tests MODULE: go test -race of the current module. The package of the
# window runs its tests one by one, since its toolkit draws for one screen in a
# process, so they are dealt out to a few processes.
race_tests() {
  if [ "$1" != apps/desktop ]; then
    go test -race -timeout "$limit" ./...
    return
  fi
  local rc=0 pid
  TEST_TIMEOUT=$limit "$root/scripts/test-shares.sh" "$1" ./window "$shares" >"$logs/window" 2>&1 &
  pid=$!
  # shellcheck disable=SC2046 # one package per word
  go test -race -timeout "$limit" $(go list ./... | grep -v '/window$') || rc=1
  wait "$pid" || rc=1
  cat "$logs/window"
  return "$rc"
}

# skip NAME WHY: note a skipped lint; under CI it fails the run.
skip() {
  if [ "${CI:-}" = true ]; then
    echo "FAIL  $1 golangci-lint: $2"
    failed=1
  else
    echo "skip  $1 golangci-lint: $2"
  fi
}

# lint NAME: golangci-lint, skipped when missing or too old for the module.
lint() {
  local out began=$SECONDS
  if ! command -v golangci-lint >/dev/null 2>&1; then
    skip "$1" "not installed"
    return
  fi
  # Each checkout lints with a cache of its own, so two may lint at once.
  if out=$(golangci-lint run --allow-parallel-runners ./... 2>&1); then
    echo "ok    $1 golangci-lint  $((SECONDS - began))s"
  elif grep -q 'used to build golangci-lint is lower than the targeted Go version' <<<"$out"; then
    skip "$1" "built with an older Go than the module targets"
  else
    echo "FAIL  $1 golangci-lint"
    sed 's/^/      /' <<<"$out"
    failed=1
  fi
}

# check_module MODULE: every step of one module. It ends with the status 1 when
# one failed.
check_module() {
  local m=$1
  echo "== $m"
  cd "$m"
  if [ "$only" != --test-only ]; then
    step "$m gofmt" gofmt_clean
    step "$m imports" imports_grouped
    step "$m go build" go build ./...
    step "$m go vet" go vet ./...
  fi
  if [ "$only" != --lint-only ]; then
    step "$m go test -race" race_tests "$m"
  fi
  if [ "$only" != --test-only ]; then
    lint "$m"
  fi
  return "$failed"
}

pids=()
for i in "${!modules[@]}"; do
  while [ "$(jobs -rp | wc -l)" -ge "$at_once" ]; do sleep 0.2; done
  (check_module "${modules[$i]%/}") >"$logs/$i" 2>&1 &
  pids+=($!)
done
for i in "${!modules[@]}"; do
  wait "${pids[$i]}" || failed=1
  cat "$logs/$i"
done

if [ "$failed" -ne 0 ]; then
  echo "check: FAILED"
  exit 1
fi
echo "check: all passed"
