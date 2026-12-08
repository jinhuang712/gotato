# Goals

The goals of the harness are checked on macOS, Linux, Windows and a server; every result so far was taken on a Mac with Apple silicon, the others have none yet, and each result names its date and its machine. Three objectives and two constraints are met. The measures and the comparisons carry first readings of 2026-11-30 and 2026-12-01, each named loose where the root `/eval/` pipeline did not take it. No goal carries a numeric limit: the harness measures first. The goals of the window are in [apps/desktop/plan/GOALS.md](../../../apps/desktop/plan/GOALS.md).

To measure systematically without uncontrolled API spending, benchmarks and acceptance checks are organized into the **6-dimension, 40-metric, 4-tier Evaluation framework** below ([007: Tiered evaluation pipeline at the repository root](decisions/007-tiered-evaluation-pipeline-at-repo-root.md)).

---

## Summary

```text
Goals
├── Objectives
│   ├── ✅ O2: A headless run finishes a task from one command
│   ├── ⬜ O3: A changed configuration counts at the next Run — atomic RCU swap with no reload
│   ├── ✅ O4: A detached, upgraded, or crashed Session recovers cleanly
│   └── ✅ O5: An idle Session leaves memory and comes back whole — Set Aside after 30 idle minutes & daemon lease exit
├── Constraints
│   ├── ✅ R2: The harness imports no window
│   ├── ✅ R3: Public API of the runtime only
│   └── ⬜ R4: One more Session starts no process
├── Measures
│   ├── ⬜ M1: Tokens and cost for a task
│   ├── ⬜ M2: Time for a task
│   └── ⬜ M4: Memory for one more Session
├── Benchmarks
│   └── ⬜ B1: The task set (measured in root /eval/)
└── Comparisons
    └── ⬜ C3: Memory of a headless run against agent CLIs
```

---

## Evaluation framework (6 dimensions, 40 metrics, 4 tiers)

Evaluations execute through an independent Go module planned at **`/eval/`** in the repository root so benchmarks test Gotato Runtime, `apps/desktop`, and competitor CLIs cleanly on shared definitions ([007](decisions/007-tiered-evaluation-pipeline-at-repo-root.md)):

- **Pipeline structure (`/eval/`):** reproducible task definitions (plus `--extra-tasks <dir>` for private tasks outside Git), runner adapters (`gotato`, `claude`, `codex`, `agy`, `opencode`, `pi`), exact cost at the rates of the model catalog (including `cache_write` and sub-agent spend), pure-function `metrics/` and `judge/` packages, `--variant` ablation support with `gotato-eval diff`, and a mandatory `--max-cost` circuit breaker. How the parts work, and which are built, is in `specs/eval.md`.
- **Trigger authorization policy:** automated `$0` checks run continuously; live LLM spending stays strictly tiered below.

### Execution tiers and trigger authorization

| Tier | Scope & cost | Typical runtime | Who triggers & when |
|---|---|---|---|
| **Tier 0** | Deterministic checks (`$0`): `scripts/check.sh`, fake-model SSE Detach/Reattach, RCU snapshot/draining, an upgrade in the middle of a Run, `SIGKILL` recovery, IME & frame probes | Seconds | **Mandatory in CI / every change** |
| **Tier 1** | A change against its base (`gotato-eval changed`): the tasks it moves × 3 trials on each side × 1 model, a few cents with `claude-haiku-5-5`, bounded by `--max-cost`, every run recorded in `eval/runs/` | 1–10 min | **Agent-autonomous** after prompt, tool, context, or compaction edits, and reported |
| **Tier 2** | Runs beyond one change: a new baseline, a suite against a baseline, `--variant` ablations tried for their own sake (UI/Resources, Context/Compaction, Multi-Agent/Protocol) | 5–15 min | **Agent proposes with cost/time estimate; maintainer approves** (or checkpoint gate) |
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
| **D6 Durability & Hot-Reload** | 5 | `D6.R1` Detach/Reattach fidelity & latency (`O4`) · `D6.R2` zero-disruption RCU hot reload (`O3`) · `D6.R3` an upgrade in the middle of a Run (`O4`) · `D6.R4` `SIGKILL` crash recovery (`O4`) · `D6.R5` idle `Set Aside` eviction & cold resume consistency (`O5`) |

