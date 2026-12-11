#!/usr/bin/env bash
# Reads the memory of Gotato Desktop beside other agent tools on this
# machine. It sets no limit and fails on no number.
#
#   cli   runs one small task (read a file, write a file) through the
#         headless command of each agent CLI found on the PATH and reads
#         the wall time and the peak resident memory of its process tree.
#         It spends a little of each tool's own account.
#   dozen starts 12 Sessions on the task at once in one Daemon of Gotato
#         Desktop, and then 12 processes of Claude Code at once, and reads
#         the peak resident memory and the wall time of each dozen.
#   apps  reads the processes, resident memory, footprint and CPU of each
#         desktop agent app that is running, as it is, over a sample.
#
# It writes one line of JSON per reading to out-dir (default
# notes/desktop-build/measures/). Needs jq and perl.
#
# Usage: scripts/desktop-compare.sh cli|dozen|apps [out-dir]
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
mode=${1:-}
out=${2:-"$root/notes/desktop-build/measures"}
mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

runs=${GOTATO_COMPARE_RUNS:-3}
sample_seconds=${GOTATO_COMPARE_SECONDS:-60}
task='Read list.txt, then write sorted.md with its three words in reverse alphabetical order as a Markdown list. Reply with one sentence.'

now() { perl -MTime::HiRes=time -e 'printf "%.3f", time'; }

# tree_of prints "processes resident-KB cpu-seconds" summed over a process
# and everything under it.
tree_of() { # pid
	ps -axo pid=,ppid=,rss=,time= | awk -v r="$1" '
		{ parent[$1] = $2; rss[$1] = $3; n = split($4, t, ":"); s = 0; for (i = 1; i <= n; i++) s = s * 60 + t[i]; cpu[$1] = s }
		END {
			for (p in parent) { q = p; while (q != r && (q in parent) && q != 1) q = parent[q]
				if (q == r) { count++; total += rss[p]; used += cpu[p] } }
			printf "%d %d %.2f\n", count, total, used
		}'
}

