# Goals

The goals of the window are checked on macOS, Windows and Linux; every result so far was taken on a Mac with Apple silicon, the offscreen tests also run on Linux in CI, and each result names its date and its machine. One constraint is met. The measures and the comparisons carry first readings of 2026-11-30, 2026-12-01, 2026-12-07 and 2026-12-08, each named loose where the root `/eval/` pipeline did not take it. No goal carries a numeric limit: Gotato Desktop measures first. The goals of the harness, and the evaluation framework that the metrics named here (`D5.S8`) come from, are in [docs/harness/plan/GOALS.md](../../../docs/harness/plan/GOALS.md).

---

## Summary

```text
Goals
├── Objectives
│   ├── ⬜ O1: The composer takes Chinese input — composed text never sends by accident
│   └── ⬜ O6: Gotato Desktop carries a day of work
├── Constraints
│   ├── ⬜ R1: One binary with no cgo and no web page in its window
│   └── ✅ R5: A Client reaches the harness through its routes alone
├── Measures
│   ├── ⬜ M3: Memory over a long stay — 1.23 over 2 hours and 21 minutes on 2026-12-08, offscreen
│   ├── ⬜ M5: Frame time while a reply streams — read on a Mac's screen on 2026-12-08
│   └── ⬜ M6: Frame time while a long conversation scrolls — read on a Mac's screen on 2026-12-08
└── Comparisons
    ├── ⬜ C1: Memory against desktop agent apps
    └── ⬜ C2: Idle CPU against desktop agent apps
```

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

**Acceptance**: A check in three layers, picked on 2026-12-02: editing tested offscreen with English text, composed input simulated offscreen, and a short list the maintainer types by hand with a real input method (`Tier 0` UI telemetry metric `D5.S8`).

**Status**: ⬜; the two offscreen layers pass since 2026-12-08, and the list typed by hand is owed

---

#### O6: Gotato Desktop carries a day of work

A developer, or a person who is not one, carries the great majority of their everyday work in Gotato Desktop, from the first start on a new machine, without falling back to another agent tool. For a developer that is finding a bug, reading an issue and working several tasks side by side, and for anyone it is sorting a folder, reading a document, writing a report and running a script.

The maintainer set three things on 2026-12-08. The goal is judged for both kinds of person. It is held as a list of kinds of work, and carries no figure such as a share of all work. A failure, such as a killed Daemon or a cut stream, is no scenario of work, so the list leaves it to the goals of the harness ([docs/harness/plan/GOALS.md](../../../docs/harness/plan/GOALS.md)) and of the runtime.

**Want**: Build a fast, lightweight general-purpose agent for everyday work.

**Checks**:

- [F1: Conversation](../features/F1-conversation.md)
- [F2: Sessions and Workspaces](../features/F2-sessions-and-workspaces.md)
- [F3: Tools](../../../docs/harness/features/F3-tools.md)

**Acceptance**: The 23 scenarios below, in three groups, which the maintainer confirmed on 2026-12-08. [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios) holds their scripts.

- **A developer's work (7)**: a codebase read and explained; a bug found and fixed; an issue read and the code changed by it; a feature across several files, with its branch, its commit and its pull request; a long command followed to its end; several tasks side by side, a conversation each; and a change reviewed.
- **Work of any kind (7)**: a folder sorted; an image handed over; a report written from materials; a script written and run on a table; a thing looked up on the web; plain conversation and work on a text, such as a question, a rewrite or a translation; and a plan first, then the work.
- **The course of a day (9)**: a first start with no key set; a Run steered, interrupted and stopped; an earlier message gone back to; the model or the effort changed; a rule stated once and followed after; a skill installed; a window closed and opened again during a Run; a conversation past a compaction; and a conversation found again the next day.
- **Joined once built (5)**, so the release of 0.1 does not wait for them, as the maintainer set on 2026-12-08: tasks handed to sub-agents; an extension developed, which the maintainer named a plugin; a watch that polls on a timer; what the Agent changed taken back; and a PDF or an office file handed over, read and changed.
- **Left out**: a failure, which the goals of the harness and of the runtime hold; work on outside systems such as mail and a calendar, until MCP servers are built; and the two items of the list of 2026-11-29 that no person sets out to do, the zero-downtime upgrade and `Set Aside`, whose place is open.

**Status**: ⬜

---

### Constraints

---

#### R1: One binary with no cgo and no web page in its window

**Want**: Leave the native window open all day.

**Checks**:

- [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)