---

## Goals

---

### Objectives

---

#### O2: A headless run finishes a task from one command

One command runs a prompt through the harness with no window and exits when the Run settles.

**Want**: Take the same harness to a server.

**Checks**:

- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)

**Acceptance**: A test runs the headless command with one prompt against a test server that speaks the provider's wire. It passes when the command returns no error, every line it printed with `--json` is valid JSON and the last Event is a completed Run.

**Status**: ✅ 2026-11-29; held with the command's contract since 2026-12-08, whose every part has a test

---

#### O3: A changed configuration counts at the next Run

A change to a skill, a rule, or an MCP server swaps atomically via the RCU `Service Registry` (`CatalogSnapshot`) for the next Run with zero reload command, never alters a Run under way, and drains retired MCP connections only after active readers finish (`Tier 0` metric `D6.R2`).

**Want**: Hot-swap configuration with zero reload.

**Checks**:

- [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)
- [2. Configuration changes only between Runs](../DESIGNS.md#2-configuration-changes-only-between-runs)

**Acceptance**: A `Tier 0` fake-model test edits skills and MCP definitions mid-Run. It passes when every Turn of the in-flight Run retains an identical prefix hash and undisturbed MCP tool handles, the next Run sees the updated configuration automatically, and retired MCP connections close cleanly once the old snapshot's reference count reaches 0.

**Status**: ⬜ (the part of rules and skills passes its test since 2026-12-02: the Agent rewrites a rule and adds a skill in a Run, which keeps its instruction, and the next Run carries both; MCP servers are not built)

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
2. **Upgrade in the middle of a Run (`D6.R3`):** Starting a newer Daemon while an old Daemon holds active Runs lets new and idle Sessions run on the new Daemon immediately, a Client of the new Daemon sees and drives the old one's Runs, and those Runs complete in the old Daemon, which nothing then holds.
3. **Hard Crash Recording (`D6.R4`):** Killing the Daemon via `SIGKILL` mid-tool-call ends the Run as interrupted and stores no result for the dangling `ToolCallStarted`; at the next message the model is told that the call stopped with unknown external side effects, and recovery judgment is the model's.

**Status**: ✅ 2026-12-08: 1 and 3 pass their tests since 2026-12-01, and 3 was also played once with a real model; 2 passes since 2026-12-08, in `harness/local/peers_test.go` and, with the window drawn offscreen and two real Daemons, in `apps/desktop/cmd/gotato-desktop/upgrade_test.go`, and was played with a real model that day

---

#### O5: An idle Session leaves memory and comes back whole

A Session idle past its threshold (default 30 minutes) evicts automatically (`Set Aside`: 0 goroutines, 0 retained RAM, complete Record on disk) and reloads cleanly when reopened; when all Daemon leases clear, the Daemon exits cleanly down to `0 MB` (`Tier 0` metric `D6.R5`).

**Want**: Let idle memory release automatically.

**Checks**:

- [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- [6. Memory follows idle time and leases, not manual cleanup](../DESIGNS.md#6-memory-follows-idle-time-and-leases-not-manual-cleanup)

**Acceptance**: A `Tier 0` fake-clock test ages a Session past its idle threshold (30 minutes). It passes when the Session holds zero in-memory structures or goroutines, a new prompt reads its full Transcript cleanly from disk, and dropping all leases causes clean Daemon exit after the grace period.

**Status**: ✅ 2026-12-08: `harness/aside_test.go` ages a Session by a fake clock, which leaves memory after the half hour with every goroutine it had, and whose next message reaches the model after the whole conversation; `harness/daemon/daemon_test.go` ends the Daemon once nothing holds it. The title and the folder that the list of conversations shows stay in memory, as they do for a conversation never opened.

---

### Constraints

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

**Want**: Keep the harness outside Gotato Runtime's core library.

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

### Measures

---

#### M1: Tokens and cost for a task

**Want**: Understand exact prompt, cache-write, protocol, and sub-agent spend.

**Checks**:

- [F5.3: Usage and cost](../../../apps/desktop/features/F5-inspection.md#f53-usage-and-cost)

**How**: Executed via `/eval/` (`D3.C1`–`D3.C8` at the rates of the model catalog) against real models under Tier 1–3 gating.

**Formula**:

```text
M1 = sum over Turns and Sub-agents of exact input + output + cache_read + cache_write cost ($)
     broken down by instruction, tool defs, protocol overhead, Segments, history, and tool results
```

**Last value**: 2026-12-01, loose, not from `/eval/`: one small task (read a file, write a file; 3 requests) with `claude-haiku-5-5`, run 3 times by `scripts/desktop-compare.sh cli`. The table gives the median run. The task is too small to speak for a long one, where the conversation outweighs the fixed prompt. No breakdown by part.

| Tool | Prompt tokens | Read from the cache | Output tokens | Cost |
|---|---|---|---|---|
| The harness, headless command | 7,433 | 6,617 | 232 | $0.0003 at the catalog's rates |
| Claude Code, without the person's settings | 60,044 | 51,572 | 374 | $0.0024 as it reports |
| Claude Code, as configured on the machine | 105,188 | 80,632 | 1,259 | $0.0064 as it reports |

A second task, run 3 times by hand the same day, has the Agent find and fix 3 bugs in a small Go package and run its tests; both tools passed every run. Median run: the harness sent 13,552 prompt tokens in 4 requests for about $0.0009, and Claude Code without the person's settings 84,106 in 9 requests for $0.0023. On 2026-11-30 two tasks through the live smoke test cost $0.0013 and $0.0014 (5 and 6 requests)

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

**Last value**: 2026-12-01, loose, not from `/eval/`: the small task of [M1: Tokens and cost for a task](#m1-tokens-and-cost-for-a-task), median wall time of 3 runs, the process's start and end included: 2.7 s for the harness's headless command, 5.3 s for Claude Code without the person's settings and 10.8 s with them, all three on `claude-haiku-5-5` in 3 requests. On their own models, so not comparable in time: Codex CLI 13.9 s, pi 10.7 s, agy 18.2 s. On the second task of M1 (fix 3 bugs, run the tests), the harness took 6.2, 7.0 and 10.6 s and Claude Code without the person's settings 10.3, 10.5 and 17.7 s. No attribution. On 2026-11-30 the two tasks of the live smoke test took 8.7 s and 9.9 s, with 0.66 s to the first token of a reply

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

### Benchmarks

---

#### B1: The task set

A versioned task set executed by the root `/eval/` pipeline across `D1`–`D6` scores the harness and ablations.

**Want**: Verify changes systematically across effectiveness, cost, and durability.

**Checks**:

- [F3: Tools](../features/F3-tools.md)
- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

**Problem set**: 12 tasks, 8 chosen on 2026-12-03, 3 added that day, 2 of them everyday work, and 1 added on 2026-12-04 with `view`, each of another kind and each for the clue it gives, listed under *The task set* in `specs/eval.md`; all are built.

**Formula**:

```text
B1 = pass@1 (D1.T1) and pass^k (D1.T2) over tasks in /eval/ (+ private --extra-tasks overlay)
```

**Last score**: 8 of the 11 tasks of 2026-12-03, with `claude-haiku-5-5`, 3 trials each: all 24 passed, so `pass^3` holds on each of the 8; `contradictory-tests`, `folder-rules` and `trace-a-setting` were not played that day.

---

### Comparisons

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
| The harness, headless command | 23.9 MB | 1 | |
| pi | 165 MB | 1 | 0.14 |
| agy | 226 MB | 2 | 0.11 |
| Claude Code, without the person's settings | 272 MB | 3 | 0.09 |
| Codex CLI | 304 MB | 7 | 0.08 |
| Claude Code, as configured on the machine | 392 MB | 3 | 0.06 |

A dozen at once (`scripts/desktop-compare.sh dozen`): 12 Sessions on the task in one Daemon peaked at 33 MB in 1 process (19 MB idle) and ended in 3.8 s; 12 processes of Claude Code without the person's settings peaked at 3,289 MB in 17 processes and ended in 7.5 s. All 24 tasks were done.
