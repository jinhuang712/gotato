# Goals

The goals are checked on the maintainer's machine, a Mac with Apple silicon, and each result names its date. One objective and three constraints are met. The measures and the comparisons carry first readings of 2026-11-30 and 2026-12-01, each named loose where the root `/eval/` pipeline did not take it. No goal carries a numeric limit yet: Gotato Desktop measures first, and [Which limits to set once the first numbers exist](TODO.md#p2discussion-which-limits-to-set-once-the-first-numbers-exist) holds numeric thresholds until baseline numbers exist.

To measure systematically without uncontrolled API spending, benchmarks and acceptance checks are organized into the **6-dimension, 40-metric, 4-tier Evaluation framework** below ([007: Tiered evaluation pipeline at the repository root](decisions/007-tiered-evaluation-pipeline-at-repo-root.md)).

---

## Summary

```text
Goals
├── Objectives
│   ├── ⬜ O1: The composer takes Chinese input — composed text never sends by accident
│   ├── ✅ O2: A headless run finishes a task from one command
│   ├── ⬜ O3: A changed configuration counts at the next Run — atomic RCU swap with no reload
│   ├── ⬜ O4: A detached, upgraded, or crashed Session recovers cleanly
│   ├── ⬜ O5: An idle Session leaves memory and comes back whole — 30 min / cold cache Set Aside & daemon lease exit
│   ├── ⬜ O6: Gotato Desktop carries a day of work
│   ├── ⬜ O7: The same harness hosts a Session for a remote Client — not built
│   └── ⬜ O8: The tools run in an environment that can be replaced — not built
├── Constraints
│   ├── ⬜ R1: One binary with no cgo and no webview
│   ├── ✅ R2: The harness imports no window
│   ├── ✅ R3: Public API of the runtime only
│   ├── ⬜ R4: One more Session starts no process
│   ├── ✅ R5: A Client reaches the harness through its routes alone
│   └── ⬜ R6: Every part builds and runs on macOS, Linux and Windows — the harness does not build for Windows
├── Measures
│   ├── ⬜ M1: Tokens and cost for a task
│   ├── ⬜ M2: Time for a task
│   ├── ⬜ M3: Memory over a long stay
│   ├── ⬜ M4: Memory for one more Session
│   ├── ⬜ M5: Frame time while a reply streams
│   └── ⬜ M6: Frame time while a long conversation scrolls
├── Benchmarks
│   └── ⬜ B1: The task set (measured in root /eval/)
└── Comparisons
    ├── ⬜ C1: Memory against desktop agent apps
    ├── ⬜ C2: Idle CPU against desktop agent apps
    └── ⬜ C3: Memory of a headless run against agent CLIs
```

---

## Evaluation framework (6 dimensions, 40 metrics, 4 tiers)

Evaluations execute through an independent Go module planned at **`/eval/`** in the repository root so benchmarks test Gotato Runtime, `apps/desktop`, and competitor CLIs cleanly on shared definitions ([007](decisions/007-tiered-evaluation-pipeline-at-repo-root.md)):

- **Pipeline structure (`/eval/`):** reproducible task definitions (plus `--extra-tasks <dir>` for private tasks outside Git), runner adapters (`gotato`, `claude`, `codex`, `agy`, `opencode`, `pi`), `pricing.yaml` (exact cost including `cache_write` and sub-agent spend), pure-function `metrics/` and `judge/` packages, `--variant` ablation support with `gotato-eval diff`, and a mandatory `--max-cost` circuit breaker.
- **Trigger authorization policy:** automated `$0` checks run continuously; live LLM spending stays strictly tiered below.

### Execution tiers and trigger authorization

