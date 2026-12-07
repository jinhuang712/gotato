# Issues

Concrete test, acceptance, and baseline work items for `apps/desktop`. Open design discussions and future ideas live in [TODO.md](TODO.md). The issues of the harness are in [docs/harness/plan/ISSUES.md](../../../docs/harness/plan/ISSUES.md).

---

## Summary

```text
Issues
├── CP3 · Checks of the window
│   ├── ⬜ I4: Offscreen tests of the conversation window
│   ├── ⬜ I8: Scripts of daily scenarios
│   ├── ⬜ I9: A set of daily failures
│   ├── ⬜ I24: What the move to the toolkit's 1.0 beta left open
│   └── ⬜ I25: A frame while a reply streams costs 7 times what it did before the toolkit move
├── CP4 · Measures of the window
│   ├── ⬜ I2: A baseline of the four desktop apps
│   ├── ⬜ I3: A frame-time probe
│   └── ⬜ I10: A measurement of a long stay
├── CP5 · Conversation
│   ├── ⬜ I11: A first run on screen with a real model
│   ├── ⬜ I18: A link or a path in the conversation cannot be clicked
│   └── ⬜ I22: The window folds the progress when a Run settles
├── CP9 · Sessions and folders
│   └── ⬜ I15: The window keeps every conversation it opened
└── CP12 · The look of the window
    └── ⬜ I13: The prototype pages are behind the window
```

Each checkpoint builds its checks before its features, so 6 issues of `CP3` and `CP4` are the checks and measures themselves, 2 are what the move to the toolkit's new views left open, and the other 5 are what the first cut of the app still owes. (`scripts/check.sh apps/desktop` and CI already enforce formatting, build, vet, `-race` tests, and `golangci-lint` across this module.)

---

## I2: A baseline of the four desktop apps

