# Roadmap

**Current checkpoints**: `CP3` and `CP4.2`, whose first cut is on `main`. The first cut is checked with fake models and a live smoke test, and neither is met: each still owes its acceptance checks, its baselines in their stated form, and its judgement. The checkpoints of the window, `CP1`, `CP2` and the rest of `CP4`, are in [apps/desktop/plan/ROADMAP.md](../../../apps/desktop/plan/ROADMAP.md).

Every checkpoint follows the same shape: build its acceptance checks first and see them fail, build its features, then run those checks plus the applicable `/eval/` tier to judge it ([GOALS.md](GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers)).

## Now & Next

- **Built ahead of its checks (`🟨 CP3`, `🟨 CP4.2`):** the 4 tools, rules and skills, and the Daemon with Detach and Reattach. Its checks are unit tests; [FEATURES.md](../FEATURES.md) names the gap of each item.
- **Next, by checkpoint (2026-12-02):** work follows the checkpoints in their order, and inside one the order below. An item that comes up is placed under its checkpoint before it is started, and one that waits for a choice of the maintainer is passed over until the choice is made.
  1. [CP3.1: Acceptance for the harness](#cp31-acceptance-for-the-harness): [I7: Tests of the tools, RCU registry, crash recording, and headless command](ISSUES.md#i7-tests-of-the-tools-rcu-registry-crash-recording-and-headless-command), for what the first cut built; then, after the maintainer's choice in [Which tasks the task set holds](TODO.md#p2discussion-which-tasks-the-task-set-holds), [I5: The task set and root /eval/ pipeline](ISSUES.md#i5-the-task-set-and-root-eval-pipeline) and then [I6: A baseline of the five agent CLIs](ISSUES.md#i6-a-baseline-of-the-five-agent-clis). [How the Context grows more slowly](TODO.md#p2discussion-how-the-context-grows-more-slowly) waits for a choice as well.
  2. [CP3.2: Model and headless command](#cp32-model-and-headless-command): no issue is open, and its features name their gaps.
  3. [CP3.3: Tools & Shared Sandbox](#cp33-tools--shared-sandbox): [F3.6: Scratchpad](../features/F3-tools.md#f36-scratchpad), the folder of a Session and its removal with the Session; then [I24: A long shell output reaches the model without its end](ISSUES.md#i24-a-long-shell-output-reaches-the-model-without-its-end), which needs that folder; then the Agent's own use of the Scratchpad, once [What the Scratchpad leaves open](TODO.md#p2discussion-what-the-scratchpad-leaves-open) is measured; then [I16: A model sometimes writes the list of an edit as broken text](ISSUES.md#i16-a-model-sometimes-writes-the-list-of-an-edit-as-broken-text), which needs the task set. [What bounds the shell tool](TODO.md#p2discussion-what-bounds-the-shell-tool) waits for a choice.
  4. [CP3.4: Configuration & RCU Registry](#cp34-configuration--rcu-registry): its checks are part of I7.
  5. [CP3.5: Shared MCP Pool](#cp35-shared-mcp-pool), then [CP3.6: Judgement of the harness](#cp36-judgement-of-the-harness).
  6. [CP4.2: Sessions, Client Daemon, and Multi-Agent](#cp42-sessions-client-daemon-and-multi-agent): [I19: The harness does not build for Windows, and nothing has run on Linux](ISSUES.md#i19-the-harness-does-not-build-for-windows-and-nothing-has-run-on-linux), which is also the first step of [F7.3: The harness on a server](../features/F7-remote-and-extensions.md#f73-the-harness-on-a-server); [I20: Set Aside may need no warm-Session lease](ISSUES.md#i20-set-aside-may-need-no-warm-session-lease), whose test is in and whose documents are owed; then the upgrade beside a running Daemon ([F2.3: Session lifecycle, Detach, and zero-downtime upgrade](../features/F2-sessions-and-workspaces.md#f23-session-lifecycle-detach-and-zero-downtime-upgrade)) and sub-agents ([F2.9: Multi-agent orchestration](../features/F2-sessions-and-workspaces.md#f29-multi-agent-orchestration)).
  7. With the window's checkpoints, where its track joins at [CP4: The daily tool, 0.1](../../../apps/desktop/plan/ROADMAP.md#cp4-the-daily-tool-01): [I23: A message sent between two Runs starts a Run of its own](ISSUES.md#i23-a-message-sent-between-two-runs-starts-a-run-of-its-own) with [CP4.3](../../../apps/desktop/plan/ROADMAP.md#cp43-tool-calls-progress-and-control-of-a-run), and [I17: A file a shell command changed is not shown as changed](ISSUES.md#i17-a-file-a-shell-command-changed-is-not-shown-as-changed) with [CP4.4](../../../apps/desktop/plan/ROADMAP.md#cp44-inspection), which waits for a choice of how the sandbox learns what a command changed.
- **Cross-module dependency (`docs/runtime/`):** [I3](../../runtime/plan/ISSUES.md#i3-support-mid-run-custom-application-events-or-metadata-updates-in-record) adds generic mid-Run custom event / metadata persistence and SSE broadcast in Gotato Runtime before `CP4.2` wires `update_session` timeline persistence.

---

## Summary

```text
Roadmap
├── 🟨 CP3: The harness works with no window — decoupled services behind one command + root /eval/
│   ├── ⬜ CP3.1: Acceptance for the harness — /eval/ task set, CLI baselines, Tier 0 checks
│   ├── 🟨 CP3.2: Model and headless command
│   ├── 🟨 CP3.3: Tools & Shared Sandbox — minimal read, write/edit, shell + protocol tools + Scratchpad
│   ├── 🟨 CP3.4: Configuration & RCU Registry — skills, rules, layers, atomic swaps between Runs
│   ├── ⬜ CP3.5: Shared MCP Pool — pooled connections with RCU connection draining
│   └── ⬜ CP3.6: Judgement of the harness — /eval/ suite & CLI comparison
├── 🟨 CP4: The daily tool, 0.1 — Client–Daemon separation, Multi-Agent, and a day of work
│   └── 🟨 CP4.2: Sessions, Client Daemon, and Multi-Agent — self-spawn, Detach/Reattach, upgrade, Set Aside, self-report
└── ⬜ CP5: Remote and extensions — multi-node cloud cluster & declarative UI boundaries
```

CP3 does not depend on CP2, the window's checkpoint, and CP4 joins both.

---

## CP3: The harness works with no window

**Status**: 🟨

A first cut of the tools, the configuration and the headless command is built ahead of its checks. Still to build: the Shared MCP Pool and the root `/eval/` pipeline, before the harness is tied to the window.

**Exit criteria** (6):

- **Sub-checkpoints**
  - [CP3.1: Acceptance for the harness](#cp31-acceptance-for-the-harness) is met.
  - [CP3.2: Model and headless command](#cp32-model-and-headless-command) is met.
  - [CP3.3: Tools & Shared Sandbox](#cp33-tools--shared-sandbox) is met.
  - [CP3.4: Configuration & RCU Registry](#cp34-configuration--rcu-registry) is met.
  - [CP3.5: Shared MCP Pool](#cp35-shared-mcp-pool) is met.
  - [CP3.6: Judgement of the harness](#cp36-judgement-of-the-harness) is met.

---

### CP3.1: Acceptance for the harness

**Status**: ⬜

Scaffolds the independent root `/eval/` module, collects CLI baselines, and builds `Tier 0` checks for tools, RCU snapshots, shared MCP pools, and honest crash recording.

**Delivers** (3):

- [I5: The task set and root /eval/ pipeline](ISSUES.md#i5-the-task-set-and-root-eval-pipeline)
- [I6: A baseline of the five agent CLIs](ISSUES.md#i6-a-baseline-of-the-five-agent-clis)
- [I7: Tests of the tools, RCU registry, crash recording, and headless command](ISSUES.md#i7-tests-of-the-tools-rcu-registry-crash-recording-and-headless-command)

**Exit criteria** (6):

- **Benchmarks**
  - [B1: The task set](GOALS.md#b1-the-task-set): `/eval/` runs and baseline CLI scores (`D1.T1`–`D1.T8`, `D2.L1`–`D2.L3`, `D3.C1`–`D3.C3`) are recorded.
- **Comparisons**
  - [C3: Memory of a headless run against agent CLIs](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis): baseline RSS recorded.
- **Objectives**
  - [O2: A headless run finishes a task from one command](GOALS.md#o2-a-headless-run-finishes-a-task-from-one-command): check runs.
  - [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run): `Tier 0` RCU check runs; the first cut of the swap was built before it, so it is not seen to fail first.
- **Constraints**
  - [R2: The harness imports no window](GOALS.md#r2-the-harness-imports-no-window): check passes.
  - [R4: One more Session starts no process](GOALS.md#r4-one-more-session-starts-no-process): `Tier 0` pool check runs and fails prior to implementation.

Open: [Which tasks the task set holds](TODO.md#p2discussion-which-tasks-the-task-set-holds).

---

### CP3.2: Model and headless command

**Status**: 🟨, a first cut built ahead of its checks

Connects real model endpoints and strengthens `cmd/gotato-run` as a thin Client into the harness.

**Delivers** (2):

- [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)
- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

**Exit criteria** (1):

- **Objectives**
  - [O2: A headless run finishes a task from one command](GOALS.md#o2-a-headless-run-finishes-a-task-from-one-command)

---

### CP3.3: Tools & Shared Sandbox

**Status**: 🟨, a first cut built ahead of its checks

Builds the Shared Sandbox / Execution Service with minimal environment tools (`read`, `write`, `edit`, `bash` including search via `rg`/`fd`/`find` and background tasks; no separate `search` tool) plus initial harness protocol tools (`update_session`, `load_skill`, and multi-agent protocol surface) and changed-files/read-files ledgers.

**Delivers** (5):

- [F3.1: Read a file](../features/F3-tools.md#f31-read-a-file)
- [F3.2: Write and edit a file](../features/F3-tools.md#f32-write-and-edit-a-file)
- [F3.3: Protocol tools](../features/F3-tools.md#f33-protocol-tools)
- [F3.4: Shell](../features/F3-tools.md#f34-shell)
- [F3.6: Scratchpad](../features/F3-tools.md#f36-scratchpad)

**Owed from the first cut** (2):

- [I16: A model sometimes writes the list of an edit as broken text](ISSUES.md#i16-a-model-sometimes-writes-the-list-of-an-edit-as-broken-text)
- [I24: A long shell output reaches the model without its end](ISSUES.md#i24-a-long-shell-output-reaches-the-model-without-its-end)

**Exit criteria** (1):

- `Tier 0` tests of the 4 minimal environment tools, protocol tools, and crash recording pass.

Open: [What bounds the shell tool](TODO.md#p2discussion-what-bounds-the-shell-tool), [What the Scratchpad leaves open](TODO.md#p2discussion-what-the-scratchpad-leaves-open).

---

### CP3.4: Configuration & RCU Registry

**Status**: 🟨, a first cut built ahead of its checks

Builds disk configuration layers (`Global`, `Workspace`, `Folder`), on-demand `load_skill`, and the `Service Registry` (`atomic.Pointer[CatalogSnapshot]`, per-Run `Acquire`/`Release`).

**Delivers** (4):

- [F4.2: Skills](../features/F4-configuration.md#f42-skills)
- [F4.3: Rules](../features/F4-configuration.md#f43-rules)
- [F4.4: Layers](../features/F4-configuration.md#f44-layers)
- [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)

**Exit criteria** (1):

- **Objectives**
  - [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run)

---

### CP3.5: Shared MCP Pool

**Status**: ⬜

Brings shared MCP Servers & Resources into the harness through `adapters/mcp`, wired with RCU snapshot diffing and ref-counted Connection Draining.

**Delivers** (1):

- [F3.5: MCP servers](../features/F3-tools.md#f35-mcp-servers)

**Exit criteria** (1):

- **Constraints**
  - [R4: One more Session starts no process](GOALS.md#r4-one-more-session-starts-no-process)

---

### CP3.6: Judgement of the harness

**Status**: ⬜

Runs the `/eval/` suite (`Tier 0`–`Tier 3` as authorized) across the headless harness and compares results with the five baseline agent CLIs.

**Exit criteria** (7):

- **Benchmarks**
  - [B1: The task set](GOALS.md#b1-the-task-set)
- **Comparisons**
  - [C3: Memory of a headless run against agent CLIs](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis): recorded.
- **Constraints**
  - [R2: The harness imports no window](GOALS.md#r2-the-harness-imports-no-window)
  - [R3: Public API of the runtime only](GOALS.md#r3-public-api-of-the-runtime-only)
- **Do not hold the release**
  - [M1: Tokens and cost for a task](GOALS.md#m1-tokens-and-cost-for-a-task)
  - [M2: Time for a task](GOALS.md#m2-time-for-a-task)
  - [M4: Memory for one more Session](GOALS.md#m4-memory-for-one-more-session)

---

## CP4.2: Sessions, Client Daemon, and Multi-Agent

A part of [CP4: The daily tool, 0.1](../../../apps/desktop/plan/ROADMAP.md#cp4-the-daily-tool-01), which joins the window and the harness.

**Status**: 🟨, a first cut built ahead of its checks

Wires the single-binary `cmd/gotato-desktop daemon` self-spawn (`Setsid: true`), per-PID Unix socket + `adapters/http` SSE (`after_seq`) transport, zero-downtime `NotWriter` / Safe-Point draining upgrades, conversation-only left sidebar with `SettingsPanel` (`S6`), 30m/cold-cache `Set Aside` + lease-based Daemon exit, Shared Orchestration Multi-Agent delegation (`spawn_agent`, `send_message`, `read_agent`, `Notice` wakeup), and Objective vs Semantic state (`update_session` via Runtime `I3`). Multi-Workspace sidebar trees (`F2.1`) and manual `Done`/`Archived` groups stay deferred past v0.1.

**Delivers** (8):

- [F2.2: Session list](../../../apps/desktop/features/F2-sessions-and-workspaces.md#f22-session-list)
- [F2.3: Session lifecycle, Detach, and zero-downtime upgrade](../features/F2-sessions-and-workspaces.md#f23-session-lifecycle-detach-and-zero-downtime-upgrade)
- [F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording)
- [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- [F2.6: Many Sessions at once](../features/F2-sessions-and-workspaces.md#f26-many-sessions-at-once)
- [F2.7: A quick Session for a small job](../../../apps/desktop/features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job)
- [F2.8: Self-reporting sessions](../features/F2-sessions-and-workspaces.md#f28-self-reporting-sessions)
- [F2.9: Multi-agent orchestration](../features/F2-sessions-and-workspaces.md#f29-multi-agent-orchestration)
- Plus [F4.6: Settings view](../../../apps/desktop/features/F4-configuration.md#f46-settings-view) (9 total delivered sub-features).

**Exit criteria** (2):

- **Objectives**
  - [O4: A detached, upgraded, or crashed Session recovers cleanly](GOALS.md#o4-a-detached-upgraded-or-crashed-session-recovers-cleanly)
  - [O5: An idle Session leaves memory and comes back whole](GOALS.md#o5-an-idle-session-leaves-memory-and-comes-back-whole)

**Owed from the first cut** (2):

- [I19: The harness does not build for Windows, and nothing has run on Linux](ISSUES.md#i19-the-harness-does-not-build-for-windows-and-nothing-has-run-on-linux)
- [I20: Set Aside may need no warm-Session lease](ISSUES.md#i20-set-aside-may-need-no-warm-session-lease)

Open: [How a quick Session for a small job starts](../../../apps/desktop/plan/TODO.md#p2discussion-how-a-quick-session-for-a-small-job-starts).

---

## CP5: Remote and extensions

**Status**: ⬜

Long-term. Extends the Client–Daemon HTTP/SSE transport (`F7.1`) to remote cloud service clusters (`Shared Sandbox`, `MCP Pool`, `Orchestration` across pods) and adds Go extensions plus declarative, versioned custom UI component boundaries (`F7.2`) when daily work calls for them.

**Delivers** (3):

- [F7.1: Local and remote Sessions in one window](../features/F7-remote-and-extensions.md#f71-local-and-remote-sessions-in-one-window)
- [F7.2: Extensions in Go and UI boundaries](../features/F7-remote-and-extensions.md#f72-extensions-in-go-and-ui-boundaries)
- [F7.3: The harness on a server](../features/F7-remote-and-extensions.md#f73-the-harness-on-a-server)

Open: [What shape the extension host takes](TODO.md#p2discussion-what-shape-the-extension-host-takes).
