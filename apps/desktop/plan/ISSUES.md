# Issues

Concrete test, acceptance, and baseline work items for `apps/desktop`. Open design discussions and future ideas live in [TODO.md](TODO.md). The issues of the harness are in [docs/harness/plan/ISSUES.md](../../../docs/harness/plan/ISSUES.md).

---

## Summary

```text
Issues
├── CP2 · Documents that serve the goal
│   └── ⬜ I8: Scripts of daily scenarios
├── CP3 · Checks and measures of the window
│   └── ⬜ I26: The binary carries the toolkit's code for a web view
├── CP4 · The window on a lit screen
│   ├── ⬜ I2: A baseline of the four desktop apps
│   ├── ⬜ I3: A frame-time probe
│   └── ⬜ I11: A first run on screen with a real model
├── CP5 · Conversation
│   ├── ⬜ I18: A link or a path in the conversation cannot be clicked
│   ├── ⬜ I22: The window folds the progress when a Run settles
│   └── ⬜ I27: What selection and long conversations still owe
├── CP8 · Tool calls, progress, and control of a Run
│   └── ⬜ I28: What tool calls and the queue still owe
├── CP9 · Sessions and folders
│   ├── ⬜ I10: A measurement of a long stay
│   └── ⬜ I15: The window keeps every conversation it opened
├── CP10 · Inspection
│   └── ⬜ I29: What inspection still owes
└── CP12 · The look of the window
    └── ⬜ I13: The prototype pages are behind the window
```

Of the 13 issues, 4 are checks and measures (`I2`, `I3`, `I10` and `I11`), 1 is the list a day of work is judged by (`I8`), 1 waits for a choice of the maintainer (`I26`), and the other 7 are what the first cut of the app still owes. A gap that a feature names has an issue here, so no unfinished work lives in a feature's line alone. (`scripts/check.sh apps/desktop` and CI already enforce formatting, build, vet, `-race` tests, and `golangci-lint` across this module.)

---

## I2: A baseline of the four desktop apps

