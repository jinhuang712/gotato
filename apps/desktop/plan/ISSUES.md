# Issues

Concrete test, acceptance, and baseline work items for `apps/desktop`. Open design discussions and future ideas live in [TODO.md](TODO.md). The issues of the harness are in [docs/harness/plan/ISSUES.md](../../../docs/harness/plan/ISSUES.md).

---

## Summary

```text
Issues
├── CP2 · Documents that serve the goal
│   └── ⬜ I8: Scripts of daily scenarios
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

Of the 12 issues, 4 are checks and measures (`I2`, `I3`, `I10` and `I11`), 1 is the list a day of work is judged by (`I8`), and the other 7 are what the first cut of the app still owes. A gap that a feature names has an issue here, so no unfinished work lives in a feature's line alone. (`scripts/check.sh apps/desktop` and CI already enforce formatting, build, vet, `-race` tests, and `golangci-lint` across this module.)

---

## I2: A baseline of the four desktop apps

- status: ⬜ open
- checkpoint: [CP4: The window on a lit screen](ROADMAP.md#cp4-the-window-on-a-lit-screen)
- type: test
- why: Comparisons [C1](GOALS.md#c1-memory-against-desktop-agent-apps) and [C2](GOALS.md#c2-idle-cpu-against-desktop-agent-apps) need a repeatable resident-memory and idle-CPU reading for each desktop app.
- found: while the goals were set, 2026-11-29
- touches:
  - [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
- next: `scripts/desktop-compare.sh apps` reads the processes, footprint, resident memory and CPU of the apps that run, and its first reading of 2026-12-01 is in the goals. Four things are open: both states with a visible window (the screen was locked), the reference long conversation each app holds for the second state, a Codex desktop app, which is not on the machine, and how much of the window's memory the system's WebKit library takes on macOS, which the toolkit opens when it starts.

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
- next: Two scripts exist since 2026-11-30: one task from the window to the files and back, across a closed window and a restarted Daemon, with a fake model (`e2e_test.go`), and two tasks with a real model (`live_test.go`). The list below was written on 2026-12-08 by what the maintainer set that day: it holds the great majority of the everyday work of a developer and of a person who is not one, as kinds of work with no figure, and a failure is no scenario of work. None of it but the two scripts is scripted. The maintainer confirms that the scenarios make up a day of work, which is the acceptance of [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work), and this issue closes with that confirmation.
  - A developer's work (7): a codebase read and explained; a bug found and fixed; an issue read and the code changed by it; a feature across several files, with its branch, its commit and its pull request; a long command followed to its end; several tasks side by side, a conversation each; and a change reviewed.
  - Work of any kind (8): a folder sorted; a PDF or an office file handed over, read and changed; an image handed over; a report written from materials; a script written and run on a table; a thing looked up on the web; plain conversation and work on a text, such as a question, a rewrite or a translation; and a plan first, then the work.
  - The course of a day (10): a first start with no key set; a Run steered, interrupted and stopped; an earlier message gone back to; what the Agent changed taken back; the model or the effort changed; a rule stated once and followed after; a skill installed; a window closed and opened again during a Run; a conversation past a compaction; and a conversation found again the next day.
  - Joined once built (3), so the release of 0.1 does not wait for them, as the maintainer set on 2026-12-08: tasks handed to sub-agents; an extension developed, which the maintainer named a plugin; and a watch that polls on a timer.
  - Left out: a failure, which the goals of the harness and of the runtime hold; work on outside systems such as mail and a calendar, until MCP servers are built; and the two items of the list of 2026-11-29 that no person sets out to do, the zero-downtime upgrade and `Set Aside`, whose place is open.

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