# footprint_of prints the footprint in MB summed over a process and
# everything under it, as the system counts memory for each process.
footprint_of() { # pid
	local pids
	pids=$(ps -axo pid=,ppid= | awk -v r="$1" '
		{ parent[$1] = $2 }
		END { for (p in parent) { q = p; while (q != r && (q in parent) && q != 1) q = parent[q]; if (q == r) printf "%s ", p } }')
	# shellcheck disable=SC2086
	footprint $pids 2>/dev/null | awk '/phys_footprint:/ { v = $2; if ($3 == "KB") v /= 1024; if ($3 == "GB") v *= 1024; sum += v } END { printf "%.1f\n", sum }'
}

# one_cli runs one command on the task in a new folder and writes a reading.
one_cli() { # name run command...
	local name=$1 run=$2 dir start pid peak_kb=0 peak_n=0 line
	shift 2
	dir="$work/$name-$run"
	mkdir -p "$dir"
	printf 'alpha\nbeta\ngamma\n' >"$dir/list.txt"
	# The tool's output stays out of the folder it works in, where it would read it.
	local log="$out/compare-cli-$name-$run"
	start=$(now)
	(cd "$dir" && exec "$@" >"$log.out" 2>"$log.err" </dev/null) &
	pid=$!
	while kill -0 "$pid" 2>/dev/null; do
		line=$(tree_of "$pid")
		set -- $line
		[ "$2" -gt "$peak_kb" ] && peak_kb=$2
		[ "$1" -gt "$peak_n" ] && peak_n=$1
		sleep 0.1
	done
	wait "$pid" && status=0 || status=$?
	local done_ok=false
	[ "$(grep -oE 'alpha|beta|gamma' "$dir/sorted.md" 2>/dev/null | tr '\n' ' ')" = "gamma beta alpha " ] && done_ok=true
	jq -cn --arg tool "$name" --argjson run "$run" --argjson seconds "$(perl -e "printf q(%.2f), $(now) - $start")" \
		--argjson peak_mb "$(perl -e "printf q(%.1f), $peak_kb / 1024")" --argjson processes "$peak_n" \
		--argjson exit "$status" --argjson task_done "$done_ok" \
		'{tool: $tool, run: $run, seconds: $seconds, peak_rss_mb: $peak_mb, peak_processes: $processes, exit: $exit, task_done: $task_done}' \
		| tee -a "$out/compare-cli.jsonl"
}

cli() {
	: >"$out/compare-cli.jsonl"
	local bin="$work/gotato-run" run
	(cd "$root/harness" && CGO_ENABLED=0 go build -o "$bin" ./cmd/gotato-run)
	for run in $(seq "$runs"); do
		one_cli gotato "$run" "$bin" --temporary --model anthropic/claude-haiku-5-5 "$task"
		if command -v claude >/dev/null; then
			one_cli claude "$run" claude -p "$task" --model claude-haiku-5-5 --permission-mode acceptEdits --output-format json
			# The same command without the person's own settings, plugins and servers.
			one_cli claude-clean "$run" claude -p "$task" --model claude-haiku-5-5 --permission-mode acceptEdits --output-format json \
				--setting-sources project --strict-mcp-config
		fi
		command -v codex >/dev/null && one_cli codex "$run" codex exec --skip-git-repo-check --ephemeral --sandbox workspace-write "$task"
		command -v opencode >/dev/null && one_cli opencode "$run" opencode run "$task"
		command -v pi >/dev/null && one_cli pi "$run" pi --print --no-session "$task"
		# agy refuses to write in a folder it does not know unless told so.
		command -v agy >/dev/null && one_cli agy "$run" agy --print "$task" --dangerously-skip-permissions
	done
}

# peak_while prints "peak-resident-MB peak-processes" of a process tree,
# read ten times a second until the file named appears.
peak_while() { # pid stop-file
	local peak_kb=0 peak_n=0 line
	while [ ! -e "$2" ]; do
		line=$(tree_of "$1")
		# shellcheck disable=SC2086
		set -- $line "$1" "$2"
		[ "$2" -gt "$peak_kb" ] && peak_kb=$2
		[ "$1" -gt "$peak_n" ] && peak_n=$1
		shift 3
		sleep 0.1
	done
	perl -e "printf qq(%.1f %d\\n), $peak_kb / 1024, $peak_n"
}

# dozen_gotato works the task in 12 Sessions of one Daemon, started on a
# short temporary home that holds a copy of the person's key file.
dozen_gotato() {
	local home=/tmp/gotato-dozen-$$ bin sock pid i id start peak
	bin="$work/gotato-desktop"
	(cd "$root/apps/desktop" && CGO_ENABLED=0 go build -tags mygo_nowebview -o "$bin" ./cmd/gotato-desktop)
	mkdir -p "$home/.config/gotato"
	chmod 700 "$home" "$home/.config/gotato"
	cp -p "$HOME/.config/gotato/env" "$home/.config/gotato/env"
	HOME=$home "$bin" daemon 2>"$work/daemon.err" &
	pid=$!
	until sock=$(ls "$home"/.gotato/run/*.sock 2>/dev/null); do sleep 0.05; done
	call() { curl -s --unix-socket "$sock" -H 'Content-Type: application/json' "$@"; }
	# The open stream of notices is the lease that keeps the Daemon alive.
	call -N http://d/daemon/v1/events >/dev/null &
	local lease=$!
	sleep 2
	local idle
	idle=$(tree_of "$pid" | awk '{printf "%.1f", $2 / 1024}')
	start=$(now)
	peak_while "$pid" "$work/dozen.done" >"$work/dozen.peak" &
	local sampler=$!
	for i in $(seq 12); do
		mkdir -p "$home/w$i"
		printf 'alpha\nbeta\ngamma\n' >"$home/w$i/list.txt"
		id=$(call -d "{\"workspace\": \"$home/w$i\"}" http://d/daemon/v1/sessions | jq -r .id)
		call -d "$(jq -cn --arg text "$task" '{text: $text, model: "anthropic/claude-haiku-5-5"}')" "http://d/daemon/v1/sessions/$id/prompt" >/dev/null
	done
	sleep 1
	until [ "$(call http://d/daemon/v1/status | jq .leases.runs)" = 0 ]; do sleep 0.1; done
	local seconds done_n=0
	seconds=$(perl -e "printf q(%.2f), $(now) - $start")
	touch "$work/dozen.done"
	wait "$sampler"
	for i in $(seq 12); do [ -e "$home/w$i/sorted.md" ] && done_n=$((done_n + 1)); done
	# shellcheck disable=SC2046
	set -- $(cat "$work/dozen.peak")
	jq -cn --argjson idle "$idle" --argjson peak "$1" --argjson processes "$2" --argjson seconds "$seconds" --argjson tasks_done "$done_n" \
		'{tool: "gotato, 12 Sessions in one Daemon", idle_rss_mb: $idle, peak_rss_mb: $peak, peak_processes: $processes, seconds: $seconds, tasks_done: $tasks_done}' \
		| tee -a "$out/compare-dozen.jsonl"
	kill "$lease" "$pid" 2>/dev/null || true
	wait "$pid" 2>/dev/null || true
	rm -rf "$home" "$work/dozen.done"
}

# dozen_claude works the task in 12 processes of Claude Code at once.
dozen_claude() {
	local i start done_n=0
	start=$(now)
	(
		for i in $(seq 12); do
			mkdir -p "$work/c$i"
			printf 'alpha\nbeta\ngamma\n' >"$work/c$i/list.txt"
			(cd "$work/c$i" && exec claude -p "$task" --model claude-haiku-5-5 --permission-mode acceptEdits --output-format json \
				--setting-sources project --strict-mcp-config >"$work/c$i.out" 2>"$work/c$i.err" </dev/null) &
		done
		wait
		touch "$work/dozen.done"
	) &
	local group=$!
	# shellcheck disable=SC2046
	set -- $(peak_while "$group" "$work/dozen.done")
	wait "$group"
	for i in $(seq 12); do [ -e "$work/c$i/sorted.md" ] && done_n=$((done_n + 1)); done
	jq -cn --argjson peak "$1" --argjson processes "$2" --argjson seconds "$(perl -e "printf q(%.2f), $(now) - $start")" --argjson tasks_done "$done_n" \
		'{tool: "claude, 12 processes, without the person\u0027s settings", peak_rss_mb: $peak, peak_processes: $processes, seconds: $seconds, tasks_done: $tasks_done}' \
		| tee -a "$out/compare-dozen.jsonl"
	rm -f "$work/dozen.done"
}

dozen() {
	: >"$out/compare-dozen.jsonl"
	dozen_gotato
	command -v claude >/dev/null && dozen_claude
}

# one_app reads a running app by the pid of its main process.
one_app() { # name pid
	local name=$1 pid=$2 a b
	a=$(tree_of "$pid")
	sleep "$sample_seconds"
	b=$(tree_of "$pid")
	# shellcheck disable=SC2086
	set -- $a $b
	jq -cn --arg app "$name" --argjson processes "$4" --argjson rss_mb "$(perl -e "printf q(%.1f), $5 / 1024")" \
		--argjson footprint_mb "$(footprint_of "$pid")" \
		--argjson cpu_percent "$(perl -e "printf q(%.2f), ($6 - $3) / $sample_seconds * 100")" --argjson seconds "$sample_seconds" \
		'{app: $app, processes: $processes, rss_mb: $rss_mb, footprint_mb: $footprint_mb, cpu_percent: $cpu_percent, sample_seconds: $seconds}' \
		| tee -a "$out/compare-apps.jsonl"
}

apps() {
	local spec name pattern pid
	for spec in "gotato, window and Daemon:gotato-desktop$" "gotato, Daemon alone:gotato-desktop daemon$" \
		"claude:/Applications/Claude.app/Contents/MacOS/Claude$" "antigravity:/Applications/Antigravity.app/Contents/MacOS/Antigravity( |$)" \
		"opencode:/Applications/OpenCode.app/Contents/MacOS/" "chatgpt:/Applications/ChatGPT.app/Contents/MacOS/ChatGPT$" \
		"codex:/Applications/Codex.app/Contents/MacOS/"; do
		name=${spec%%:*}
		pattern=${spec#*:}
		for pid in $(pgrep -f "$pattern" || true); do
			one_app "$name" "$pid" &
		done
	done
	wait
}

case "$mode" in
cli) cli ;;
dozen) dozen ;;
apps) apps ;;
*)
	echo "usage: scripts/desktop-compare.sh cli|dozen|apps [out-dir]" >&2
	exit 2
	;;
esac