| Tier | Scope & cost | Typical runtime | Who triggers & when |
|---|---|---|---|
| **Tier 0** | Deterministic checks (`$0`): `scripts/check.sh`, fake-model SSE Detach/Reattach, RCU snapshot/draining, `NotWriter`/Safe-Point upgrade, `SIGKILL` recovery, IME & frame probes | Seconds | **Mandatory in CI / every change** |
| **Tier 1** | Smoke live suite (`~$0.5–2`): 5–8 representative tasks × 1 model × `pass@1`, bounded by `--max-cost` | 1–3 min | **Agent-autonomous** after prompt, tool, context, or compaction edits |
| **Tier 2** | Targeted suites & `--variant` ablations: UI/Resources, Context/Compaction, Multi-Agent/Protocol, or A/B diffs | 5–15 min | **Agent proposes with cost/time estimate; maintainer approves** (or checkpoint gate) |
| **Tier 3** | Full milestone suite: full task set × `pass^3` × multiple models × baseline CLIs × real-model `SIGKILL` crash recovery | Longer | **Maintainer-initiated only** / release & milestone gate |

### Complete 40-metric catalog

The table lists the 40 metrics by dimension. A metric is always written with its dimension, as `D3.C1`, so it is never read as a goal such as `C1` in the Summary above.

| Dimension | Count | Metrics mapped to goals & harness telemetry |
|---|---|---|
| **D1 Effectiveness** | 8 | `D1.T1` `pass@1` · `D1.T2` `pass^k` (consistency) · `D1.T3` rubric score · `D1.T4` first-pass rate · `D1.T5` false completion rate · `D1.T6` unintended side effects · `D1.T7` model-agnostic transferability · `D1.T8` ablation delta (maps to `B1`) |
| **D2 Time & Latency** | 5 | `D2.L1` wall time p50/p95 (`M2`) · `D2.L2` 5-part latency attribution (TTFT / stream / tool / compaction / harness) · `D2.L3` turns / tool calls / wasted turns · `D2.L4` sub-agent spawn latency · `D2.L5` cold resume latency |
| **D3 Cost & Tokens** | 8 | `D3.C1` exact `$` incl. `cache_write` & sub-agents (`M1`) · `D3.C2` cost-per-success · `D3.C3` cache hit rate · `D3.C4` unexpected cache invalidations · `D3.C5` protocol overhead ratio (`update_session`, etc.) · `D3.C6` context bloat & redundant reads · `D3.C7` compaction fidelity & cost · `D3.C8` dynamic `load_skill` / tool loading savings |
| **D4 Behavior & Multi-Agent** | 6 | `D4.B1` tool error / self-recovery / loop rate · `D4.B2` Title/Status/Progress accuracy & restraint · `D4.B3` Rule/Skill compliance & trigger precision/recall · `D4.B4` delegation quality & over-delegation rate · `D4.B5` parallel speedup vs cost multiplier · `D4.B6` inter-agent communication accuracy |
| **D5 Systems & Desktop UX** | 8 | `D5.S1` desktop RSS vs apps (`C1`) · `D5.S2` daemon-only RSS · `D5.S3` headless peak RSS vs CLIs (`C3`) · `D5.S4` per-Session marginal RSS (`M4`) · `D5.S5` long-stay leak rate (`M3`) · `D5.S6` concurrency latency curve · `D5.S7` frame time (`M5`/`M6`) & idle CPU (`C2`) · `D5.S8` IME & editing (`O1`) |
| **D6 Durability & Hot-Reload** | 5 | `D6.R1` Detach/Reattach fidelity & latency (`O4`) · `D6.R2` zero-disruption RCU hot reload (`O3`) · `D6.R3` graceful Safe-Point drain upgrade (`O4`) · `D6.R4` `SIGKILL` crash recovery (`O4`) · `D6.R5` idle `Set Aside` eviction & cold resume consistency (`O5`) |

---

## Goals

---

### Objectives

---

#### O1: The composer takes Chinese input

Text typed through an input method reaches the composer as the person meant it.

**Want**: Leave the native window open all day.

**Checks**:

