# Goals

The goals are checked on the maintainer's machine, a Mac with Apple silicon, and each result names its date. A proof of concept gave one goal its first result, and the rest have none. No goal carries a numeric limit either: Gotato Desktop measures first, and [Which limits to set once the first numbers exist](TODO.md#p2discussion-which-limits-to-set-once-the-first-numbers-exist) holds the question of limits until there are numbers to set them against.

---

## Summary

```
Goals
├── Objectives
│   ├── ⬜ O1: The composer takes Chinese input — composed text never sends by accident
│   ├── ✅ O2: A headless run finishes a task from one command
│   ├── ⬜ O3: A changed configuration counts at the next Run — with no reload
│   ├── ⬜ O4: A Done conversation continues where it stopped
│   ├── ⬜ O5: An idle Session leaves memory and comes back whole
│   └── ⬜ O6: Gotato Desktop carries a day of work
├── Constraints
│   ├── ⬜ R1: One binary with no cgo and no webview
│   ├── ⬜ R2: The harness imports no window
│   ├── ⬜ R3: Public API of the runtime only
│   └── ⬜ R4: One more Session starts no process
├── Measures
│   ├── ⬜ M1: Tokens for a task
│   ├── ⬜ M2: Time for a task
│   ├── ⬜ M3: Memory over a long stay
│   ├── ⬜ M4: Memory for one more Session
│   ├── ⬜ M5: Frame time while a reply streams
│   └── ⬜ M6: Frame time while a long conversation scrolls
├── Benchmarks
│   └── ⬜ B1: The task set
└── Comparisons
    ├── ⬜ C1: Memory against desktop agent apps
    ├── ⬜ C2: Idle CPU against desktop agent apps
    └── ⬜ C3: Memory of a headless run against agent CLIs
```

---

## Goals

---

### Objectives

---

#### O1: The composer takes Chinese input

Text typed through an input method reaches the composer as the person meant it.

**Want**: Do the day's work in it.

**Checks**:

