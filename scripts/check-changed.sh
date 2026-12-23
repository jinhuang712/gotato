#!/usr/bin/env bash
# Checks the Go modules a branch touched, and every module built on them,
# with scripts/check.sh. Landing a worktree runs it (.claude/wt.json).
#
# Usage: scripts/check-changed.sh [-n] [base]
#   base is the branch the work was forked from. The default is the base the
#   worktree tool recorded for the current branch. With no base it checks
#   every module, as scripts/check.sh does. -n prints the command it would
#   run and runs nothing.
#
# What a changed file touches:
#   - a file of a module: that module;
#   - a document (any .md, .pmo, .gitattributes, and anything under docs/ or skills/):
#     the modules with a test that names the file in a string, since that test may read it;
#   - the check itself (scripts/, .github/, .claude/, .golangci.yml, go.work):
#     every module.
# A module is then checked with every module that depends on it, read from
# the replace lines of each go.mod, and an adapter with the root module, whose
# tests read the source of the adapters. A change that touches no module checks
# nothing, and says so.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"

run=exec
if [ "${1:-}" = -n ]; then
  run=echo
  shift
fi
base=${1:-}
if [ -z "$base" ]; then
  branch=$(git rev-parse --abbrev-ref HEAD)
  base=$(git config "branch.$branch.wtBase" || true)
fi
if [ -z "$base" ] || ! git rev-parse -q --verify "$base" >/dev/null; then
  echo "check-changed: no base to compare with; checking every module"
  $run scripts/check.sh
  exit
fi

# The modules, longest path first, so a file finds its innermost module.
modules=$(git ls-files -- go.mod '*/go.mod' | sed -e 's|/go.mod$||' -e 's|^go.mod$|.|' | awk '{ print length($0), $0 }' | sort -rn | cut -d' ' -f2-)

# module_of FILE: the module that holds FILE.
module_of() {
  local m
  while IFS= read -r m; do
    if [ "$m" != . ] && [ "${1#"$m"/}" != "$1" ]; then
      echo "$m"
      return
    fi
  done <<<"$modules"
  echo .
}

# What the branch committed since base, and what the working tree holds beside it.
changed=$( (git diff --name-only "$base"...HEAD; git diff --name-only HEAD; git ls-files --others --exclude-standard) | sort -u)
touched=""
while IFS= read -r file; do
  [ -n "$file" ] || continue
  case "$file" in
    scripts/* | .github/* | .claude/* | .golangci.yml | go.work | go.work.sum)
      echo "check-changed: $file changes the check; checking every module"
      $run scripts/check.sh
      exit
      ;;
    *.md | docs/* | skills/* | *.pmo | .gitattributes)
      while IFS= read -r user; do
        [ -n "$user" ] && touched+="$(module_of "$user")"$'\n'
      done <<<"$(git grep -l -F -- "\"$(basename "$file")\"" -- '*_test.go' || true)"
      ;;
    notes/*) ;;
    *) touched+="$(module_of "$file")"$'\n' ;;
  esac
done <<<"$changed"
touched=$(sort -u <<<"$touched" | sed '/^$/d')

if [ -z "$touched" ]; then
  echo "check-changed: no Go module is touched since $base; nothing to check"
  exit 0
fi

# depends_on M: the modules of this repository M's go.mod replaces.
depends_on() {
  local target
  sed -n 's/.*github.com\/jinhuang712\/gotato[^ ]* => \(\.[^ ]*\).*/\1/p' "$1/go.mod" | while IFS= read -r target; do
    target=$(cd "$1/$target" && pwd)
    if [ "$target" = "$root" ]; then echo .; else echo "${target#"$root"/}"; fi
  done
}

# Add every module that depends on a chosen one, until none is added.
chosen=$touched
while :; do
  added=""
  while IFS= read -r m; do
    grep -qxF -- "$m" <<<"$chosen" && continue
    while IFS= read -r dep; do
      if [ -n "$dep" ] && grep -qxF -- "$dep" <<<"$chosen"; then
        added+="$m"$'\n'
        break
      fi
    done <<<"$(depends_on "$m")"
  done <<<"$modules"
  [ -n "$added" ] || break
  chosen=$(printf '%s\n%s' "$chosen" "$added" | sed '/^$/d' | sort -u)
done

# The tests of core hold the imports and the declarations of the adapters too.
if grep -q '^adapters/' <<<"$touched"; then
  chosen=$(printf '%s\n.' "$chosen" | sort -u)
fi

echo "check-changed: touched since $base: $(tr '\n' ' ' <<<"$touched")"
# shellcheck disable=SC2086 # one module per word
$run scripts/check.sh $chosen
