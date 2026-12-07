#!/usr/bin/env bash
# Measures the frames of Gotato Desktop's real window on the screen of this
# machine: the time between two frames while a reply streams into a
# conversation of 1,000 Messages, and while that conversation scrolls from
# its end to its start. The window opens on the screen for about a minute
# and may take the keyboard, so run it only with the maintainer's leave,
# with the screen unlocked and the window left uncovered. It works on a
# temporary home with a fake provider, costs nothing, sets no limit and
# fails on no number. It writes screen.json and screen.md to out-dir
# (default notes/desktop-build/measures/). Needs jq.
#
# Usage: scripts/desktop-frames.sh [out-dir]
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
out=${1:-"$root/notes/desktop-build/measures"}
mkdir -p "$out"
out=$(cd "$out" && pwd)
cd "$root/apps/desktop"

GOTATO_SCREEN=1 GOTATO_MEASURE_OUT="$out" go test -count=1 -timeout 10m -run '^TestScreenFrameIntervals$' . >&2

jq -r --arg at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" --arg machine "$(uname -sm), $(sysctl -n machdep.cpu.brand_string 2>/dev/null || echo unknown)" '
	def num: if . == (. | floor) then tostring else (. * 1000 | round / 1000 | tostring) end;
	"# Gotato Desktop frames on a screen\n",
	"Taken \($at) on \($machine). No limit is set.\n",
	"| Measure | Value | Unit | How |", "|---|---|---|---|",
	(.[] | "| \(.name) | \(.value | num) | \(.unit) | \(.how | gsub("\\|"; "/")) |")' \
	"$out/screen.json" >"$out/screen.md"
echo "$out/screen.md"
