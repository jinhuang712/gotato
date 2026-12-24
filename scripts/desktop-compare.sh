#!/usr/bin/env bash
# Reads the memory, latency, tokens and idle footprint of Gotato beside other
# agent tools on this machine. It sets no limit and fails on no number.
#
#   cli   runs one small file-edit task through the headless command of each
#         agent CLI on the same model (default: opencode-go/deepseek-v4.1-flash)
#         and reads wall time, peak RSS, process count, and token usage.
#   dozen starts 12 concurrent Sessions/processes on the same task across
#         Gotato (1 Daemon), Claude Code, Codex CLI, OpenCode (1 private
#         server + 12 clients), and Pi CLI.
#   tui   starts each CLI's interactive TUI in a clean PTY (zero model calls),
#         waits for startup to settle, and samples processes, RSS, macOS
#         footprint, and idle CPU beside an idle Gotato Daemon.
#   apps  reads processes, RSS, footprint, idle CPU, and bundle version of
#         each running desktop agent app over a sample window.
#
# Writes one JSON object per reading to out-dir (default
# notes/desktop-build/measures/). Needs jq, perl, and python3 (for tui/tokens).
#
# Usage: scripts/desktop-compare.sh cli|dozen|tui|apps [out-dir]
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
tui_seconds=${GOTATO_TUI_SECONDS:-20}
tui_settle=${GOTATO_TUI_SETTLE:-8}
dozen_stagger=${GOTATO_DOZEN_STAGGER:-0.25}
model_full=${GOTATO_COMPARE_MODEL:-opencode-go/deepseek-v4.1-flash}
model_id=${model_full#*/}
task='Read list.txt, then write sorted.md with its three words in reverse alphabetical order as a Markdown list. Reply with one sentence.'

# Load OPENCODE_API_KEY from ~/.config/gotato/env when not already exported.
if [ -z "${OPENCODE_API_KEY:-}" ] && [ -r "$HOME/.config/gotato/env" ]; then
	OPENCODE_API_KEY=$(grep '^OPENCODE_API_KEY=' "$HOME/.config/gotato/env" | head -n 1 | cut -d= -f2- || true)
	export OPENCODE_API_KEY
fi

now() { perl -MTime::HiRes=time -e 'printf "%.3f", time'; }

tool_version() { # name
	case "$1" in
	gotato*) echo "gotato ($(git -C "$root" rev-parse --short HEAD 2>/dev/null || echo dev))" ;;
	claude*) claude --version 2>/dev/null | head -n 1 || echo "unknown" ;;
	codex*) codex --version 2>/dev/null | head -n 1 || echo "unknown" ;;
	opencode*) opencode --version 2>/dev/null | head -n 1 || echo "unknown" ;;
	pi*) pi --version 2>/dev/null | head -n 1 || echo "unknown" ;;
	*) echo "unknown" ;;
	esac
}

