#!/usr/bin/env bash
# Measures the model layer on this machine: the size of the program that only
# calls a model (models/wire/cmd/modelcall), as go build writes it and
# stripped, with the packages of this repository it links, and the time and
# the allocations of one call of the layer on each wire API, its reply
# replayed in memory. It sets no limit and fails on no number.
#
# Usage: scripts/models-measure.sh
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$root/models"

bytes() { wc -c <"$1" | tr -d ' '; }

go build -o "$work/modelcall" ./wire/cmd/modelcall
go build -ldflags '-s -w' -o "$work/modelcall-stripped" ./wire/cmd/modelcall
echo "modelcall on $(go env GOOS)/$(go env GOARCH), $(go env GOVERSION):"
echo "  $(bytes "$work/modelcall") bytes as go build writes it"
echo "  $(bytes "$work/modelcall-stripped") bytes stripped (-ldflags '-s -w')"
echo "packages of this repository it links:"
go list -deps ./wire/cmd/modelcall | grep '^github.com/jinhuang712/gotato/' | sed 's/^/  /'
echo "one call of the layer on each wire API:"
go test ./wire -run '^$' -bench '^BenchmarkCall$' -benchmem -count 1