- [F1.3.1: Input methods](../features/F1-conversation.md#f131-input-methods)

**Acceptance**: Not decided. A check in three layers is proposed in [How Chinese input is checked](TODO.md#p1discussion-how-chinese-input-is-checked).

**Status**: ⬜

---

#### O2: A headless run finishes a task from one command

One command runs a prompt through the harness with no window and exits when the Run settles.

**Want**: Use the harness without the app.

**Checks**:

- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)

**Acceptance**: A test runs the headless command with one prompt against a test server that speaks the provider's wire. It passes when the command returns no error, every line it printed is valid JSON and the last Event is a completed Run.

**Status**: ✅ 2026-11-29

---

#### O3: A changed configuration counts at the next Run

A change to a skill, a rule or an MCP server reaches the next Run with no action from the person and never reaches a Run under way.

**Want**: Change a skill and keep working.

**Checks**:

- [F4.5: Changes at the next Run](../features/F4-configuration.md#f45-changes-at-the-next-run)
- [4. Configuration changes between Runs](../DESIGNS.md#4-configuration-changes-between-runs)

**Acceptance**: A test starts a Run and changes a skill file while it goes. It passes when every Turn of that Run reports the same prefix hash and the next Run's request holds the changed skill.

**Status**: ⬜

---

#### O4: A Done conversation continues where it stopped

Marking a conversation as Done loses nothing.

**Want**: Set a finished task aside.

**Checks**:

- [F2.3: Open, Done and Archived](../features/F2-sessions-and-workspaces.md#f23-open-done-and-archived)
- [5. Keeping and holding are apart](../DESIGNS.md#5-keeping-and-holding-are-apart)

**Acceptance**: A test marks a Session as Done, opens it again and sends a message. It passes when the Transcript before the message is the one from before the mark.

**Status**: ⬜

---

#### O5: An idle Session leaves memory and comes back whole

A Session that waits past its idle time holds no memory, and opening it restores it.

**Want**: Never manage memory.

**Checks**:

- [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- [5. Keeping and holding are apart](../DESIGNS.md#5-keeping-and-holding-are-apart)

**Acceptance**: A test lets a Session idle past its time on a fake clock. It passes when the runtime reports no copy of it in memory and a new Run on it reads the whole Transcript.

**Status**: ⬜

---

#### O6: Gotato Desktop carries a day of work

The maintainer does a working day in Gotato Desktop without going back to another agent tool.

**Want**: Do the day's work in it.

**Checks**:

- [F1: Conversation](../features/F1-conversation.md)
- [F2: Sessions and Workspaces](../features/F2-sessions-and-workspaces.md)
- [F3: Tools](../features/F3-tools.md)

**Acceptance**: Not decided. [What a day of work in Gotato Desktop means](TODO.md#p2discussion-what-a-day-of-work-in-gotato-desktop-means) holds the question.

**Status**: ⬜

---

### Constraints

---

#### R1: One binary with no cgo and no webview

**Want**: Leave it open all day.

**Checks**:

- [2. One binary and a native window](../DESIGNS.md#2-one-binary-and-a-native-window)

**Condition**: Gotato Desktop builds as one binary with cgo off, and no window of it shows a web page.

**How**: The check script builds with `CGO_ENABLED=0` and fails when the code opens a webview window.

**Status**: ⬜

---

#### R2: The harness imports no window

**Want**: Use the harness without the app.

**Checks**:

- [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)

**Condition**: No package of `harness/` or of `cmd/gotato-run/` imports `window` or the UI toolkit.

**How**: `apps/desktop/boundary_test.go` checks the imports of both and fails on one that is not allowed.

**Status**: ⬜

---

#### R3: Public API of the runtime only

**Want**: Prevent a general harness from bending the runtime.

**Checks**:

- [1. Gotato through its public API only](../DESIGNS.md#1-gotato-through-its-public-api-only)

**Condition**: `apps/desktop` imports no package under `github.com/jinhuang712/gotato/internal/`.

**How**: `apps/desktop/boundary_test.go` checks the imports of every Go file under `apps/desktop`.

**Status**: ⬜

---

#### R4: One more Session starts no process

**Want**: Start an agent for a small job · Run many at once.

**Checks**:

- [F2.6: Many Sessions at once](../features/F2-sessions-and-workspaces.md#f26-many-sessions-at-once)
- [6. One more Session costs a goroutine](../DESIGNS.md#6-one-more-session-costs-a-goroutine)

**Condition**: Starting a Session starts no process, and two Sessions that use one MCP server share one connection to it.

**How**: A test starts Sessions against a fake model and a test MCP server, then counts the processes of Gotato Desktop and the connections the server saw.

**Status**: ⬜

---

### Measures

---

#### M1: Tokens for a task

**Want**: Leave it open all day, at a cost the person can see.

**Checks**:

- [F5.3: Usage and cost](../features/F5-inspection.md#f53-usage-and-cost)

**How**: Each task of [B1: The task set](#b1-the-task-set), run once through the headless command against a real model.

**Formula**:

```
M1 = input tokens + output tokens, summed over the Turns of one task
     reported for each task, with the tokens read from cache apart
```

**Last value**: none yet

---

#### M2: Time for a task

**Want**: Do the day's work in it.

**Checks**:

- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

**How**: Each task of [B1: The task set](#b1-the-task-set), run once through the headless command against a real model.

**Formula**:

```
M2 = seconds from the start of the command to its exit, for each task
```

**Last value**: none yet

---

#### M3: Memory over a long stay

**Want**: Leave it open all day.

**Checks**:

- [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)

**How**: Gotato Desktop stays open with its window visible for a fixed number of hours of scripted use. The number of hours is open in [I10: A measurement of a long stay](ISSUES.md#i10-a-measurement-of-a-long-stay).

**Formula**:

```
M3 = resident memory at the end / resident memory after the first conversation opens
     both in MB, summed over every process of Gotato Desktop
```

**Last value**: none yet

---

#### M4: Memory for one more Session

**Want**: Start an agent for a small job · Run many at once.

**Checks**:

- [F2.6: Many Sessions at once](../features/F2-sessions-and-workspaces.md#f26-many-sessions-at-once)
- [6. One more Session costs a goroutine](../DESIGNS.md#6-one-more-session-costs-a-goroutine)

**How**: The headless harness holds a number of Sessions that each run against a fake model, and the number is then raised. Both numbers are open until the measurement is built.

**Formula**:

```
M4 = (memory with n + k Sessions - memory with n Sessions) / k
     resident memory in MB, summed over every process of Gotato Desktop
```

**Last value**: none yet

---

#### M5: Frame time while a reply streams

**Want**: Leave it open all day.

**Checks**:

- [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
- [2. One binary and a native window](../DESIGNS.md#2-one-binary-and-a-native-window)

**How**: A probe records the time of every frame while a fake model streams a reply into a conversation of 1,000 messages.

**Formula**:

```
M5 = the 95th percentile of the time between two frames, in ms, over the sample
```

**Last value**: none yet

---

#### M6: Frame time while a long conversation scrolls

**Want**: Leave it open all day.

**Checks**:

- [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- [2. One binary and a native window](../DESIGNS.md#2-one-binary-and-a-native-window)

**How**: The same probe records every frame while a script scrolls a conversation of 1,000 messages from end to start.

**Formula**:

```
M6 = the 95th percentile of the time between two frames, in ms, over the sample
```

**Last value**: none yet

---

### Benchmarks

---

#### B1: The task set

A fixed set of tasks, each with a check a script can run, scores the harness.

**Want**: Do the day's work in it.

**Checks**:

- [F3: Tools](../features/F3-tools.md)
- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

**Problem set**: Not chosen. [Which tasks the task set holds](TODO.md#p2discussion-which-tasks-the-task-set-holds) holds the question.

**Formula**:

```
B1 = tasks whose check passes / tasks in the set
```

**Last score**: none yet

---

### Comparisons

---

#### C1: Memory against desktop agent apps

How much memory Gotato Desktop holds beside the desktop agent apps it replaces.

**Want**: Leave it open all day.

**Checks**:

- [2. One binary and a native window](../DESIGNS.md#2-one-binary-and-a-native-window)
- [5. Keeping and holding are apart](../DESIGNS.md#5-keeping-and-holding-are-apart)

**Against**: 4 desktop apps: Antigravity · Claude · Codex · OpenCode.

**How**: Each app and Gotato Desktop are read in 2 states: a new empty conversation · a long conversation left idle. [I2: A baseline of the four desktop apps](ISSUES.md#i2-a-baseline-of-the-four-desktop-apps) holds what is open about the states.

**Formula**:

```
C1 = memory(Gotato Desktop) / memory(app), for each of the 4 apps
memory(x) = resident memory in MB, summed over every process of x
```

**Last result**: none yet. An uncontrolled sample of 2026-11-29 read Antigravity at 2,079 MB in 13 processes and Claude at 1,692 MB in 9 processes; OpenCode was not running, and no Codex desktop app was found on the machine.

---

#### C2: Idle CPU against desktop agent apps

How much CPU Gotato Desktop uses beside the desktop agent apps while nothing happens.

**Want**: Leave it open all day.

**Checks**:

- [2. One binary and a native window](../DESIGNS.md#2-one-binary-and-a-native-window)

**Against**: 4 desktop apps: Antigravity · Claude · Codex · OpenCode.

**How**: Each app and Gotato Desktop sit with a visible window and no input, in the same 2 states as [C1: Memory against desktop agent apps](#c1-memory-against-desktop-agent-apps).

**Formula**:

```
C2 = cpu(Gotato Desktop) / cpu(app), for each of the 4 apps
cpu(x) = share of one core in percent, averaged over the sample and summed over every process of x
```

**Last result**: none yet

---

#### C3: Memory of a headless run against agent CLIs

How much memory the headless command holds beside agent CLIs on the same task.

**Want**: Use the harness without the app.

**Checks**:

- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)

**Against**: 5 agent CLIs in their headless modes: Claude Code · Codex CLI · agy · opencode · pi.

**How**: Each CLI and the headless command run every task of [B1: The task set](#b1-the-task-set) once. [I6: A baseline of the five agent CLIs](ISSUES.md#i6-a-baseline-of-the-five-agent-clis) holds what is open about the modes.

**Formula**:

```
C3 = peak(Gotato) / peak(cli), for each of the 5 CLIs
peak(x) = highest resident memory in MB during a task, summed over every process of x
```

**Last result**: none yet. An uncontrolled sample of 2026-11-29 read 10 interactive Claude Code sessions between 27 MB and 892 MB with a median of 461 MB, and 2 Codex CLI processes at 33 MB and 77 MB. The headless command peaked at 17.3 MB on one real prompt the same day.
