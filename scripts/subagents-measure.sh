#!/usr/bin/env bash
# Measures Gotato's subagent runtime primitives on this machine offline ($0):
# spawn fresh/fork latency (D2.L4), 8x parallel fan-out speedup (D4.B5 proxy),
# cross-session send(interrupt) wakeup latency (D4.B6 proxy), marginal heap and
# goroutines per concurrent live subagent (D5.S4 proxy), Turn-1 shared prompt
# cache prefix alignment, and output="none" payload suppression. It sets no
# performance limit and writes measures.json and measures.md to out-dir
# (default notes/harness-measures/). Needs jq.
#
# Usage: scripts/subagents-measure.sh [out-dir]
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
out=${1:-"$root/notes/harness-measures"}
mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
parts="$work/parts"
mkdir -p "$parts"
cd "$root/harness"

echo "measure: subagents Tier-0 probes" >&2
GOTATO_MEASURE=1 GOTATO_MEASURE_OUT="$parts" go test -count=1 -run '^TestMeasureSubagents$' . >&2

jq -s --arg at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
	--arg machine "$(uname -sm), $(sysctl -n machdep.cpu.brand_string 2>/dev/null || echo unknown)" \
	--arg goversion "$(go env GOVERSION)" \
	'{taken_at: $at, machine: $machine, go_version: $goversion, measures: add}' \
	"$parts/subagents.json" >"$out/measures.json"

jq -r '
	def num: if . == (. | floor) then tostring else (. * 100 | round / 100 | tostring) end;
	"# Gotato Subagents Tier-0 measures\n",
	"Taken \(.taken_at) on \(.machine) (\(.go_version)). Offline deterministic probes ($0, no live model).\n",
	"| Measure | Value | Unit | How |", "|---|---|---|---|",
	(.measures[] | "| \(.name) | \(.value | num) | \(.unit) | \(.how | gsub("\\|"; "/")) |")' \
	"$out/measures.json" >"$out/measures.md"

cat "$out/measures.md"
echo ""
echo "written: $out/measures.md" >&2