- status: ⬜ open
- checkpoint: [CP4: The window on a lit screen](ROADMAP.md#cp4-the-window-on-a-lit-screen)
- type: test
- why: Comparisons [C1](GOALS.md#c1-memory-against-desktop-agent-apps) and [C2](GOALS.md#c2-idle-cpu-against-desktop-agent-apps) need a repeatable resident-memory and idle-CPU reading for each desktop app.
- found: while the goals were set, 2026-11-29
- touches:
  - [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
- next: `scripts/desktop-compare.sh apps` reads the processes, footprint, resident memory and CPU of the apps that run, and its first reading of 2026-12-01 is in the goals. Three things are open: both states with a visible window (the screen was locked), the reference long conversation each app holds for the second state, and a Codex desktop app, which is not on the machine.

---

## I3: A frame-time probe

- status: ⬜ open
- checkpoint: [CP4: The window on a lit screen](ROADMAP.md#cp4-the-window-on-a-lit-screen)
- type: test
- why: Measures [M5](GOALS.md#m5-frame-time-while-a-reply-streams) and [M6](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls) need frame render timings during streaming and 1,000-message scrolling (`Tier 0`).
- found: while the goals were set, 2026-11-29
- touches:
  - [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
  - [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- next: A build with the `e2e` tag links the toolkit's automation plugin, and with `MYGO_FRAME_STATS=all` it logs every frame of the real window while a script drives it; a first run of 2026-12-01 is in [M5](GOALS.md#m5-frame-time-while-a-reply-streams). Owed: the probe as one script that plays the streaming and the scroll pass and reads the 95th percentile, run with the screen unlocked so that frames are shown.

---

## I8: Scripts of daily scenarios

- status: ⬜ open
- checkpoint: [CP2: Documents that serve the goal](ROADMAP.md#cp2-documents-that-serve-the-goal), for the list; each script is written in the checkpoint whose area it checks
- type: test
- why: End-to-end daily verification (`Tier 0` fake-model & offscreen UI scenarios + `Tier 2` targeted runs) must exercise the full Client–Daemon lifecycle before v0.1 release.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
  - [F2: Sessions and Workspaces](../features/F2-sessions-and-workspaces.md)
- next: Two scripts exist since 2026-11-30: one task from the window to the files and back, across a closed window and a restarted Daemon, with a fake model (`e2e_test.go`), and two tasks with a real model (`live_test.go`). The list that follows was written on 2026-11-29 for a developer's day, and none of what the acceptance of O6 names since 2026-12-03 is scripted: a first start with no key set, an image and a document handed over, and work that is not code. Cover: UI Client Detach/Reattach via SSE `after_seq`; zero-downtime `NotWriter`/Safe-Point local Daemon upgrade; 30-min/cold-cache `Set Aside` and Daemon lease exit; multi-agent `spawn_agent` + `Notice` wakeup + right Overview sidebar updates; the Agent's `Progress` shown as it reported it; and switching between concurrent conversations. The maintainer confirms that these scenarios make up a day of work, which is the acceptance of [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work), and this issue closes with that confirmation.

---

## I10: A measurement of a long stay

- status: ⬜ open
- checkpoint: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders)
- type: test
- why: Measure [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay), idle CPU, automatic `Set Aside` after 30-min / cold prompt caches, and clean lease-based Daemon exit over a multi-hour scripted run.
- found: in the first plan, 2026-11-29
- touches:
  - [F2.5: Idle Sessions leave memory](../../../docs/harness/features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- next: Pick scripted stay length and simulated idle gaps.

---

## I11: A first run on screen with a real model

- status: ⬜ open
- checkpoint: [CP4: The window on a lit screen](ROADMAP.md#cp4-the-window-on-a-lit-screen)
- type: test
- why: The app was built with no API key on the machine and with no window on screen, and its checks use a fake model and an offscreen window. On 2026-11-30 the maintainer opened the app with a real model: a reply streamed and a `bash` call ran. On 2026-12-01 a build with the toolkit's automation plugin was driven on the machine's screen with `claude-haiku-5-5`: two tasks that wrote files and ran a command, every Settings page, the context ring and the Context view, and a hard kill of the Daemon in the middle of a command, after which the window brought a Daemon back in 9 seconds and showed the call as interrupted. The screen was locked during that run, so nothing was displayed. What a person sees on a lit screen (motion, the frame interval), the light theme (its switch was pressed, and a later picture of the window was still dark), the system's menus and context menus, a real input method, and the folder and save dialogs are still unproven. On 2026-12-07 the window moved to the retained views of the toolkit's 1.0 beta, and nothing of the moved window has been seen on a screen.
- found: while the first cut was built, 2026-11-30
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
- next: With the screen unlocked, try the menus, an input method and the two dialogs, and watch a reply stream. Each thing that breaks becomes an issue here.

---

## I13: The prototype pages are behind the window

- status: ⬜ open
- checkpoint: [CP12: The look of the window](ROADMAP.md#cp12-the-look-of-the-window)
- type: task
- why: The window was polished on 2026-11-30 and [specs/UIUX.md](../specs/UIUX.md) follows it, but the pages of [prototype/](../prototype/README.md) still draw tool calls as cards with a status dot, a Daemon badge in the sidebar, model IDs in the selector and the `Activity` code in the progress header.
- found: while the window was polished, 2026-11-30
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
- next: Redraw the pages from the window, or state in the prototype's README that the window and the spec are ahead of them.

---

## I15: The window keeps every conversation it opened

- status: ⬜ open
- checkpoint: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders)
- type: perf
- why: Each conversation the window opened stays in its memory with its whole history and its open watch until the window closes. A new window with one short conversation reads 68 MB; a window of an older build, open for 5 hours of use, read 122 MB. How much of the difference the kept conversations make is not measured.
- found: while the window's memory was read, 2026-12-01
- touches:
  - [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay)
- next: Let a conversation go when it is neither shown nor running, and read the window's memory before and after opening 50 conversations.

---

## I18: A link or a path in the conversation cannot be clicked

- status: ⬜ open
- checkpoint: [CP5: Conversation](ROADMAP.md#cp5-conversation)
- type: task
- why: A URL in a reply is drawn as a link and a click on it does nothing: the toolkit's Markdown hands a clicked link to a function the window does not set. A path the Agent names, in a reply or on a tool's line, is plain text.
- found: in the review of 2026-12-01
- touches:
  - [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
  - [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
- next: Open a URL in the browser on a click. For a path, settle what a click does (open the file, show it in the Finder, or show its change) and how a path in running text is told from other words; a path on a tool's line is known already.

---

## I22: The window folds the progress when a Run settles

- status: ⬜ open
- checkpoint: [CP5: Conversation](ROADMAP.md#cp5-conversation)
- type: task
- why: On 2026-12-02 the maintainer settled that clearing the task list is the Agent's own job, and that code promises nothing about it. The window unfolds the progress while a Run goes and folds it to one line once the Run settles, so code takes the list away.
- found: when the maintainer settled the question, 2026-12-02
- touches:
  - [F1.7: Live progress](../features/F1-conversation.md#f17-live-progress)
- next: Keep the progress unfolded after a Run settles, unless the person folds it; then see whether the instruction tells the Agent to clear its list once the work is done.

---

## I26: The binary carries the toolkit's code for a web view

- status: ⬜ open, waits for the maintainer's choice
- checkpoint: [CP3: Checks and measures of the window](ROADMAP.md#cp3-checks-and-measures-of-the-window)
- type: task
- why: [R1: One binary with no cgo and no webview](GOALS.md#r1-one-binary-with-no-cgo-and-no-webview) asks for a binary with no webview. Since 2026-12-07 `apps/desktop/binary_test.go` holds what the app's own source shows: the app builds with `CGO_ENABLED=0`, and no file it ships asks the UI toolkit for a web page, as its one window sets `Content`. The binary carries the toolkit's code for a web view all the same, because the toolkit's window type links it in. The readings are of 2026-12-07, with MyGo `v1.0.0-beta.4`.
  - A build for macOS holds the name `WKWebView`, one for Linux `WebKitGTK`, and one for Windows `WebView2`.
  - On macOS the toolkit opens the system's WebKit framework when it starts, whether a page is shown or not; this was read in its source and not in a running app.
  - The toolkit's guide says an app whose windows all show native UI needs no WebKitGTK on Linux and no WebView2 Runtime on Windows, and its build tag `mygo_nowebview` leaves the code out of a build for Windows alone.
- found: when the check of the binary was written, 2026-12-07
- touches:
  - [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
- next: The maintainer decides what R1 asks. If it asks that the app opens no web page, the test holds it, R1's condition says so and this issue closes. If it asks that the binary carries no code for one, macOS and Linux need a change in the toolkit, and the build for Windows takes the tag.

---

## I27: What selection and long conversations still owe

- status: ⬜ open
- checkpoint: [CP5: Conversation](ROADMAP.md#cp5-conversation)
- type: task
- why: The first cut of the conversation leaves 3 gaps, which the offscreen tests and the features named and no issue held.
  - A selection made with the pointer and copied is tested only through the function that joins its text.
  - A selection cannot run across messages.
  - A conversation of 1,000 messages has a measure and no test.
- found: when the tests of the window were counted, 2026-12-07
- touches:
  - [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy)
  - [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- next: Write the test of a selection made with the pointer first, and then see what of a selection across messages the toolkit's list allows.

---

## I28: What tool calls and the queue still owe

- status: ⬜ open
- checkpoint: [CP8: Tool calls, progress, and control of a Run](ROADMAP.md#cp8-tool-calls-progress-and-control-of-a-run)
- type: task
- why: The first cut leaves 3 gaps, which the features named and no issue held.
  - A tool's result cut into pages shows its first page only.
  - The line of a command that changed files was checked by unit tests of its text, and never drawn in an offscreen frame with a command's changes.
  - A queued message cannot be edited or taken back: no public call of Gotato Runtime takes a queued message back, and the runtime holds no issue for one.
- found: while the roadmap was ordered by the harness's MVP, 2026-12-07
- touches:
  - [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
  - [F1.6.4: FollowUp (Queue)](../features/F1-conversation.md#f164-followup-queue)
- next: Show the later pages of a result on demand, and draw the line of a command with its changes in an offscreen frame. For the queue, the maintainer decides whether the runtime gets a call that takes a queued message back; until then a line of the queue has no control.

---

## I29: What inspection still owes

- status: ⬜ open
- checkpoint: [CP10: Inspection](ROADMAP.md#cp10-inspection)
- type: task
- why: The first cut of inspection leaves 4 gaps, which the features named and no issue held.
  - A command that changed more than 100 files lists 100 of them under Changed files and says nothing of the rest, which its line in the conversation counts.
  - No view shows the messages the model is sent.
  - A compaction shows its tokens before and after, and not what it kept.
  - The usage of a compaction's own request is not counted.
- found: while the roadmap was ordered by the harness's MVP, 2026-12-07
- touches:
  - [F5.1: What a request holds](../features/F5-inspection.md#f51-what-a-request-holds)
  - [F5.2: Compactions](../features/F5-inspection.md#f52-compactions)
  - [F5.3: Usage and cost](../features/F5-inspection.md#f53-usage-and-cost)
  - [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress)
- next: Count a compaction's own usage first, since the total it leaves out is shown as money.