- status: ⬜ open
- checkpoint: [CP4: Measures of the window](ROADMAP.md#cp4-measures-of-the-window)
- type: test
- why: Comparisons [C1](GOALS.md#c1-memory-against-desktop-agent-apps) and [C2](GOALS.md#c2-idle-cpu-against-desktop-agent-apps) need a repeatable resident-memory and idle-CPU reading for each desktop app.
- found: while the goals were set, 2026-11-29
- touches:
  - [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
- next: `scripts/desktop-compare.sh apps` reads the processes, footprint, resident memory and CPU of the apps that run, and its first reading of 2026-12-01 is in the goals. Three things are open: both states with a visible window (the screen was locked), the reference long conversation each app holds for the second state, and a Codex desktop app, which is not on the machine.

---

## I3: A frame-time probe

- status: ⬜ open
- checkpoint: [CP4: Measures of the window](ROADMAP.md#cp4-measures-of-the-window)
- type: test
- why: Measures [M5](GOALS.md#m5-frame-time-while-a-reply-streams) and [M6](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls) need frame render timings during streaming and 1,000-message scrolling (`Tier 0`).
- found: while the goals were set, 2026-11-29
- touches:
  - [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
  - [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- next: A build with the `e2e` tag links the toolkit's automation plugin, and with `MYGO_FRAME_STATS=all` it logs every frame of the real window while a script drives it; a first run of 2026-12-01 is in [M5](GOALS.md#m5-frame-time-while-a-reply-streams). Owed: the probe as one script that plays the streaming and the scroll pass and reads the 95th percentile, run with the screen unlocked so that frames are shown.

---

## I4: Offscreen tests of the conversation window

- status: ⬜ open
- checkpoint: [CP3: Checks of the window](ROADMAP.md#cp3-checks-of-the-window)
- type: test
- why: Window UI behavior must pass deterministically in CI without launching a screen window (`Tier 0`). Covers: streaming Markdown, cross-paragraph selection/copy, 1,000-message virtualized scroll, floating composer (`ModelSelector`, `ContextRing`, attachments), and IME safety.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
- next: On 2026-12-07 the window has 103 offscreen tests and draws 50 pictures. They cover a reply as it arrives and settles, composed input that sends nothing, several lines, a message queued during a Run, Stop, the focus and the keys of the composer's controls, the menus, the find, the place a conversation keeps, the motion of a fold, the progress of a Run and the frames of an idle window. Owed: a selection made with the pointer and copied, of which only the function that joins its text is tested; a conversation of 1,000 messages as a test, which is a measure alone; and attachments, which are not built.

---

## I8: Scripts of daily scenarios

- status: ⬜ open
- checkpoint: [CP3: Checks of the window](ROADMAP.md#cp3-checks-of-the-window)
- type: test
- why: End-to-end daily verification (`Tier 0` fake-model & offscreen UI scenarios + `Tier 2` targeted runs) must exercise the full Client–Daemon lifecycle before v0.1 release.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
  - [F2: Sessions and Workspaces](../features/F2-sessions-and-workspaces.md)
- next: Two scripts exist since 2026-11-30: one task from the window to the files and back, across a closed window and a restarted Daemon, with a fake model (`e2e_test.go`), and two tasks with a real model (`live_test.go`). The list that follows was written on 2026-11-29 for a developer's day, and none of what the acceptance of O6 names since 2026-12-03 is scripted: a first start with no key set, an image and a document handed over, and work that is not code. Cover: UI Client Detach/Reattach via SSE `after_seq`; zero-downtime `NotWriter`/Safe-Point local Daemon upgrade; 30-min/cold-cache `Set Aside` and Daemon lease exit; multi-agent `spawn_agent` + `Notice` wakeup + right Overview sidebar updates; the Agent's `Progress` shown as it reported it; and switching between concurrent conversations. The maintainer confirms that these scenarios make up a day of work, which is the acceptance of [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work).

---

## I9: A set of daily failures

- status: ⬜ open
- checkpoint: [CP3: Checks of the window](ROADMAP.md#cp3-checks-of-the-window)
- type: test
- why: Every regression or failure mode met during daily dogfooding (bad edits, truncated commands, hung background jobs, stale progress, upgrade races) becomes a permanent regression case in `/eval/` and `Tier 0` suites.
- found: in the first plan, 2026-11-29
- touches:
  - [F3: Tools](../../../docs/harness/features/F3-tools.md)

---

## I10: A measurement of a long stay

- status: ⬜ open
- checkpoint: [CP4: Measures of the window](ROADMAP.md#cp4-measures-of-the-window)
- type: test
- why: Measure [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay), idle CPU, automatic `Set Aside` after 30-min / cold prompt caches, and clean lease-based Daemon exit over a multi-hour scripted run.
- found: in the first plan, 2026-11-29
- touches:
  - [F2.5: Idle Sessions leave memory](../../../docs/harness/features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- next: Pick scripted stay length and simulated idle gaps.

---

## I11: A first run on screen with a real model

- status: ⬜ open
- checkpoint: [CP5: Conversation](ROADMAP.md#cp5-conversation)
- type: test
- why: The app was built with no API key on the machine and with no window on screen, and its checks use a fake model and an offscreen window. On 2026-11-30 the maintainer opened the app with a real model: a reply streamed and a `bash` call ran. On 2026-12-01 a build with the toolkit's automation plugin was driven on the machine's screen with `claude-haiku-5-5`: two tasks that wrote files and ran a command, every Settings page, the context ring and the Context view, and a hard kill of the Daemon in the middle of a command, after which the window brought a Daemon back in 9 seconds and showed the call as interrupted. The screen was locked during that run, so nothing was displayed. What a person sees on a lit screen (motion, the frame interval), the light theme (its switch was pressed, and a later picture of the window was still dark), the system's menus and context menus, a real input method, and the folder and save dialogs are still unproven.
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

## I24: What the move to the toolkit's 1.0 beta left open

- status: ⬜ open
- checkpoint: [CP3: Checks of the window](ROADMAP.md#cp3-checks-of-the-window)
- type: bug
- why: On 2026-12-07 the window moved to MyGo `v1.0.0-beta.2`, whose views are made once and follow what changes; nothing of 0.10's views, which ran at every frame, is left in it. The offscreen tests, the toolkit's own check of views and the live smoke test pass, and 50 offscreen pictures were drawn before and after. Three differences are left, and each is the toolkit's, with nothing the window can set: code within a line of text has a square ground as high as the line, where it had a rounded one; a table measures a cell that holds code as plain text, so a header such as "Iterative (`fibIter`)" wraps where it fitted; and in a menu the line between two groups stops 4 points from the panel's edges, where it stopped 12 points from them, and the rows of a context menu stand 2 points closer, since the toolkit lets a menu button style its panel and its rows, and a context menu its panel alone. A tab in a code block is now 4 columns wide, where it was 3.4, which is right. The toolkit is a beta and may change before 1.0, and nothing of the moved window was seen on a screen.
- found: while the window was moved, 2026-12-07
- touches:
  - [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
  - [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
  - [I11: A first run on screen with a real model](#i11-a-first-run-on-screen-with-a-real-model)
- next: The three were asked of the toolkit on 2026-12-07 and put right on its main branch the same day, and the window builds nothing of its own for them. No release holds them yet: `v1.0.0-beta.3` was cut less than an hour before. Take the first release that holds them, give a context menu its rows and every menu its separators through the two calls it adds (`Menu.ItemStyle`, `Menu.SeparatorStyle`), and draw the 50 pictures again. Then move to 1.0 once it is published, and see the window on a lit screen with [I11: A first run on screen with a real model](#i11-a-first-run-on-screen-with-a-real-model).

---

## I25: A frame while a reply streams costs 7 times what it did before the toolkit move

- status: ⬜ open
- checkpoint: [CP3: Checks of the window](ROADMAP.md#cp3-checks-of-the-window)
- type: perf
- why: On 2026-12-07 `scripts/desktop-measure.sh` was run for the first time since the window moved to the toolkit's retained views, and the window before the move was measured the same day on the same machine, offscreen, 3 runs each. The table shows what one frame of a 1,000-message conversation costs on the CPU.

  | Frame | Before, median | After, median | Before, 95th percentile | After, 95th percentile |
  |---|---|---|---|---|
  | while a reply streams | 0.85 ms | 6.3 ms | 3.9 ms | 19.6 ms |
  | while the conversation scrolls | 3.3 ms | 0.17 ms | 6.3 ms | 0.25 ms |

  A CPU profile of the streaming measure puts two thirds of its time in the list as it follows its end: at each frame it lays out its last rows, and their text is shaped again for its widest and its narrowest width. Turning off the list's glide to its end changed nothing. Not yet verified: which element asks for those widths, whether the cost is the window's layout or the toolkit's, and what a frame costs on a screen.
- found: when the measures were taken again, 2026-12-07
- touches:
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams)
  - [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
  - [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- next: Find, with the profile, what makes the list measure the widths of its text at each frame. Put it right in the window, or ask the toolkit with a test that shows it, and take the measure again.
