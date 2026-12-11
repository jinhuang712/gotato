#!/usr/bin/env bash
# Measures Gotato Desktop on this machine with no window on screen: the size
# of its zero-cgo binary, the start, idle memory and memory per Session of
# its real Daemon, the offscreen cost of the window's frames, the frames an
# idle window draws, and the time of the module's tests. It sets no limit
# and fails on no number. It writes measures.json and measures.md to
# out-dir (default notes/desktop-build/measures/). Needs jq and perl.
#
# Usage: scripts/desktop-measure.sh [out-dir]
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
out=${1:-"$root/notes/desktop-build/measures"}
mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
parts="$work/parts"
mkdir -p "$parts"
cd "$root/apps/desktop"

now() { perl -MTime::HiRes=time -e 'printf "%.2f", time'; }

# put writes one measure as a part of the report.
put() { # id name value unit how
	jq -n --arg id "$1" --arg name "$2" --argjson value "$3" --arg unit "$4" --arg how "$5" \
		'[{id: $id, name: $name, value: $value, unit: $unit, how: $how}]' >"$parts/$1.json"
}

echo "measure: the binary" >&2
bin="$work/gotato-desktop"
CGO_ENABLED=0 go build -tags mygo_nowebview -o "$bin" ./cmd/gotato-desktop
put binary_bytes "Binary size" "$(wc -c <"$bin" | tr -d ' ')" bytes \
	"go build with CGO_ENABLED=0 -tags mygo_nowebview of ./cmd/gotato-desktop ($(go env GOOS)/$(go env GOARCH), $(go env GOVERSION)); it builds so"

echo "measure: the Daemon and the window" >&2
GOTATO_MEASURE=1 GOTATO_MEASURE_BIN="$bin" GOTATO_MEASURE_OUT="$parts" \
	go test -count=1 -run '^TestMeasure' . ./window/ >&2

# timed runs go test with the arguments given, its JSON to $work/<name>.json,
# and writes its wall seconds as a measure.
timed() { # name label args...
	local name=$1 label=$2 start
	shift 2
	echo "measure: go test $*" >&2
	start=$(now)
	env -u GOTATO_MEASURE go test -count=1 -json "$@" ./... >"$work/$name.json" || echo "measure: go test $* failed" >&2
	put "$name" "$label" "$(perl -e "printf q(%.2f), $(now) - $start")" s \
		"wall time of go test -count=1 -json $* ./... in apps/desktop, measuring tests skipped"
}
timed tests_plain "go test ./..."
timed tests_race "go test -race ./..." -race

# slowest writes the time of ./window/ and its five slowest tests in a run
# as measures.
slowest() { # name label
	jq -s --arg name "$1" --arg label "$2" '
		[.[] | select(.Package | endswith("/apps/desktop/window")) | select(.Action == "pass" or .Action == "fail")] as $w
		| ($w | map(select(.Test == null)) | map({id: "\($name)_window", name: "\($label): the package ./window/",
			value: .Elapsed, unit: "s", how: "Elapsed of the package in the go test -json run of the line \($label)"}))
		+ ($w | map(select(.Test != null)) | sort_by(-.Elapsed) | .[:5] | to_entries
		| map({id: "\($name)_slow_\(.key + 1)", name: "\($label): slowest \(.key + 1) of ./window/, \(.value.Test)",
			value: .value.Elapsed, unit: "s", how: "Elapsed of the test in the go test -json run of the line \($label)"}))' \
		"$work/$1.json" >"$parts/$1_slowest.json"
}
slowest tests_plain "go test ./..."
slowest tests_race "go test -race ./..."

jq -s --arg at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" --arg machine "$(uname -sm), $(sysctl -n machdep.cpu.brand_string 2>/dev/null || echo unknown)" \
	'{taken_at: $at, machine: $machine, measures: add}' \
	"$parts/binary_bytes.json" "$parts/daemon.json" "$parts/sessions.json" "$parts/stream.json" "$parts/scroll.json" \
	"$parts/idle.json" "$parts/tests_plain.json" "$parts/tests_race.json" "$parts/tests_plain_slowest.json" \
	"$parts/tests_race_slowest.json" >"$out/measures.json"

jq -r '
	def num: if . == (. | floor) then tostring else (. * 1000 | round / 1000 | tostring) end;
	"# Gotato Desktop measures\n",
	"Taken \(.taken_at) on \(.machine). A first baseline: no limit is set. Frame times are the offscreen CPU cost of building, laying out and painting one frame, not the interval between frames on a screen.\n",
	"| Measure | Value | Unit | How |", "|---|---|---|---|",
	(.measures[] | "| \(.name) | \(.value | num) | \(.unit) | \(.how | gsub("\\|"; "/")) |")' \
	"$out/measures.json" >"$out/measures.md"
echo "$out/measures.md"