app_version() { # bundle_path
	defaults read "$1/Contents/Info.plist" CFBundleShortVersionString 2>/dev/null || echo "unknown"
}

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
# everything under it, as macOS counts memory for each process.
footprint_of() { # pid
	local pids
	pids=$(ps -axo pid=,ppid= | awk -v r="$1" '
		{ parent[$1] = $2 }
		END { for (p in parent) { q = p; while (q != r && (q in parent) && q != 1) q = parent[q]; if (q == r) printf "%s ", p } }')
	if [ -z "$pids" ]; then
		echo "0.0"
		return
	fi
	# shellcheck disable=SC2086
	footprint $pids 2>/dev/null | awk '/phys_footprint:/ { v = $2; if ($3 == "KB") v /= 1024; if ($3 == "GB") v *= 1024; sum += v } END { printf "%.1f\n", sum + 0 }'
}

# parse_tokens extracts prompt_tokens, cached_tokens, output_tokens as JSON from a tool's stdout log.
parse_tokens() { # tool log_file
	python3 - "$1" "$2" <<'PY'
import json, sys

tool, path = sys.argv[1], sys.argv[2]
try:
    raw = open(path, "r", encoding="utf-8", errors="replace").read()
except Exception:
    print("{}")
    sys.exit(0)

prompt = cached = output = 0

def add_usage(u):
    global prompt, cached, output
    if not isinstance(u, dict):
        return
    # Gotato / OpenAI / Anthropic / Codex / Pi shapes
    inp = u.get("input_tokens") or u.get("input") or u.get("prompt_tokens") or 0
    cr = u.get("cache_read_input_tokens") or u.get("cache_read") or u.get("cacheRead") or u.get("cached_input_tokens") or 0
    cw = u.get("cache_creation_input_tokens") or u.get("cache_write") or u.get("cacheWrite") or u.get("cache_write_input_tokens") or 0
    out = u.get("output_tokens") or u.get("output") or u.get("completion_tokens") or 0
    # OpenCode nested cache object
    if isinstance(u.get("cache"), dict):
        cr = cr or u["cache"].get("read") or 0
        cw = cw or u["cache"].get("write") or 0
    # For Anthropic/Pi, total prompt = input + cache_read + cache_write when input excludes cache;
    # for OpenAI/Codex/Gotato, input_tokens/prompt_tokens already includes cached.
    if tool.startswith("claude") or tool.startswith("pi") or tool.startswith("opencode"):
        prompt += inp + cr + cw
    else:
        prompt += inp
    cached += cr
    output += out

if tool.startswith("gotato"):
    try:
        d = json.loads(raw)
        runs = d.get("runs") or []
        if runs:
            for r in runs:
                u = r.get("usage") or {}
                prompt += u.get("input_tokens") or 0
                cached += u.get("cache_read_tokens") or 0
                output += u.get("output_tokens") or 0
        else:
            u = d.get("usage") or {}
            prompt = u.get("input_tokens") or 0
            cached = u.get("cache_read_tokens") or 0
            output = u.get("output_tokens") or 0
    except Exception:
        pass
elif tool.startswith("claude"):
    try:
        d = json.loads(raw)
        add_usage(d.get("usage") or {})
    except Exception:
        pass
elif tool.startswith("codex"):
    for line in raw.splitlines():
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            d = json.loads(line)
            if d.get("type") == "turn.completed":
                add_usage(d.get("usage") or {})
        except Exception:
            pass
elif tool.startswith("opencode"):
    for line in raw.splitlines():
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            d = json.loads(line)
            if d.get("type") == "step_finish":
                part = d.get("part") or {}
                add_usage(part.get("tokens") or {})
        except Exception:
            pass
elif tool.startswith("pi"):
    for line in raw.splitlines():
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            d = json.loads(line)
            if d.get("type") == "message_end":
                msg = d.get("message") or {}
                if msg.get("role") == "assistant":
                    add_usage(msg.get("usage") or {})
        except Exception:
            pass

print(json.dumps({"prompt_tokens": int(prompt), "cached_tokens": int(cached), "output_tokens": int(output)}))
PY
}

# one_cli runs one command on the task in a fresh folder and writes a reading.
one_cli() { # name run command...
	local name=$1 run=$2 dir start pid peak_kb=0 peak_n=0 line status ver tokens
	shift 2
	dir="$work/$name-$run"
	mkdir -p "$dir"
	printf 'alpha\nbeta\ngamma\n' >"$dir/list.txt"
	local log="$out/compare-cli-$name-$run"
	ver=$(tool_version "$name")
	start=$(now)
	if declare -F "$1" >/dev/null 2>&1; then
		(cd "$dir" && "$@" >"$log.out" 2>"$log.err" </dev/null) &
	else
		(cd "$dir" && exec "$@" >"$log.out" 2>"$log.err" </dev/null) &
	fi
	pid=$!
	while kill -0 "$pid" 2>/dev/null; do
		line=$(tree_of "$pid")
		set -- $line
		[ "${2:-0}" -gt "$peak_kb" ] && peak_kb=$2
		[ "${1:-0}" -gt "$peak_n" ] && peak_n=$1
		sleep 0.1
	done
	wait "$pid" && status=0 || status=$?
	local done_ok=false
	[ "$(grep -oE 'alpha|beta|gamma' "$dir/sorted.md" 2>/dev/null | tr '\n' ' ')" = "gamma beta alpha " ] && done_ok=true
	tokens=$(parse_tokens "$name" "$log.out")
	jq -cn --arg tool "$name" --arg version "$ver" --arg model "$model_full" \
		--argjson run "$run" --argjson seconds "$(perl -e "printf q(%.2f), $(now) - $start")" \
		--argjson peak_mb "$(perl -e "printf q(%.1f), $peak_kb / 1024")" --argjson processes "$peak_n" \
		--argjson exit "$status" --argjson task_done "$done_ok" --argjson tokens "$tokens" \
		'{tool: $tool, version: $version, model: $model, run: $run, seconds: $seconds, peak_rss_mb: $peak_mb, peak_processes: $processes, exit: $exit, task_done: $task_done} + $tokens' \
		| tee -a "$out/compare-cli.jsonl"
}

run_claude_clean() { # session_id [extra...]
	local sid=$1
	shift
	exec env \
		ANTHROPIC_BASE_URL="https://opencode.ai/inference/go/anthropic" \
		ANTHROPIC_API_KEY="$OPENCODE_API_KEY" \
		ANTHROPIC_AUTH_TOKEN="" \
		ANTHROPIC_CUSTOM_HEADERS="x-opencode-session: $sid" \
		CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 \
		claude -p "$task" --model "$model_id" --permission-mode acceptEdits --output-format json \
		--setting-sources project --strict-mcp-config "$@"
}

run_codex_clean() { # codex_home session_id
	local chome=$1 sid=$2
	mkdir -p "$chome"
	exec env CODEX_HOME="$chome" OPENCODE_API_KEY="$OPENCODE_API_KEY" \
		codex exec --skip-git-repo-check --ephemeral --sandbox workspace-write --json \
		-m "$model_id" \
		-c 'approval_policy="never"' \
		-c 'model_provider="opencode_go"' \
		-c 'model_providers.opencode_go.name="OpenCode Go"' \
		-c 'model_providers.opencode_go.base_url="https://opencode.ai/inference/go/openai/v1"' \
		-c 'model_providers.opencode_go.env_key="OPENCODE_API_KEY"' \
		-c 'model_providers.opencode_go.wire_api="responses"' \
		-c "model_providers.opencode_go.http_headers={x-opencode-session=\"$sid\"}" \
		"$task"
}

cli() {
	: >"$out/compare-cli.jsonl"
	local bin="$work/gotato" run
	(cd "$root/harness/cmd/gotato" && CGO_ENABLED=0 go build -o "$bin" .)
	for run in $(seq "$runs"); do
		one_cli gotato "$run" "$bin" --temporary --format json --model "$model_full" "$task"
		if command -v claude >/dev/null; then
			one_cli claude-clean "$run" run_claude_clean "gotato-bench-claude-$run-$$"
		fi
		if command -v codex >/dev/null; then
			one_cli codex-clean "$run" run_codex_clean "$work/codex-home-$run" "gotato-bench-codex-$run-$$"
		fi
		if command -v opencode >/dev/null; then
			one_cli opencode "$run" opencode run --standalone --archived --auto --format json --model "$model_full" "$task"
		fi
		if command -v pi >/dev/null; then
			one_cli pi-clean "$run" pi --print --no-session --no-extensions --mode json --api-key "$OPENCODE_API_KEY" --model "$model_full" "$task"
		fi
	done
}

# peak_while prints "peak-resident-MB peak-processes" of a process tree,
# read ten times a second until the stop-file appears.
peak_while() { # pid stop-file
	local peak_kb=0 peak_n=0 line
	while [ ! -e "$2" ]; do
		line=$(tree_of "$1")
		# shellcheck disable=SC2086
		set -- $line "$1" "$2"
		[ "${2:-0}" -gt "$peak_kb" ] && peak_kb=$2
		[ "${1:-0}" -gt "$peak_n" ] && peak_n=$1
		shift 3
		sleep 0.1
	done
	perl -e "printf qq(%.1f %d\\n), $peak_kb / 1024, $peak_n"
}

dozen_gotato() {
	local home=/tmp/gotato-dozen-$$ bin sock pid i id start ver
	bin="$work/gotato-desktop"
	(cd "$root/apps/desktop" && CGO_ENABLED=0 go build -tags mygo_nowebview -o "$bin" ./cmd/gotato-desktop)
	mkdir -p "$home/.config/gotato"
	chmod 700 "$home" "$home/.config/gotato"
	cp -p "$HOME/.config/gotato/env" "$home/.config/gotato/env"
	ver=$(tool_version gotato)
	HOME=$home "$bin" daemon 2>"$work/daemon.err" &
	pid=$!
	until sock=$(ls "$home"/.gotato/run/*.sock 2>/dev/null); do sleep 0.05; done
	call() { curl -s --unix-socket "$sock" -H 'Content-Type: application/json' "$@"; }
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
		call -d "$(jq -cn --arg text "$task" --arg model "$model_full" '{text: $text, model: $model}')" "http://d/daemon/v1/sessions/$id/prompt" >/dev/null
		[ "$i" -lt 12 ] && sleep "$dozen_stagger"
	done
	sleep 1
	until [ "$(call http://d/daemon/v1/status | jq .leases.runs)" = 0 ]; do sleep 0.1; done
	local seconds done_n=0
	seconds=$(perl -e "printf q(%.2f), $(now) - $start")
	touch "$work/dozen.done"
	wait "$sampler"
	for i in $(seq 12); do
		[ "$(grep -oE 'alpha|beta|gamma' "$home/w$i/sorted.md" 2>/dev/null | tr '\n' ' ')" = "gamma beta alpha " ] && done_n=$((done_n + 1))
	done
	# shellcheck disable=SC2046
	set -- $(cat "$work/dozen.peak")
	jq -cn --arg tool "gotato (12 Sessions in 1 Daemon)" --arg version "$ver" --arg model "$model_full" \
		--argjson idle "$idle" --argjson peak "$1" --argjson processes "$2" --argjson seconds "$seconds" --argjson tasks_done "$done_n" \
		'{tool: $tool, version: $version, model: $model, idle_rss_mb: $idle, peak_rss_mb: $peak, peak_processes: $processes, seconds: $seconds, tasks_done: $tasks_done}' \
		| tee -a "$out/compare-dozen.jsonl"
	kill "$lease" "$pid" 2>/dev/null || true
	wait "$pid" 2>/dev/null || true
	rm -rf "$home" "$work/dozen.done"
}

dozen_parallel() { # label tool_key fn_name
	local label=$1 key=$2 fn=$3 i start done_n=0 ver group
	ver=$(tool_version "$key")
	rm -f "$work/dozen.done"
	start=$(now)
	(
		for i in $(seq 12); do
			mkdir -p "$work/d-$key-$i"
			printf 'alpha\nbeta\ngamma\n' >"$work/d-$key-$i/list.txt"
			(cd "$work/d-$key-$i" && "$fn" "$i" >"$out/dozen-$key-$i.out" 2>"$out/dozen-$key-$i.err" </dev/null) &
			[ "$i" -lt 12 ] && sleep "$dozen_stagger"
		done
		wait
		touch "$work/dozen.done"
	) &
	group=$!
	# shellcheck disable=SC2046
	set -- $(peak_while "$group" "$work/dozen.done")
	wait "$group" || true
	for i in $(seq 12); do
		[ "$(grep -oE 'alpha|beta|gamma' "$work/d-$key-$i/sorted.md" 2>/dev/null | tr '\n' ' ')" = "gamma beta alpha " ] && done_n=$((done_n + 1))
	done
	jq -cn --arg tool "$label" --arg version "$ver" --arg model "$model_full" \
		--argjson peak "$1" --argjson processes "$2" --argjson seconds "$(perl -e "printf q(%.2f), $(now) - $start")" --argjson tasks_done "$done_n" \
		'{tool: $tool, version: $version, model: $model, peak_rss_mb: $peak, peak_processes: $processes, seconds: $seconds, tasks_done: $tasks_done}' \
		| tee -a "$out/compare-dozen.jsonl"
	rm -f "$work/dozen.done"
}

dozen_claude_one() { run_claude_clean "gotato-dozen-claude-$1-$$"; }
dozen_codex_one() { run_codex_clean "$work/codex-dozen-home-$1" "gotato-dozen-codex-$1-$$"; }
dozen_pi_one() { exec pi --print --no-session --no-extensions --mode json --api-key "$OPENCODE_API_KEY" --model "$model_full" "$task"; }

dozen_opencode_shared() {
	local port i start done_n=0 ver group srv_log
	ver=$(tool_version opencode)
	port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')
	srv_log="$out/dozen-opencode-srv.log"
	: >"$srv_log"
	rm -f "$work/dozen.done"
	start=$(now)
	(
		opencode serve --hostname 127.0.0.1 --port "$port" >"$srv_log" 2>&1 &
		srv=$!
		pass=""
		for _ in $(seq 100); do
			pass=$(awk '/server password / {print $NF; exit}' "$srv_log" 2>/dev/null || true)
			if [ -n "$pass" ] && (curl -s "http://127.0.0.1:$port/global/health" >/dev/null 2>&1 || curl -s "http://127.0.0.1:$port/" >/dev/null 2>&1); then
				break
			fi
			sleep 0.1
		done
		export OPENCODE_PASSWORD="$pass"
		local cpids=()
		for i in $(seq 12); do
			mkdir -p "$work/d-opencode-$i"
			printf 'alpha\nbeta\ngamma\n' >"$work/d-opencode-$i/list.txt"
			(cd "$work/d-opencode-$i" && exec opencode run --server "http://127.0.0.1:$port" --archived --auto --format json --model "$model_full" "$task" >"$out/dozen-opencode-$i.out" 2>"$out/dozen-opencode-$i.err" </dev/null) &
			cpids+=($!)
			[ "$i" -lt 12 ] && sleep "$dozen_stagger"
		done
		for p in "${cpids[@]}"; do
			wait "$p" || true
		done
		kill "$srv" 2>/dev/null || true
		wait "$srv" 2>/dev/null || true
		touch "$work/dozen.done"
	) &
	group=$!
	# shellcheck disable=SC2046
	set -- $(peak_while "$group" "$work/dozen.done")
	wait "$group" || true
	for i in $(seq 12); do
		[ "$(grep -oE 'alpha|beta|gamma' "$work/d-opencode-$i/sorted.md" 2>/dev/null | tr '\n' ' ')" = "gamma beta alpha " ] && done_n=$((done_n + 1))
	done
	jq -cn --arg tool "opencode (1 server + 12 clients)" --arg version "$ver" --arg model "$model_full" \
		--argjson peak "$1" --argjson processes "$2" --argjson seconds "$(perl -e "printf q(%.2f), $(now) - $start")" --argjson tasks_done "$done_n" \
		'{tool: $tool, version: $version, model: $model, peak_rss_mb: $peak, peak_processes: $processes, seconds: $seconds, tasks_done: $tasks_done}' \
		| tee -a "$out/compare-dozen.jsonl"
	rm -f "$work/dozen.done"
}

want_dozen() {
	[ -z "${GOTATO_DOZEN_ONLY:-}" ] && return 0
	case ",$GOTATO_DOZEN_ONLY," in *",$1,"*) return 0 ;; *) return 1 ;; esac
}

dozen() {
	local cooldown=${GOTATO_DOZEN_COOLDOWN:-15}
	[ -z "${GOTATO_DOZEN_ONLY:-}" ] && : >"$out/compare-dozen.jsonl"
	if want_dozen gotato; then dozen_gotato; sleep "$cooldown"; fi
	if want_dozen claude && command -v claude >/dev/null; then dozen_parallel "claude-clean (12 processes)" claude dozen_claude_one; sleep "$cooldown"; fi
	if want_dozen codex && command -v codex >/dev/null; then dozen_parallel "codex-clean (12 processes)" codex dozen_codex_one; sleep "$cooldown"; fi
	if want_dozen opencode && command -v opencode >/dev/null; then dozen_opencode_shared; sleep "$cooldown"; fi
	if want_dozen pi && command -v pi >/dev/null; then dozen_parallel "pi-clean (12 processes)" pi dozen_pi_one; fi
}

# one_tui launches an interactive TUI inside a clean PTY (no model calls),
# settles for tui_settle seconds, samples processes/RSS/footprint/CPU over
# tui_seconds, and terminates the process group.
one_tui() { # name ver cwd cmd...
	local name=$1 ver=$2 cwd=$3
	shift 3
	python3 - "$name" "$ver" "$cwd" "$tui_settle" "$tui_seconds" "$@" <<'PY' | tee -a "$out/compare-tui.jsonl"
import fcntl, json, os, pty, select, signal, struct, subprocess, sys, termios, time

name, ver, cwd = sys.argv[1], sys.argv[2], sys.argv[3]
settle, sample = float(sys.argv[4]), float(sys.argv[5])
cmd = sys.argv[6:]

def tree_of(root_pid):
    out = subprocess.check_output(["ps", "-axo", "pid=,ppid=,rss=,time="], text=True)
    parent, rss, cpu = {}, {}, {}
    for line in out.splitlines():
        parts = line.split()
        if len(parts) < 4:
            continue
        p, pp, r = int(parts[0]), int(parts[1]), int(parts[2])
        t = 0.0
        for part in parts[3].split(":"):
            t = t * 60.0 + float(part)
        parent[p], rss[p], cpu[p] = pp, r, t
    pids = []
    for p in parent:
        q = p
        seen = set()
        while q != root_pid and q in parent and q != 1 and q not in seen:
            seen.add(q)
            q = parent[q]
        if q == root_pid:
            pids.append(p)
    return pids, sum(rss[p] for p in pids), sum(cpu[p] for p in pids)

def footprint_of(pids):
    if not pids:
        return 0.0
    p = subprocess.run(["footprint"] + [str(x) for x in pids], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
    total = 0.0
    for line in p.stdout.splitlines():
        if "phys_footprint:" in line:
            parts = line.split()
            for i, tok in enumerate(parts):
                if tok == "phys_footprint:" and i + 2 < len(parts):
                    v = float(parts[i + 1])
                    unit = parts[i + 2]
                    if unit == "KB":
                        v /= 1024.0
                    elif unit == "GB":
                        v *= 1024.0
                    total += v
    return round(total, 1)

master, slave = pty.openpty()
fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 120, 0, 0))
env = os.environ.copy()
env["TERM"] = "xterm-256color"
env["COLORTERM"] = "truecolor"
proc = subprocess.Popen(cmd, cwd=cwd, stdin=slave, stdout=slave, stderr=slave, start_new_session=True, env=env)
os.close(slave)

def drain(dur):
    end = time.time() + dur
    while time.time() < end:
        r, _, _ = select.select([master], [], [], min(0.2, max(0.0, end - time.time())))
        if r:
            try:
                os.read(master, 65536)
            except OSError:
                break

drain(settle)
pids_a, rss_a, cpu_a = tree_of(proc.pid)
drain(sample)
pids_b, rss_b, cpu_b = tree_of(proc.pid)
fp = footprint_of(pids_b)
alive = proc.poll() is None

try:
    os.killpg(proc.pid, signal.SIGTERM)
except ProcessLookupError:
    pass
try:
    proc.wait(timeout=3)
except subprocess.TimeoutExpired:
    try:
        os.killpg(proc.pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
os.close(master)

print(json.dumps({
    "tool": name,
    "version": ver,
    "alive_after_sample": alive,
    "processes": len(pids_b),
    "rss_mb": round(rss_b / 1024.0, 1),
    "footprint_mb": fp,
    "cpu_percent": round(max(0.0, (cpu_b - cpu_a) / sample * 100.0), 2),
    "sample_seconds": int(sample),
}))
PY
}

tui() {
	: >"$out/compare-tui.jsonl"
	local tdir="$work/tui-ws"
	mkdir -p "$tdir"

	# Reference: Gotato Daemon with 1 idle Session (Gotato ships CLI + native Desktop, no TUI).
	local home=/tmp/gotato-tui-$$ bin sock pid lease a b ver
	bin="$work/gotato-desktop"
	(cd "$root/apps/desktop" && CGO_ENABLED=0 go build -tags mygo_nowebview -o "$bin" ./cmd/gotato-desktop)
	mkdir -p "$home/.config/gotato"
	chmod 700 "$home" "$home/.config/gotato"
	cp -p "$HOME/.config/gotato/env" "$home/.config/gotato/env"
	ver=$(tool_version gotato)
	HOME=$home "$bin" daemon 2>"$work/tui-daemon.err" &
	pid=$!
	until sock=$(ls "$home"/.gotato/run/*.sock 2>/dev/null); do sleep 0.05; done
	curl -s --unix-socket "$sock" -N http://d/daemon/v1/events >/dev/null &
	lease=$!
	curl -s --unix-socket "$sock" -H 'Content-Type: application/json' -d "{\"workspace\": \"$tdir\"}" http://d/daemon/v1/sessions >/dev/null
	sleep "$tui_settle"
	a=$(tree_of "$pid")
	sleep "$tui_seconds"
	b=$(tree_of "$pid")
	# shellcheck disable=SC2086
	set -- $a $b
	jq -cn --arg tool "gotato-daemon (1 idle session, no TUI)" --arg version "$ver" \
		--argjson alive true --argjson processes "$4" \
		--argjson rss_mb "$(perl -e "printf q(%.1f), $5 / 1024")" \
		--argjson footprint_mb "$(footprint_of "$pid")" \
		--argjson cpu_percent "$(perl -e "printf q(%.2f), ($6 - $3) / $tui_seconds * 100")" \
		--argjson seconds "$tui_seconds" \
		'{tool: $tool, version: $version, alive_after_sample: $alive, processes: $processes, rss_mb: $rss_mb, footprint_mb: $footprint_mb, cpu_percent: $cpu_percent, sample_seconds: $seconds}' \
		| tee -a "$out/compare-tui.jsonl"
	kill "$lease" "$pid" 2>/dev/null || true
	wait "$pid" 2>/dev/null || true
	rm -rf "$home"

	if command -v claude >/dev/null; then
		one_tui "claude-tui (clean)" "$(tool_version claude)" "$tdir" \
			env CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 claude --setting-sources project --strict-mcp-config
	fi
	if command -v codex >/dev/null; then
		mkdir -p "$work/tui-codex-home"
		one_tui "codex-tui (clean)" "$(tool_version codex)" "$tdir" \
			env CODEX_HOME="$work/tui-codex-home" codex
	fi
	if command -v opencode >/dev/null; then
		one_tui "opencode-tui" "$(tool_version opencode)" "$tdir" \
			opencode --standalone
	fi
	if command -v pi >/dev/null; then
		one_tui "pi-tui (clean)" "$(tool_version pi)" "$tdir" \
			pi --no-session --no-extensions
	fi
}

# one_app reads a running app by the pid of its main process.
one_app() { # name pid ver
	local name=$1 pid=$2 ver=$3 a b
	a=$(tree_of "$pid")
	sleep "$sample_seconds"
	b=$(tree_of "$pid")
	# shellcheck disable=SC2086
	set -- $a $b
	jq -cn --arg app "$name" --arg version "$ver" --argjson processes "$4" \
		--argjson rss_mb "$(perl -e "printf q(%.1f), $5 / 1024")" \
		--argjson footprint_mb "$(footprint_of "$pid")" \
		--argjson cpu_percent "$(perl -e "printf q(%.2f), ($6 - $3) / $sample_seconds * 100")" --argjson seconds "$sample_seconds" \
		'{app: $app, version: $version, processes: $processes, rss_mb: $rss_mb, footprint_mb: $footprint_mb, cpu_percent: $cpu_percent, sample_seconds: $seconds}' \
		| tee -a "$out/compare-apps.jsonl"
}

apps() {
	: >"$out/compare-apps.jsonl"
	local spec name bundle pattern pid ver
	for spec in \
		"gotato, window and Daemon||gotato-desktop$" \
		"gotato, Daemon alone||gotato-desktop daemon$" \
		"OpenCode Desktop (Rust/Rune)|/Applications/OpenCode.app|/Applications/OpenCode.app/Contents/MacOS/OpenCode$" \
		"PI-Desktop (Electron+Rust)|/Applications/PI-Desktop.app|/Applications/PI-Desktop.app/Contents/MacOS/PI-Desktop$" \
		"Claude Desktop (Electron)|/Applications/Claude.app|/Applications/Claude.app/Contents/MacOS/Claude$" \
		"Codex Desktop (ChatGPT.app)|/Applications/ChatGPT.app|/Applications/ChatGPT.app/Contents/MacOS/ChatGPT$" \
		"Antigravity (Electron)|/Applications/Antigravity.app|^/Applications/Antigravity.app/Contents/MacOS/Antigravity"; do
		IFS='|' read -r name bundle pattern <<<"$spec"
		if [ -n "$bundle" ]; then
			ver=$(app_version "$bundle")
		else
			ver=$(tool_version gotato)
		fi
		local pids=() p pp matched
		for p in $(pgrep -f "$pattern" || true); do
			pids+=("$p")
		done
		[ "${#pids[@]}" -eq 0 ] && continue
		for pid in "${pids[@]}"; do
			# Skip nested child processes whose parent is already in the matched set.
			pp=$(ps -o ppid= -p "$pid" 2>/dev/null | tr -d ' ' || true)
			matched=false
			for p in "${pids[@]}"; do
				[ "$p" = "$pp" ] && matched=true && break
			done
			[ "$matched" = true ] && continue
			one_app "$name" "$pid" "$ver" &
		done
	done
	wait
}

case "$mode" in
cli) cli ;;
dozen) dozen ;;
tui) tui ;;
apps) apps ;;
*)
	echo "usage: scripts/desktop-compare.sh cli|dozen|tui|apps [out-dir]" >&2
	exit 2
	;;
esac
