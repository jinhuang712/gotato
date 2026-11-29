# Roadmap

**Current checkpoint**: [CP1: A proof of concept](#cp1-a-proof-of-concept). One criterion is open: the window has never been opened on screen. A first cut of `CP2`, `CP3` and `CP4` is on `main` beside it, checked with fake models and offscreen tests, and no checkpoint after `CP1` is met: each still owes its measurements, its baselines, and a run with a real model.

Every checkpoint follows the same shape: build its acceptance checks first and see them fail, build its features, then run those checks plus the applicable `/eval/` tier to judge it ([GOALS.md](GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers)).

## Now & Next

- **Current (`🟨 CP1`):** 4 of 5 criteria met; 1 remaining: open the app on screen with a real model and verify it renders a streamed reply. It needs a key in `~/.config/gotato/env`.
- **Built ahead of its checks (`🟨 CP2`, `🟨 CP3`, `🟨 CP4`):** the window as a Client of the Daemon, the 4 tools, rules and skills, the Daemon with Detach and Reattach, tool cards, progress, the queue, the Overview pane and the Settings view. Its checks are unit tests, offscreen window tests and one end-to-end test; [FEATURES.md](../FEATURES.md) names the gap of each item.
- **Next (parallel once CP1 closes):**
  - **Window track (`🟨 CP2`):** owed: [CP2.1](#cp21-acceptance-for-the-window) — [I2](ISSUES.md#i2-a-baseline-of-the-four-desktop-apps) (desktop app baselines), [I3](ISSUES.md#i3-a-frame-time-probe) (frame-time probe), [I4](ISSUES.md#i4-offscreen-tests-of-the-conversation-window) (offscreen tests).
  - **Harness & `/eval/` track (`🟨 CP3`):** owed: [CP3.1](#cp31-acceptance-for-the-harness) — [I5](ISSUES.md#i5-the-task-set-and-root-eval-pipeline) (root `/eval/` module & task set), [I6](ISSUES.md#i6-a-baseline-of-the-five-agent-clis) (CLI baselines), [I7](ISSUES.md#i7-tests-of-the-tools-rcu-registry-crash-recording-and-headless-command) (tools, RCU, crash tests).
  - Both tracks join at **`🟨 CP4`** (Daily tool 0.1: Client–Daemon self-spawn over per-PID Unix sockets + `adapter/http` SSE, 30m/cold-cache `Set Aside`, Multi-Agent Orchestration, Objective vs Semantic state, conversation-only UI + `Overview` sidebar). Owed: crash recording ([I12](ISSUES.md#i12-a-hard-kill-in-the-middle-of-a-tool-call-is-not-recorded)), the upgrade beside a running Daemon, the MCP pool, sub-agents and the Context Profile.
- **Cross-module dependency (`docs/runtime/`):** [I3](../../../docs/runtime/plan/ISSUES.md#i3-support-mid-run-custom-application-events-or-metadata-updates-in-record) adds generic mid-Run custom event / metadata persistence and SSE broadcast in Gotato Runtime before `CP4.2` wires `update_session` timeline persistence.
- **Blocking / near-term discussions in [TODO.md](TODO.md):** [How Chinese input is checked](TODO.md#p1discussion-how-chinese-input-is-checked), [How the conversation window looks](TODO.md#p2discussion-how-the-conversation-window-looks), [Which screens the UI spec locks for the first release](TODO.md#p2discussion-which-screens-the-ui-spec-locks-for-the-first-release), [Which tasks the task set holds](TODO.md#p2discussion-which-tasks-the-task-set-holds), [How two layers that disagree combine](TODO.md#p2discussion-how-two-layers-that-disagree-combine), [What bounds the shell tool](TODO.md#p2discussion-what-bounds-the-shell-tool).

---

## Summary

```text
Roadmap
├── 🟨 CP1: A proof of concept — one window on one Session with a real model
├── 🟨 CP2: The native window holds a conversation — the toolkit passes or gets fixed
│   ├── ⬜ CP2.1: Acceptance for the window — the checks, built first
│   ├── ⬜ CP2.2: Conversation shell — streaming, selection, and long conversations
│   ├── ⬜ CP2.3: Composer — input methods, several lines, paste, inline model/effort
│   └── ⬜ CP2.4: Judgement of the window — the same checks, run again
├── 🟨 CP3: The harness works with no window — decoupled services behind one command + root /eval/
│   ├── ⬜ CP3.1: Acceptance for the harness — /eval/ task set, CLI baselines, Tier 0 checks
│   ├── ⬜ CP3.2: Model and headless command
│   ├── ⬜ CP3.3: Tools & Shared Sandbox — minimal read, write/edit, shell + protocol tools
│   ├── ⬜ CP3.4: Configuration & RCU Registry — skills, rules, layers, atomic swaps between Runs
│   ├── ⬜ CP3.5: Shared MCP Pool — pooled connections with RCU connection draining
│   └── ⬜ CP3.6: Judgement of the harness — /eval/ suite & CLI comparison
├── 🟨 CP4: The daily tool, 0.1 — Client–Daemon separation, Multi-Agent, and a day of work
│   ├── ⬜ CP4.1: Acceptance for daily use — Client–Daemon, crash, Set Aside & daily scenarios
│   ├── ⬜ CP4.2: Sessions, Client Daemon, and Multi-Agent — self-spawn, Detach/Reattach, upgrade, Set Aside, self-report
│   ├── ⬜ CP4.3: Tool calls, progress, and control of a Run — inline cards, ProgressView, Steer/Interrupt/Stop
│   ├── ⬜ CP4.4: Inspection — Composer ContextRing, Overview sidebar, exact cost & compactions
│   └── ⬜ CP4.5: Judgement of daily use — Tier 0–3 gates & a working day
└── ⬜ CP5: Remote and extensions — multi-node cloud cluster & declarative UI boundaries
```

CP2 and CP3 do not depend on each other, and CP4 joins both.

---

## CP1: A proof of concept

**Status**: 🟨

One window on one Session reaches a real model, and a headless command runs one prompt. It lives in `apps/desktop` on `main` and proves Gotato Runtime and MyGo work in one zero-cgo binary. One criterion remains open.

**Delivers** (4), a first cut of each:

- [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
- [F1.3: Composer](../features/F1-conversation.md#f13-composer)
- [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)
- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

**Exit criteria** (5):

- **Objectives**
  - [O2: A headless run finishes a task from one command](GOALS.md#o2-a-headless-run-finishes-a-task-from-one-command): ✅ 2026-11-29.
- **Its own**
  - The headless command gets a streamed reply from a real model: ✅ 2026-11-29 with 15 pieces of text from `claude-haiku-5-5` at effort `xhigh`.
  - A prompt typed into the composer is answered in the window with no window on screen: ✅ 2026-11-29 by 3 offscreen tests.
  - The window opens on screen and shows the reply of a real model: ⬜ never run.
  - The code is on `main` in the Gotato monorepo (`apps/desktop`), passing `scripts/check.sh apps/desktop` and CI: ✅ 2026-11-29.

---

## CP2: The native window holds a conversation

**Status**: ⬜

Not started. Proves that pure-Go native UI can carry an entire workday conversation cleanly without falling back to a webview. Failing UI behavior is fixed in `window/` or MyGo until every check passes.

**Exit criteria** (4):

- **Sub-checkpoints**
  - [CP2.1: Acceptance for the window](#cp21-acceptance-for-the-window) is met.
  - [CP2.2: Conversation shell](#cp22-conversation-shell) is met.
  - [CP2.3: Composer](#cp23-composer) is met.
  - [CP2.4: Judgement of the window](#cp24-judgement-of-the-window) is met.

---

### CP2.1: Acceptance for the window

**Status**: ⬜

Builds every `Tier 0` window check before feature work and sees them fail on an empty shell.

**Delivers** (3):

- [I2: A baseline of the four desktop apps](ISSUES.md#i2-a-baseline-of-the-four-desktop-apps)
- [I3: A frame-time probe](ISSUES.md#i3-a-frame-time-probe)
- [I4: Offscreen tests of the conversation window](ISSUES.md#i4-offscreen-tests-of-the-conversation-window)

**Exit criteria** (7):

- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): baselines recorded.
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): baselines recorded.
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): probe runs.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): probe runs.
- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input): check runs.
- **Constraints**
  - [R1: One binary with no cgo and no webview](GOALS.md#r1-one-binary-with-no-cgo-and-no-webview): check runs.
  - [R3: Public API of the runtime only](GOALS.md#r3-public-api-of-the-runtime-only): check runs.

Open: [How Chinese input is checked](TODO.md#p1discussion-how-chinese-input-is-checked).

---

### CP2.2: Conversation shell

**Status**: ⬜

Builds the centered reading column, Markdown streaming, selection, and 1,000-message virtualization on Gotato's core with a fake model.

**Delivers** (3):

- [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
- [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy)
- [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)

**Exit criteria** (2):

- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): recorded.

Open: [How the conversation window looks](TODO.md#p2discussion-how-the-conversation-window-looks) (wireframe baseline in [specs/UIUX.md](../specs/UIUX.md) and [prototype/](../prototype/README.md)).

---

### CP2.3: Composer

**Status**: ⬜

Builds the floating Composer card with 1–8 line auto-grow, Chinese IME safety, attachments, and inline `ModelSelector`.

**Delivers** (1):

- [F1.3: Composer](../features/F1-conversation.md#f13-composer)

**Exit criteria** (1):

- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input)

---

### CP2.4: Judgement of the window

**Status**: ⬜

Runs every window check again and records Gotato Desktop against desktop app baselines.

**Exit criteria** (7):

- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): recorded.
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): recorded.
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): recorded.
- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input)
- **Constraints**
  - [R1: One binary with no cgo and no webview](GOALS.md#r1-one-binary-with-no-cgo-and-no-webview)
  - [R3: Public API of the runtime only](GOALS.md#r3-public-api-of-the-runtime-only)

---

## CP3: The harness works with no window

**Status**: ⬜

Not started. Builds the headless cluster services, minimal tools, RCU Service Registry, Shared MCP Pool, and root `/eval/` pipeline before tying them to the window.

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
  - [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run): `Tier 0` RCU check runs and fails prior to implementation.
- **Constraints**
  - [R2: The harness imports no window](GOALS.md#r2-the-harness-imports-no-window): check passes.
  - [R4: One more Session starts no process](GOALS.md#r4-one-more-session-starts-no-process): `Tier 0` pool check runs and fails prior to implementation.

Open: [Which tasks the task set holds](TODO.md#p2discussion-which-tasks-the-task-set-holds).

---

### CP3.2: Model and headless command

**Status**: ⬜

Connects real model endpoints and strengthens `cmd/gotato-run` as a thin Client into the harness.

**Delivers** (2):

- [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)
- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

**Exit criteria** (1):

- **Objectives**
  - [O2: A headless run finishes a task from one command](GOALS.md#o2-a-headless-run-finishes-a-task-from-one-command)

---

### CP3.3: Tools & Shared Sandbox

**Status**: ⬜

Builds the Shared Sandbox / Execution Service with minimal environment tools (`read`, `write`, `edit`, `bash` including search via `rg`/`fd`/`find` and background tasks; no separate `search` tool) plus initial harness protocol tools (`update_session`, `load_skill`, and multi-agent protocol surface) and changed-files/read-files ledgers.

**Delivers** (4):

- [F3.1: Read a file](../features/F3-tools.md#f31-read-a-file)
- [F3.2: Write and edit a file](../features/F3-tools.md#f32-write-and-edit-a-file)
- [F3.3: Protocol tools](../features/F3-tools.md#f33-protocol-tools)
- [F3.4: Shell](../features/F3-tools.md#f34-shell)

**Exit criteria** (1):

- `Tier 0` tests of the 4 minimal environment tools, protocol tools, and crash recording pass.

---

### CP3.4: Configuration & RCU Registry

**Status**: ⬜

Builds disk configuration layers (`Global`, `Workspace`, `Folder`), on-demand `load_skill`, and the `Service Registry` (`atomic.Pointer[CatalogSnapshot]`, per-Run `Acquire`/`Release`).

**Delivers** (4):

- [F4.2: Skills](../features/F4-configuration.md#f42-skills)
- [F4.3: Rules](../features/F4-configuration.md#f43-rules)
- [F4.4: Layers](../features/F4-configuration.md#f44-layers)
- [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)

**Exit criteria** (1):

- **Objectives**
  - [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run)

Open: [How two layers that disagree combine](TODO.md#p2discussion-how-two-layers-that-disagree-combine).

---

### CP3.5: Shared MCP Pool

**Status**: ⬜

Brings shared MCP Servers & Resources into the harness through `adapter/mcp`, wired with RCU snapshot diffing and ref-counted Connection Draining.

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

## CP4: The daily tool, 0.1

**Status**: ⬜

Not started. Joins the native window Client and the decoupled Daemon cluster into Gotato Desktop 0.1 for daily work.

**Exit criteria** (5):

- **Sub-checkpoints**
  - [CP4.1: Acceptance for daily use](#cp41-acceptance-for-daily-use) is met.
  - [CP4.2: Sessions, Client Daemon, and Multi-Agent](#cp42-sessions-client-daemon-and-multi-agent) is met.
  - [CP4.3: Tool calls, progress, and control of a Run](#cp43-tool-calls-progress-and-control-of-a-run) is met.
  - [CP4.4: Inspection](#cp44-inspection) is met.
  - [CP4.5: Judgement of daily use](#cp45-judgement-of-daily-use) is met.

---

### CP4.1: Acceptance for daily use

**Status**: ⬜

Writes end-to-end daily, failure, upgrade, `Set Aside`, and multi-agent scripts before wiring the daily workbench.

**Delivers** (3):

- [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios)
- [I9: A set of daily failures](ISSUES.md#i9-a-set-of-daily-failures)
- [I10: A measurement of a long stay](ISSUES.md#i10-a-measurement-of-a-long-stay)

**Exit criteria** (3):

- **Objectives**
  - [O4: A detached, upgraded, or crashed Session recovers cleanly](GOALS.md#o4-a-detached-upgraded-or-crashed-session-recovers-cleanly): `Tier 0` checks run and fail prior to implementation.
  - [O5: An idle Session leaves memory and comes back whole](GOALS.md#o5-an-idle-session-leaves-memory-and-comes-back-whole): `Tier 0` check runs and fails prior to implementation.
  - [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work): scenarios written.

Open: [What a day of work in Gotato Desktop means](TODO.md#p2discussion-what-a-day-of-work-in-gotato-desktop-means).

---

### CP4.2: Sessions, Client Daemon, and Multi-Agent

**Status**: ⬜

Wires the single-binary `cmd/gotato-desktop daemon` self-spawn (`Setsid: true`), per-PID Unix socket + `adapter/http` SSE (`after_seq`) transport, zero-downtime `NotWriter` / Safe-Point draining upgrades, conversation-only left sidebar with `SettingsPanel` (`S6`), 30m/cold-cache `Set Aside` + lease-based Daemon exit, Shared Orchestration Multi-Agent delegation (`spawn_agent`, `send_message`, `read_agent`, `Notice` wakeup), and Objective vs Semantic state (`update_session` via Runtime `I3`). Multi-Workspace sidebar trees (`F2.1`) and manual `Done`/`Archived` groups stay deferred past v0.1.

**Delivers** (8):

- [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list)
- [F2.3: Session lifecycle, Detach, and zero-downtime upgrade](../features/F2-sessions-and-workspaces.md#f23-session-lifecycle-detach-and-zero-downtime-upgrade)
- [F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording)
- [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- [F2.6: Many Sessions at once](../features/F2-sessions-and-workspaces.md#f26-many-sessions-at-once)
- [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job)
- [F2.8: Self-reporting sessions](../features/F2-sessions-and-workspaces.md#f28-self-reporting-sessions)
- [F2.9: Multi-agent orchestration](../features/F2-sessions-and-workspaces.md#f29-multi-agent-orchestration)
- Plus [F4.6: Settings view](../features/F4-configuration.md#f46-settings-view) (9 total delivered sub-features).

**Exit criteria** (2):

- **Objectives**
  - [O4: A detached, upgraded, or crashed Session recovers cleanly](GOALS.md#o4-a-detached-upgraded-or-crashed-session-recovers-cleanly)
  - [O5: An idle Session leaves memory and comes back whole](GOALS.md#o5-an-idle-session-leaves-memory-and-comes-back-whole)

Open: [How a quick Session for a small job starts](TODO.md#p2discussion-how-a-quick-session-for-a-small-job-starts).

---

### CP4.3: Tool calls, progress, and control of a Run

**Status**: ⬜

Shows collapsible inline tool call cards and live `ProgressView` inside the main conversation window, paired with non-blocking `Steer`, `Interrupt`, and `Stop` controls in the Composer.

**Delivers** (3):

- [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
- [F1.6: Control a Run in flight](../features/F1-conversation.md#f16-control-a-run-in-flight)
- [F1.7: Live progress](../features/F1-conversation.md#f17-live-progress)

**Exit criteria** (1):

- The scripts of [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios) covering tool cards, `ProgressView` reconciliation, Steer, Interrupt, and Stop pass.

---

### CP4.4: Inspection

**Status**: ⬜

Surfaces Context occupancy (`ContextRing` in Composer footer), Compactions, exact Turn/Session token & cost breakdowns, and the 7-section right `Overview` sidebar (`Context`, `Changed files`, `Files`, `Skills`, `MCP servers`, `Sub-agents`, `Background tasks`).

**Delivers** (4):

- [F5.1: What a request holds](../features/F5-inspection.md#f51-what-a-request-holds)
- [F5.2: Compactions](../features/F5-inspection.md#f52-compactions)
- [F5.3: Usage and cost](../features/F5-inspection.md#f53-usage-and-cost)
- [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress)

**Exit criteria** (1):

- The `Overview` sidebar and `ContextRing` match the exact inspection, resource ledger, and usage data reported by Gotato and the Daemon for a test Session.

---

### CP4.5: Judgement of daily use

**Status**: ⬜

Runs all `Tier 0` checks and authorized `Tier 1`–`Tier 3` `/eval/` evaluations across the complete v0.1 tool.

**Exit criteria** (6):

- **Objectives**
  - [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work)
- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): recorded (`D5.S1`, `D5.S2`).
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): recorded (`D5.S7`).
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): recorded.
- **Do not hold the release**
  - [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay)

---

## CP5: Remote and extensions

**Status**: ⬜

Long-term. Extends the Client–Daemon HTTP/SSE transport (`F7.1`) to remote cloud service clusters (`Shared Sandbox`, `MCP Pool`, `Orchestration` across pods) and adds Go extensions plus declarative, versioned custom UI component boundaries (`F7.2`) when daily work calls for them.

**Delivers** (2):

- [F7.1: Local and remote Sessions in one window](../features/F7-remote-and-extensions.md#f71-local-and-remote-sessions-in-one-window)
- [F7.2: Extensions in Go and UI boundaries](../features/F7-remote-and-extensions.md#f72-extensions-in-go-and-ui-boundaries)

Open: [What shape the extension host takes](TODO.md#p2discussion-what-shape-the-extension-host-takes).