**Condition**: `cmd/gotato-desktop` compiles as one binary (`CGO_ENABLED=0`) carrying both UI Client and self-spawnable `daemon` mode, and no file the app ships asks the UI toolkit for a web page, so every screen is native UI. The maintainer set on 2026-12-07 that the constraint asks this of the app and not of the toolkit: the binary carries MyGo's own code for a web view, which the app never calls, and on macOS the toolkit opens the system's WebKit library when it starts. In the running window of 2026-12-08 its libraries were mapped, 78 MB of them resident as pages shared with the system and 30 KB the window's own, and the window's only child process was its Daemon.

**How**: `apps/desktop/binary_test.go` builds the app with `CGO_ENABLED=0`, and fails when a file the app ships asks the UI toolkit for a web page (`Tier 0`).

**Status**: ⬜; the check passes on a Mac since 2026-12-07, and it is not yet seen to pass on Linux, where CI runs it, or on Windows. The app builds with `CGO_ENABLED=0` from a Mac for Linux, Windows and a Mac with an Intel processor since 2026-12-08, and none of those builds has run

---

#### R5: A Client reaches the harness through its routes alone

**Want**: Take the same harness to a server.

**Checks**:

- [1. The Client never owns execution](../../../docs/harness/DESIGNS.md#1-the-client-never-owns-execution)

**Condition**: The package `window` imports, of the harness, only `client`, `contract` and `timeline`. Only `cmd/gotato-desktop` and the tests at the module's root wire the rest of the harness in.

**How**: `apps/desktop/boundary_test.go` checks every Go file of the module (`Tier 0`).

**Status**: ✅ 2026-12-01

---

### Measures

---

#### M3: Memory over a long stay

**Want**: Leave the native window open all day.

**Checks**:

- [F2.5: Idle Sessions leave memory](../../../docs/harness/features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)

**How**: Both Desktop Client and Daemon run scripted multi-hour workloads triggering `Set Aside` evictions and daemon lease expirations (`D5.S5`), as `TestMeasureLongStay` of `apps/desktop` plays them: 4 stretches of 10 new conversations of 5 prompts each, and an absence after each stretch, whose length `GOTATO_MEASURE_STAY` gives. The Daemon is the real program, the provider a fake, and the window is drawn offscreen in the test's process.

**Formula**:

```text
M3 = resident memory at the end / resident memory after first conversation opens
     summed across Client + Daemon processes (with lease-drained Daemon exit verified separately)
```

**Last value**: 1.23 on 2026-12-08, over 2 hours and 21 minutes with absences of 35 minutes: 88.3 MB resident after the first conversation (window 59.7, Daemon 28.6) and 108.6 MB at the end (76.5 and 32.1). The window grew by 8.6, 4.3, 3.7 and 0.2 MB over the 4 stretches and the Daemon by 1.5, 0.4, 0.8 and 0.8. The resident memory of neither fell during an absence, so the reading does not show a Session set aside. The Daemon ended by itself 31 seconds after the window closed.

---

#### M5: Frame time while a reply streams

**Want**: Leave the native window open all day.

**Checks**:

- [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
- [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)

**How**: `scripts/desktop-frames.sh` opens the real window on a lit screen and streams a reply from a fake provider into a 1,000-message conversation, and `MYGO_FRAME_STATS` logs each frame (`Tier 0` UI probe, `D5.S7`). It runs with the maintainer's leave, since the window opens on the machine's screen.

**Formula**:

```text
M5 = 95th percentile frame interval (ms) during active streaming
```

**Last value**: 2026-12-08, `scripts/desktop-frames.sh`, the real window on the lit screen of a Mac with an M5 Pro: 8.96 ms at the 95th percentile and 8.33 ms at the median, which is 120 frames a second, over the 1,093 frames of a reply of 4,369 bytes that streamed into a conversation of 1,000 messages, a piece every 10 ms. The work of a frame before it is handed to the screen took 0.3 ms at the median and 0.8 ms at the 95th percentile. Offscreen, `scripts/desktop-measure.sh` read 0.72 ms and 1.6 ms for that work on 2026-12-08, and 0.70 ms and 1.6 ms on 2026-12-07, after the window moved to the toolkit's retained views, where the window before the move cost 0.85 ms and 3.9 ms that day on the same machine. Not yet read: the reply of a real model, whose pieces come unevenly, and Linux and Windows

---

#### M6: Frame time while a long conversation scrolls

**Want**: Leave the native window open all day.

**Checks**:

- [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)

**How**: `scripts/desktop-frames.sh` turns the wheel from the end to the start of a 1,000-message conversation in the real window on a lit screen, and `MYGO_FRAME_STATS` logs each frame (`Tier 0` UI probe, `D5.S7`).

**Formula**:

```text
M6 = 95th percentile frame interval (ms) during 1,000-message scroll
```

**Last value**: 2026-12-08, `scripts/desktop-frames.sh`, the same window and screen: 9.88 ms at the 95th percentile and 8.00 ms at the median over the 2,216 frames of a conversation of 1,002 messages scrolled from its end to its start, with a wheel event of 80 points every 8 ms, so a frame came for each event. The work of a frame before it is handed to the screen took 0.2 ms at the median and 1.0 ms at the 95th percentile. Offscreen, `scripts/desktop-measure.sh` read 0.16 ms and 0.30 ms for that work on 2026-12-08, with the outline and the versions of a message built since, and 0.12 ms and 0.21 ms on 2026-12-07, where the window before its move to the toolkit's retained views cost 3.3 ms and 6.3 ms that day on the same machine. Not yet read: Linux and Windows

---

### Comparisons

---

#### C1: Memory against desktop agent apps

How much resident memory Gotato Desktop (UI Client + Daemon) uses beside desktop agent apps (`D5.S1`, `D5.S2`).

**Want**: Leave the native window open all day.

**Checks**:

- [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
- [6. Memory follows idle time and leases, not manual cleanup](../../../docs/harness/DESIGNS.md#6-memory-follows-idle-time-and-leases-not-manual-cleanup)

**Against**: the 4 desktop apps of [C1: Memory against desktop agent apps](#c1-memory-against-desktop-agent-apps). Claude stands for a general desktop assistant, and the other three for agents built around code.

**How**: Measured in 2 states: a new empty conversation · a long conversation left idle (`I2: A baseline of the four desktop apps`).

**Formula**:

```text
C1 = RSS(Gotato Client + Daemon) / RSS(app), for each baseline app
```

**Last result**: 2026-12-08, `scripts/desktop-compare.sh apps`, with the window on a lit screen. Gotato Desktop was read in the two states of **How**, on a temporary home, in a build with the toolkit's automation plugin. Claude and Antigravity were read as a working day had left them, in one state, and whether their windows showed was not checked; OpenCode did not run, and no Codex desktop app is on the machine. Footprint is what the system counts for each process (`footprint`), summed; resident memory counts shared pages once for each process.

| App | State | Processes | Footprint | Resident |
|---|---|---|---|---|
| Gotato Desktop, window and Daemon | new, empty conversation | 2 | 96 MB (window 84, Daemon 12) | 167 MB |
| Gotato Desktop, window and Daemon | a conversation of 1,000 messages, idle | 2 | 108 MB (window 91, Daemon 17) | 199 MB |
| Claude | as left | 6 | 1,192 to 1,319 MB over three readings | 1,480 to 1,503 MB |
| Antigravity | as left | 13 | 1,877 MB | 2,254 MB |

By footprint, with Claude at its middle reading, C1 is 0.08 against Claude and 0.05 against Antigravity for the new conversation, and 0.09 and 0.06 for the long one. For some 30 seconds after the long conversation opened the window read 235 MB. It drew the conversation as it arrived, which offscreen allocated 204 MB over 310 frames; since later that day it draws it once, which allocates 2 MB, and its footprint on a screen is not read again. Of the 95 MB a later reading of the window gave, 45 MB are memory the system gives no name, which is taken to be the Go heap, 14 MB drawing surfaces and 13 MB the system's small allocations. OpenCode, new and empty, read 498 MB on 2026-12-01, with the screen locked.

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

**Last result**: 2026-12-08, `scripts/desktop-compare.sh apps`, over 60 seconds with the window on a lit screen, the apps as in [C1: Memory against desktop agent apps](#c1-memory-against-desktop-agent-apps): Gotato Desktop, window and Daemon, 0.03% and 0.12% of one core in two readings with a new conversation, and 0.25% with the conversation of 1,000 messages open and idle, of which 0.23% is the Daemon's. Its look for new Events costs the same in a long conversation as in a new one since later that day: with no window on the screen and a Client that watches the same conversation, the Daemon used 0.03% over 60 seconds, where it used 0.30% before; Claude 3.3% to 3.7%; Antigravity 1.6% to 2.2%. With the higher reading of the new conversation, C2 is 0.04 against Claude and 0.08 against Antigravity, and 0.08 and 0.15 for the long one. OpenCode read 0.17% on 2026-12-01, with the screen locked.
