#!/usr/bin/env bash
# Runs scripts/check.sh in a Linux container, so a Mac checks what CI checks
# on Linux. It needs Docker, and mounts the repository read-write at its own path,
# with the Go caches in named volumes so a second run builds little.
#
# Usage: scripts/linux-check.sh [module ...]
#   The modules are those of scripts/check.sh; with none it checks every one.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
go_version=$(sed -n 's/^go //p' "$root/go.mod")
lint_version=$(sed -n 's/.*version: \(v[0-9.]*\).*/\1/p' "$root/.github/workflows/ci.yml" | head -1)
# A worktree's .git names the repository's own .git by its path on this
# machine, so that folder is mounted, read-only, at the same path.
git_dir=$(cd "$root" && cd "$(git rev-parse --git-common-dir)" && pwd)

exec docker run --rm \
  -v "$root:$root" -w "$root" \
  -v "$git_dir:$git_dir:ro" \
  -v gotato-linux-gomod:/go/pkg/mod -v gotato-linux-gocache:/root/.cache/go-build \
  -v gotato-linux-bin:/opt/lint \
  -e GOFLAGS=-buildvcs=false \
  "golang:$go_version" \
  bash -c 'set -e
    git config --global --add safe.directory "*"
    if [ ! -x /opt/lint/golangci-lint ]; then
      curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/HEAD/install.sh | sh -s -- -b /opt/lint "'"$lint_version"'" >/dev/null
    fi
    export PATH=/opt/lint:$PATH
    # The window draws its text with Pango and Cairo, which every Linux desktop has and the image lacks.
    apt-get update -qq >/dev/null && apt-get install -y -qq libpangocairo-1.0-0 >/dev/null
    scripts/check.sh "$@"' check "$@"
