# Roadmap

**Current checkpoint**: [CP1: A proof of concept](#cp1-a-proof-of-concept). It lives in `apps/desktop` on `main`, and one criterion is open: the window has never been opened on screen.

Every checkpoint has the same shape: its checks are built first and seen to fail, then its features are built, then the same checks judge it.

---

## Summary

```
Roadmap
├── 🟨 CP1: A proof of concept — one window on one Session with a real model
├── ⬜ CP2: The native window holds a conversation — the toolkit passes or gets fixed
│   ├── ⬜ CP2.1: Acceptance for the window — the checks, built first
│   ├── ⬜ CP2.2: Conversation shell — streaming, selection and long conversations
│   ├── ⬜ CP2.3: Composer — input methods, several lines and paste
│   └── ⬜ CP2.4: Judgement of the window — the same checks, run again
├── ⬜ CP3: The harness works with no window — tools and configuration behind one command
│   ├── ⬜ CP3.1: Acceptance for the harness — the checks, built first
│   ├── ⬜ CP3.2: Model and headless command
│   ├── ⬜ CP3.3: Tools — read, write, search and shell
│   ├── ⬜ CP3.4: Configuration — skills, rules, layers and changes between Runs
│   ├── ⬜ CP3.5: MCP servers
│   └── ⬜ CP3.6: Judgement of the harness — the same checks, run again
├── ⬜ CP4: The daily tool, 0.1 — a day of work in Gotato Desktop
│   ├── ⬜ CP4.1: Acceptance for daily use — the checks, built first
│   ├── ⬜ CP4.2: Sessions and Workspaces
│   ├── ⬜ CP4.3: Tool calls and control of a Run
│   ├── ⬜ CP4.4: Inspection
│   └── ⬜ CP4.5: Judgement of daily use — the same checks, run again
└── ⬜ CP5: Remote and extensions — long-term, waiting for a need
```

CP2 and CP3 do not depend on each other, and CP4 needs both.

---

## CP1: A proof of concept

**Status**: 🟨

One window on one Session reaches a real model, and a headless command runs one prompt. It lives in `apps/desktop` on `main` and shows that the Gotato runtime and the UI toolkit work in one binary. One criterion is still open.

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

Not started. This checkpoint proves that native UI drawn by Go can carry a conversation all day. A check that fails is fixed until it passes, so the checkpoint has no other way to end. Its numbers are measured and recorded with no limit on them yet.

**Exit criteria** (4):

- **Sub-checkpoints**
  - [CP2.1: Acceptance for the window](#cp21-acceptance-for-the-window) is met.
  - [CP2.2: Conversation shell](#cp22-conversation-shell) is met.
  - [CP2.3: Composer](#cp23-composer) is met.
  - [CP2.4: Judgement of the window](#cp24-judgement-of-the-window) is met.

---

### CP2.1: Acceptance for the window

**Status**: ⬜

It builds every check of this checkpoint before any feature and sees each one fail on an empty window.

**Delivers** (3):

- [I2: A baseline of the four desktop apps](ISSUES.md#i2-a-baseline-of-the-four-desktop-apps)
- [I3: A frame-time probe](ISSUES.md#i3-a-frame-time-probe)
- [I4: Offscreen tests of the conversation window](ISSUES.md#i4-offscreen-tests-of-the-conversation-window)

**Exit criteria** (7):

- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): the baseline of each app is recorded.
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): the baseline of each app is recorded.
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): its probe runs.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): its probe runs.
- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input): its check runs and fails.
- **Constraints**
  - [R1: One binary with no cgo and no webview](GOALS.md#r1-one-binary-with-no-cgo-and-no-webview): its check runs.
  - [R3: Public API of the runtime only](GOALS.md#r3-public-api-of-the-runtime-only): its check runs.

Open: [How Chinese input is checked](TODO.md#p1discussion-how-chinese-input-is-checked).

---

### CP2.2: Conversation shell

**Status**: ⬜

It builds the conversation view on Gotato's core with a fake model.

**Delivers** (3):

- [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
- [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy)
- [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)

**Exit criteria** (2):

- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): its value is recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): its value is recorded.

Open: [How the conversation window looks](TODO.md#p2discussion-how-the-conversation-window-looks).

---

### CP2.3: Composer

**Status**: ⬜

It builds the text box the person writes in.

**Delivers** (1):

- [F1.3: Composer](../features/F1-conversation.md#f13-composer)

**Exit criteria** (1):

- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input)

---

### CP2.4: Judgement of the window

**Status**: ⬜

It runs every check of this checkpoint again on the finished window and records Gotato Desktop beside the desktop apps.

**Exit criteria** (7):

- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): its result is recorded.
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): its result is recorded.
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): its value is recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): its value is recorded.
- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input)
- **Constraints**
  - [R1: One binary with no cgo and no webview](GOALS.md#r1-one-binary-with-no-cgo-and-no-webview)
  - [R3: Public API of the runtime only](GOALS.md#r3-public-api-of-the-runtime-only)

---

## CP3: The harness works with no window

**Status**: ⬜

Not started. This checkpoint builds the tools and the configuration and proves them through the headless command, with no window involved.

**Exit criteria** (6):

- **Sub-checkpoints**
  - [CP3.1: Acceptance for the harness](#cp31-acceptance-for-the-harness) is met.
  - [CP3.2: Model and headless command](#cp32-model-and-headless-command) is met.
  - [CP3.3: Tools](#cp33-tools) is met.
  - [CP3.4: Configuration](#cp34-configuration) is met.
  - [CP3.5: MCP servers](#cp35-mcp-servers) is met.
  - [CP3.6: Judgement of the harness](#cp36-judgement-of-the-harness) is met.

---

### CP3.1: Acceptance for the harness

**Status**: ⬜

It fixes the task set, runs the five agent CLIs on it and builds the tests of the harness before any tool exists.

**Delivers** (3):

- [I5: The task set](ISSUES.md#i5-the-task-set)
- [I6: A baseline of the five agent CLIs](ISSUES.md#i6-a-baseline-of-the-five-agent-clis)
- [I7: Tests of the tools and of the headless command](ISSUES.md#i7-tests-of-the-tools-and-of-the-headless-command)

**Exit criteria** (6):

- **Benchmarks**
  - [B1: The task set](GOALS.md#b1-the-task-set): the set is fixed, and the score of each CLI is recorded.
- **Comparisons**
  - [C3: Memory of a headless run against agent CLIs](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis): the baseline of each CLI is recorded.
- **Objectives**
  - [O2: A headless run finishes a task from one command](GOALS.md#o2-a-headless-run-finishes-a-task-from-one-command): its check runs and fails.
  - [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run): its check runs and fails.
- **Constraints**
  - [R2: The harness imports no window](GOALS.md#r2-the-harness-imports-no-window): its check runs.
  - [R4: One more Session starts no process](GOALS.md#r4-one-more-session-starts-no-process): its check runs and fails.

Open: [Which tasks the task set holds](TODO.md#p2discussion-which-tasks-the-task-set-holds).

---

### CP3.2: Model and headless command

**Status**: ⬜

It connects a real model and gives the harness its first way in.

**Delivers** (2):

- [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)
- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

**Exit criteria** (1):

- **Objectives**
  - [O2: A headless run finishes a task from one command](GOALS.md#o2-a-headless-run-finishes-a-task-from-one-command)

---

### CP3.3: Tools

**Status**: ⬜

It builds the four tools that work on the person's files.

**Delivers** (4):

- [F3.1: Read a file](../features/F3-tools.md#f31-read-a-file)
- [F3.2: Write and edit a file](../features/F3-tools.md#f32-write-and-edit-a-file)
- [F3.3: Search](../features/F3-tools.md#f33-search)
- [F3.4: Shell](../features/F3-tools.md#f34-shell)

**Exit criteria** (1):

- The tests of the four tools pass.

---

### CP3.4: Configuration

**Status**: ⬜

It builds the configuration on disk and the way a change reaches the next Run.

**Delivers** (4):

- [F4.2: Skills](../features/F4-configuration.md#f42-skills)
- [F4.3: Rules](../features/F4-configuration.md#f43-rules)
- [F4.4: Layers](../features/F4-configuration.md#f44-layers)
- [F4.5: Changes at the next Run](../features/F4-configuration.md#f45-changes-at-the-next-run)

**Exit criteria** (1):

- **Objectives**
  - [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run)

Open: [How two layers that disagree combine](TODO.md#p2discussion-how-two-layers-that-disagree-combine).

---

### CP3.5: MCP servers

**Status**: ⬜

It brings the tools of MCP servers into the harness through Gotato's MCP adapter.

**Delivers** (1):

- [F3.5: MCP servers](../features/F3-tools.md#f35-mcp-servers)

**Exit criteria** (1):

- **Constraints**
  - [R4: One more Session starts no process](GOALS.md#r4-one-more-session-starts-no-process)

---

### CP3.6: Judgement of the harness

**Status**: ⬜

It runs the task set through the headless command and compares the result with the five agent CLIs.

**Exit criteria** (7):

- **Benchmarks**
  - [B1: The task set](GOALS.md#b1-the-task-set)
- **Comparisons**
  - [C3: Memory of a headless run against agent CLIs](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis): its result is recorded.
- **Constraints**
  - [R2: The harness imports no window](GOALS.md#r2-the-harness-imports-no-window)
  - [R3: Public API of the runtime only](GOALS.md#r3-public-api-of-the-runtime-only)
- **Do not hold the release**
  - [M1: Tokens for a task](GOALS.md#m1-tokens-for-a-task)
  - [M2: Time for a task](GOALS.md#m2-time-for-a-task)
  - [M4: Memory for one more Session](GOALS.md#m4-memory-for-one-more-session)

---

## CP4: The daily tool, 0.1

**Status**: ⬜

Not started. This checkpoint joins the window and the harness into the tool the maintainer opens every day, and it ships as 0.1.

**Exit criteria** (5):

- **Sub-checkpoints**
  - [CP4.1: Acceptance for daily use](#cp41-acceptance-for-daily-use) is met.
  - [CP4.2: Sessions and Workspaces](#cp42-sessions-and-workspaces) is met.
  - [CP4.3: Tool calls and control of a Run](#cp43-tool-calls-and-control-of-a-run) is met.
  - [CP4.4: Inspection](#cp44-inspection) is met.
  - [CP4.5: Judgement of daily use](#cp45-judgement-of-daily-use) is met.

---

### CP4.1: Acceptance for daily use

**Status**: ⬜

It writes the scenarios of a working day as scripts and builds the long measurement, before the daily features exist.

**Delivers** (3):

- [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios)
- [I9: A set of daily failures](ISSUES.md#i9-a-set-of-daily-failures)
- [I10: A measurement of a long stay](ISSUES.md#i10-a-measurement-of-a-long-stay)

**Exit criteria** (3):

- **Objectives**
  - [O4: A Done conversation continues where it stopped](GOALS.md#o4-a-done-conversation-continues-where-it-stopped): its check runs and fails.
  - [O5: An idle Session leaves memory and comes back whole](GOALS.md#o5-an-idle-session-leaves-memory-and-comes-back-whole): its check runs and fails.
  - [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work): its acceptance is written.

Open: [What a day of work in Gotato Desktop means](TODO.md#p2discussion-what-a-day-of-work-in-gotato-desktop-means).

---

### CP4.2: Sessions and Workspaces

**Status**: ⬜

It builds the lists, the three states of a conversation and the Sessions that run side by side.

**Delivers** (7):

- [F2.1: Workspaces](../features/F2-sessions-and-workspaces.md#f21-workspaces)
- [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list)
- [F2.3: Open, Done and Archived](../features/F2-sessions-and-workspaces.md#f23-open-done-and-archived)
- [F2.4: Local storage](../features/F2-sessions-and-workspaces.md#f24-local-storage)
- [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- [F2.6: Many Sessions at once](../features/F2-sessions-and-workspaces.md#f26-many-sessions-at-once)
- [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job)

**Exit criteria** (2):

- **Objectives**
  - [O4: A Done conversation continues where it stopped](GOALS.md#o4-a-done-conversation-continues-where-it-stopped)
  - [O5: An idle Session leaves memory and comes back whole](GOALS.md#o5-an-idle-session-leaves-memory-and-comes-back-whole)

Open: [What Archived adds to Done](TODO.md#p2discussion-what-archived-adds-to-done) and [How a quick Session for a small job starts](TODO.md#p2discussion-how-a-quick-session-for-a-small-job-starts).

---

### CP4.3: Tool calls and control of a Run

**Status**: ⬜

It shows what the Agent does and lets the person change its course or end it.

**Delivers** (2):

- [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
- [F1.6: Control a Run in flight](../features/F1-conversation.md#f16-control-a-run-in-flight)

**Exit criteria** (1):

- The scripts of [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios) that steer, interrupt and stop a Run pass.

---

### CP4.4: Inspection

**Status**: ⬜

It shows what a request holds, what a compaction took out and what each Turn cost.

**Delivers** (3):

- [F5.1: What a request holds](../features/F5-inspection.md#f51-what-a-request-holds)
- [F5.2: Compactions](../features/F5-inspection.md#f52-compactions)
- [F5.3: Usage and cost](../features/F5-inspection.md#f53-usage-and-cost)

**Exit criteria** (1):

- The window shows the same parts and token estimates that Gotato reports for a test Session.

---

### CP4.5: Judgement of daily use

**Status**: ⬜

It runs every check of the first three checkpoints on the whole tool.

**Exit criteria** (6):

- **Objectives**
  - [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work)
- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): its result is recorded.
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): its result is recorded.
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): its value is recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): its value is recorded.
- **Do not hold the release**
  - [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay)

---

## CP5: Remote and extensions

**Status**: ⬜

Long-term. These two features wait for the daily tool to work and for a need to call for them. The checkpoint gets its checks and its exit criteria when it is planned.

**Delivers** (2):

- [F7.1: Local and remote Sessions in one window](../features/F7-remote-and-extensions.md#f71-local-and-remote-sessions-in-one-window)
- [F7.2: Extensions in Go](../features/F7-remote-and-extensions.md#f72-extensions-in-go)

Open: [Where the HTTP client lives](TODO.md#p2discussion-where-the-http-client-lives) and [What shape the extension host takes](TODO.md#p2discussion-what-shape-the-extension-host-takes).