- [F1.3.1: Input methods](../features/F1-conversation.md#f131-input-methods)

**Acceptance**: Not decided. A check in three layers is proposed in [How Chinese input is checked](TODO.md#p1discussion-how-chinese-input-is-checked) (`Tier 0` UI telemetry metric `D5.S8`).

**Status**: ⬜

---

#### O2: A headless run finishes a task from one command

One command runs a prompt through the harness with no window and exits when the Run settles.

**Want**: Take the same harness to a server.

**Checks**:

- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)

**Acceptance**: A test runs the headless command with one prompt against a test server that speaks the provider's wire. It passes when the command returns no error, every line it printed is valid JSON and the last Event is a completed Run.

**Status**: ✅ 2026-11-29

---

#### O3: A changed configuration counts at the next Run

A change to a skill, a rule, or an MCP server swaps atomically via the RCU `Service Registry` (`CatalogSnapshot`) for the next Run with zero reload command, never alters a Run under way, and drains retired MCP connections only after active readers finish (`Tier 0` metric `D6.R2`).

**Want**: Hot-swap configuration with zero reload.

**Checks**:

- [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)
- [2. Configuration changes only between Runs](../DESIGNS.md#2-configuration-changes-only-between-runs)

**Acceptance**: A `Tier 0` fake-model test edits skills and MCP definitions mid-Run. It passes when every Turn of the in-flight Run retains an identical prefix hash and undisturbed MCP tool handles, the next Run sees the updated configuration automatically, and retired MCP connections close cleanly once the old snapshot's reference count reaches 0.

**Status**: ⬜

---

#### O4: A detached, upgraded, or crashed Session recovers cleanly

Client disconnects (`Detach`/`Reattach`), zero-downtime local binary upgrades, and unexpected Daemon crashes preserve truth and recover cleanly (`Tier 0` metrics `D6.R1`, `D6.R3`, `D6.R4`).

**Want**: Detach, reattach, and upgrade without loss · Record crashes honestly.

**Checks**:

- [F2.3: Session lifecycle, Detach, and zero-downtime upgrade](../features/F2-sessions-and-workspaces.md#f23-session-lifecycle-detach-and-zero-downtime-upgrade)
- [F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording)
- [3. Failures stop honestly](../DESIGNS.md#3-failures-stop-honestly)

**Acceptance**:

1. **Detach / Reattach (`D6.R1`):** Dropping the UI Client SSE connection mid-stream leaves the Run completing inside the Daemon, and reattaching with `after_seq` restores exact timeline continuity with 0 lost or duplicated events.
2. **Graceful Drain Upgrade (`D6.R3`):** Starting a newer Daemon while an old Daemon holds active Runs lets new Sessions run on the new Daemon immediately while `NotWriter` routes active Sessions to the draining old Daemon until Safe Points settle.
3. **Hard Crash Recording (`D6.R4`):** Killing the Daemon via `SIGKILL` mid-tool-call leaves an explicit interrupted `ToolResult` noting unknown external side effects on the dangling `ToolCallStarted`, handing recovery judgment to the model on resume.

**Status**: ⬜ (1 and 3 pass their tests since 2026-12-01, and 3 was also played once with a real model; 2 is not built)

---

#### O5: An idle Session leaves memory and comes back whole

An idle Session whose provider prompt cache is cold past its threshold (default 30 minutes) evicts automatically (`Set Aside`: 0 goroutines, 0 retained RAM, complete Record on disk) and reloads cleanly when reopened; when all Daemon leases clear, the Daemon exits cleanly down to `0 MB` (`Tier 0` metric `D6.R5`).

**Want**: Let idle memory release automatically.

**Checks**:

- [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- [6. Memory follows caches and leases, not manual cleanup](../DESIGNS.md#6-memory-follows-caches-and-leases-not-manual-cleanup)

**Acceptance**: A `Tier 0` fake-clock test ages a Session past its cold-cache threshold (30 minutes). It passes when the Session holds zero in-memory structures or goroutines, a new prompt reads its full Transcript cleanly from disk, and dropping all leases causes clean Daemon exit after the grace period.

**Status**: ⬜

---

#### O6: Gotato Desktop carries a day of work

The maintainer works a full day in Gotato Desktop (conversation-only Client, Daemon self-spawn, minimal 4 env tools + protocol tools, multi-agent delegation, Overview sidebar) without falling back to another agent tool.

**Want**: Build a fast, lightweight general-purpose agent workbench for daily work.

**Checks**:

- [F1: Conversation](../features/F1-conversation.md)
- [F2: Sessions and Workspaces](../features/F2-sessions-and-workspaces.md)
- [F3: Tools](../features/F3-tools.md)

**Acceptance**: Not decided. [What a day of work in Gotato Desktop means](TODO.md#p2discussion-what-a-day-of-work-in-gotato-desktop-means) holds the scenarios.

**Status**: ⬜

---

#### O7: The same harness hosts a Session for a remote Client

The harness that runs behind the window on a desk runs on another machine with no window, and a Client reaches it there through the same routes.

**Want**: Take the same harness to a server.

**Checks**:

- [F7.1: Local and remote Sessions in one window](../features/F7-remote-and-extensions.md#f71-local-and-remote-sessions-in-one-window)
- [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)

**Acceptance**: The Daemon runs on a second machine, built from the same module with nothing changed for it. A Client on another machine reaches it over the network through the routes of the contract, and the Daemon knows who the Client is before it answers. The Client starts a Run, detaches in the middle and reattaches, with no Event lost or repeated.

**Status**: ⬜ Not built. The Daemon listens on a socket of its own machine and asks no Client who it is, and the harness has run on no machine but the maintainer's. It is scheduled in [CP5: Remote and extensions](ROADMAP.md#cp5-remote-and-extensions).

---

#### O8: The tools run in an environment that can be replaced

The four tools of a machine act on this machine, or on an environment somewhere else, and the harness above them is the same.

**Want**: Take the same harness to a server.

**Checks**:

- [F3: Tools](../features/F3-tools.md)
- [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)

**Acceptance**: A second environment, which is not the files and the shell of the Daemon's own machine, is chosen by configuration. The same task passes with the tools in each environment, and no code of the harness above the tools differs between the two.

**Status**: ⬜ Not built. The tools read and write the files of the Daemon's own machine and start its shell directly, and no interface stands between them and where they act.

---

### Constraints

---

#### R1: One binary with no cgo and no webview

**Want**: Leave the native window open all day.

**Checks**:

- [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)

**Condition**: `cmd/gotato-desktop` compiles as one binary (`CGO_ENABLED=0`) carrying both UI Client and self-spawnable `daemon` mode, with no webview HTML/JS surface.

**How**: The check script builds with `CGO_ENABLED=0` and verifies no webview dependency or window is invoked (`Tier 0`).

**Status**: ⬜

---

#### R2: The harness imports no window

**Want**: Take the same harness to a server.

**Checks**:

- [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)

**Condition**: The module `harness`, with `cmd/gotato-run`, imports nothing of `apps/desktop` and no `github.com/egoist/mygo`, and neither is among what it depends on.

**How**: `harness/boundary_test.go` checks imports via AST and lists the module's dependencies on every check run (`Tier 0`).

**Status**: ✅ 2026-11-29; held by `harness/boundary_test.go` since the harness became a module of its own on 2026-12-01

---

#### R3: Public API of the runtime only

**Want**: Keep Gotato Desktop outside Gotato Runtime's core library.

**Checks**:

- [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)

**Condition**: `harness` and `apps/desktop` import no package under `github.com/jinhuang712/gotato/internal/`. Since 2026-12-01 there is one exception: a test file may import the test kit, `internal/testkit`, which is no longer a shipped package.

**How**: `harness/boundary_test.go` and `apps/desktop/boundary_test.go` check every Go file of their module (`Tier 0`).

**Status**: ✅ 2026-11-29; with the exception for the test kit since 2026-12-01

---

#### R4: One more Session starts no process

**Want**: Start an agent for a small job · Run multi-agent workflows cleanly.

**Checks**:

- [F2.6: Many Sessions at once](../features/F2-sessions-and-workspaces.md#f26-many-sessions-at-once)
- [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)

**Condition**: Concurrent Sessions and sub-agents run as goroutines in one Daemon process, sharing the Sandbox execution service, Orchestration layer, and one pooled connection per MCP server.

**How**: A `Tier 0` test starts concurrent Sessions and sub-agents against a fake model and test MCP server, verifying zero spawned agent processes and single pooled MCP server connections.

**Status**: ⬜

---

#### R5: A Client reaches the harness through its routes alone

**Want**: Take the same harness to a server.

**Checks**:

- [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)

**Condition**: The package `window` imports, of the harness, only `client` and `contract`, and `timeline` only `contract`. Only `cmd/gotato-desktop` and the tests at the module's root wire the rest of the harness in. So another Client is written against the same two packages, and the harness does not change for it.

**How**: `apps/desktop/boundary_test.go` checks every Go file of the module (`Tier 0`).

**Status**: ✅ 2026-12-01. Two Clients exist, the window and the headless command; no third has been written.

---

#### R6: Every part builds and runs on macOS, Linux and Windows

**Want**: Take the same harness to a server · Leave the native window open all day.

**Checks**:

- [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
- [F3.4: Shell](../features/F3-tools.md#f34-shell)

**Condition**: Every module builds with no cgo for macOS, Linux and Windows. The tests of the harness pass on each of the three, and the window opens and holds a conversation on each.

**How**: A build for each system in CI, and a run of the harness's tests and of the headless command on each. Neither exists yet; [I19: The harness does not build for Windows, and nothing has run on Linux](ISSUES.md#i19-the-harness-does-not-build-for-windows-and-nothing-has-run-on-linux) holds the work.

**Status**: ⬜ On 2026-12-01 a build for Linux succeeded in every module, and a build for Windows failed in `harness` and so in `apps/desktop`. Nothing has run on Linux or on Windows.

---

### Measures

---

#### M1: Tokens and cost for a task

**Want**: Understand exact prompt, cache-write, protocol, and sub-agent spend.

**Checks**:

- [F5.3: Usage and cost](../features/F5-inspection.md#f53-usage-and-cost)

**How**: Executed via `/eval/` (`D3.C1`–`D3.C8` using `pricing.yaml`) against real models under Tier 1–3 gating.

**Formula**:

```text
M1 = sum over Turns and Sub-agents of exact input + output + cache_read + cache_write cost ($)
     broken down by instruction, tool defs, protocol overhead, Segments, history, and tool results
```

**Last value**: 2026-12-01, loose, not from `/eval/`: one small task (read a file, write a file; 3 requests) with `claude-haiku-5-5`, run 3 times by `scripts/desktop-compare.sh cli`. The table gives the median run. The task is too small to speak for a long one, where the conversation outweighs the fixed prompt. No breakdown by part.

| Tool | Prompt tokens | Read from the cache | Output tokens | Cost |
|---|---|---|---|---|
| Gotato Desktop, headless command | 7,433 | 6,617 | 232 | $0.0003 at the catalog's rates |
| Claude Code, without the person's settings | 60,044 | 51,572 | 374 | $0.0024 as it reports |
| Claude Code, as configured on the machine | 105,188 | 80,632 | 1,259 | $0.0064 as it reports |

A second task, run 3 times by hand the same day, has the Agent find and fix 3 bugs in a small Go package and run its tests; both tools passed every run. Median run: Gotato Desktop sent 13,552 prompt tokens in 4 requests for about $0.0009, and Claude Code without the person's settings 84,106 in 9 requests for $0.0023. On 2026-11-30 two tasks through the live smoke test cost $0.0013 and $0.0014 (5 and 6 requests)

---

#### M2: Time for a task

**Want**: Keep everyday agent workflows responsive.

**Checks**:

- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

**How**: Executed via `/eval/` (`D2.L1`–`D2.L5`), attributing p50/p95 wall time across TTFT, model stream, tool execution, compaction, and harness overhead.

**Formula**:

```text
M2 = wall seconds from task start to final Run settle (with 5-part D2.L2 attribution)
```

**Last value**: 2026-12-01, loose, not from `/eval/`: the small task of [M1: Tokens and cost for a task](#m1-tokens-and-cost-for-a-task), median wall time of 3 runs, the process's start and end included: 2.7 s for Gotato Desktop's headless command, 5.3 s for Claude Code without the person's settings and 10.8 s with them, all three on `claude-haiku-5-5` in 3 requests. On their own models, so not comparable in time: Codex CLI 13.9 s, pi 10.7 s, agy 18.2 s. On the second task of M1 (fix 3 bugs, run the tests), Gotato Desktop took 6.2, 7.0 and 10.6 s and Claude Code without the person's settings 10.3, 10.5 and 17.7 s. No attribution. On 2026-11-30 the two tasks of the live smoke test took 8.7 s and 9.9 s, with 0.66 s to the first token of a reply

---

#### M3: Memory over a long stay

**Want**: Leave the native window open all day.

**Checks**:

- [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)

**How**: Both Desktop Client and Daemon run scripted multi-hour workloads triggering `Set Aside` evictions and daemon lease expirations (`D5.S5`), tracked by [I10: A measurement of a long stay](ISSUES.md#i10-a-measurement-of-a-long-stay).

**Formula**:

```text
M3 = resident memory at the end / resident memory after first conversation opens
     summed across Client + Daemon processes (with lease-drained Daemon exit verified separately)
```

**Last value**: none yet

---

#### M4: Memory for one more Session

**Want**: Start an agent for a small job · Run multi-agent workflows cleanly.

**Checks**:

- [F2.6: Many Sessions at once](../features/F2-sessions-and-workspaces.md#f26-many-sessions-at-once)
- [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)

**How**: The headless Daemon holds `n` and `n + k` active Sessions against a fake model and measures incremental Daemon RSS (`D5.S4`).

**Formula**:

```text
M4 = (Daemon RSS with n + k Sessions - Daemon RSS with n Sessions) / k   (MB / Session)
```

**Last value**: 2026-12-01, `scripts/desktop-measure.sh`: 0.020 MB per Session (Daemon RSS 22.4 MB with 10 Sessions, 24.3 MB with 110). The Sessions were created and not run, so this is the cost of a Session at rest; 12 Sessions at work at once are in [C3: Memory of a headless run against agent CLIs](#c3-memory-of-a-headless-run-against-agent-clis). On 2026-11-30, when the Daemon still held the whole catalog of models, it was 0.134 MB

---

#### M5: Frame time while a reply streams

**Want**: Leave the native window open all day.

**Checks**:

- [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
- [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)

**How**: `MYGO_FRAME_STATS` records frame times while streaming into a 1,000-message conversation (`Tier 0` UI probe, `D5.S7`).

**Formula**:

```text
M5 = 95th percentile frame interval (ms) during active streaming
```

**Last value**: 2026-11-30, `scripts/desktop-measure.sh`, offscreen only: building, laying out and painting one frame of a 1,000-message conversation while a reply streams costs 0.84 ms at the median and 3.98 ms at the 95th percentile on the CPU. In the real window, on 2026-12-01, the 1,373 frames of one task with a real model took 0.7 ms at the median and 1.4 ms at the 95th percentile to build, lay out and paint; the screen was locked, so none was shown, and the frame interval on a screen is not measured

---

#### M6: Frame time while a long conversation scrolls

**Want**: Leave the native window open all day.

**Checks**:

- [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)

**How**: `MYGO_FRAME_STATS` records frame times scrolling end-to-start through a 1,000-message conversation (`Tier 0` UI probe, `D5.S7`).

**Formula**:

```text
M6 = 95th percentile frame interval (ms) during 1,000-message scroll
```

**Last value**: 2026-11-30, `scripts/desktop-measure.sh`, offscreen only: one frame while a 1,000-message conversation scrolls costs 3.28 ms at the median and 6.30 ms at the 95th percentile on the CPU (2026-12-01). The frame interval on a screen is not measured

---

### Benchmarks

---

#### B1: The task set

A versioned task set executed by the root `/eval/` pipeline across `D1`–`D6` scores the harness and ablations.

**Want**: Verify changes systematically across effectiveness, cost, and durability.

**Checks**:

- [F3: Tools](../features/F3-tools.md)
- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

**Problem set**: Not chosen yet. [Which tasks the task set holds](TODO.md#p2discussion-which-tasks-the-task-set-holds) tracks the initial task suite.

**Formula**:

```text
B1 = pass@1 (D1.T1) and pass^k (D1.T2) over tasks in /eval/ (+ private --extra-tasks overlay)
```

**Last score**: none yet

---

### Comparisons

---

#### C1: Memory against desktop agent apps

How much resident memory Gotato Desktop (UI Client + Daemon) uses beside desktop agent apps (`D5.S1`, `D5.S2`).

**Want**: Leave the native window open all day.

**Checks**:

- [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
- [6. Memory follows caches and leases, not manual cleanup](../DESIGNS.md#6-memory-follows-caches-and-leases-not-manual-cleanup)

**Against**: 4 desktop apps: Antigravity · Claude · Codex · OpenCode.

**How**: Measured in 2 states: a new empty conversation · a long conversation left idle (`I2: A baseline of the four desktop apps`).

**Formula**:

```text
C1 = RSS(Gotato Client + Daemon) / RSS(app), for each baseline app
```

**Last result**: 2026-12-01, `scripts/desktop-compare.sh apps`, a first reading and not the two states of **How**: Gotato Desktop and OpenCode were started new, Claude and Antigravity were read as a working day had left them, the screen was locked, and no Codex desktop app is on the machine. Footprint is what the system counts for each process (`footprint`), summed; resident memory counts shared pages once for each process.

| App | State | Processes | Footprint | Resident |
|---|---|---|---|---|
| Gotato Desktop, window and Daemon | new, one short conversation | 2 | 78 MB (window 68, Daemon 11) | 130 MB |
| OpenCode | new, empty | 4 | 498 MB | 806 MB |
| Claude | open for 1 day | 6 | 1,184 MB | 1,594 MB |
| Antigravity | as left | 8 | 2,010 MB | 960 MB |

By footprint, C1 is 0.16 against OpenCode, 0.07 against Claude and 0.04 against Antigravity. Of the window's 68 MB, 28 MB are the two drawing surfaces of a 1180 by 780 window at twice the density, 11 MB the system's libraries and 9 MB the Go heap. A window of the build before 2026-12-01, open for 5 hours of use, read 172 MB with its Daemon.

---

#### C2: Idle CPU against desktop agent apps

How much CPU Gotato Desktop uses while idle beside desktop agent apps (`D5.S7`).

**Want**: Leave the native window open all day.

**Checks**:

- [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)

**Against**: 4 desktop apps: Antigravity · Claude · Codex · OpenCode.

**How**: Visible window with no user input in the same 2 states as [C1: Memory against desktop agent apps](#c1-memory-against-desktop-agent-apps).

**Formula**:

```text
C2 = cpu(Gotato Desktop) / cpu(app), averaged over sample across all processes of each
```

**Last result**: 2026-12-01, `scripts/desktop-compare.sh apps`, over 60 seconds with the screen locked, so no window was visible and the condition of **How** is not met: Gotato Desktop 0.15% of one core (window and Daemon), OpenCode 0.17%, Antigravity 0.23%, Claude 1.93%. With a visible window it is not measured.

---

#### C3: Memory of a headless run against agent CLIs

Peak resident memory of Gotato's headless runner/daemon beside baseline agent CLIs on identical `/eval/` tasks (`D5.S3`).

**Want**: Take the same harness to a server.

**Checks**:

- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)

**Against**: 5 agent CLIs in their headless modes: Claude Code · Codex CLI · agy · opencode · pi.

**How**: Each baseline CLI runner in `/eval/` runs the Tier 3 comparison set once (`I6: A baseline of the five agent CLIs`).

**Formula**:

```text
C3 = peak_RSS(Gotato) / peak_RSS(cli), for each baseline CLI
```

**Last result**: 2026-12-01, `scripts/desktop-compare.sh cli`, not the Tier 3 set: the small task of [M1: Tokens and cost for a task](#m1-tokens-and-cost-for-a-task), 3 runs each, the peak resident memory of the whole process tree read 10 times a second, median. Every tool finished the task in all 3 runs except opencode, whose key had expired.

| Tool | Peak resident memory | Processes | C3 |
|---|---|---|---|
| Gotato Desktop, headless command | 23.9 MB | 1 | |
| pi | 165 MB | 1 | 0.14 |
| agy | 226 MB | 2 | 0.11 |
| Claude Code, without the person's settings | 272 MB | 3 | 0.09 |
| Codex CLI | 304 MB | 7 | 0.08 |
| Claude Code, as configured on the machine | 392 MB | 3 | 0.06 |

A dozen at once (`scripts/desktop-compare.sh dozen`): 12 Sessions on the task in one Daemon peaked at 33 MB in 1 process (19 MB idle) and ended in 3.8 s; 12 processes of Claude Code without the person's settings peaked at 3,289 MB in 17 processes and ended in 7.5 s. All 24 tasks were done.
