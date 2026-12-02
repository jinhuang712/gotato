# Issues

Concrete test, acceptance, and baseline work items for `apps/desktop`. Open design discussions and future ideas live in [TODO.md](TODO.md).

---

## Summary

```text
Issues
├── CP2.1 · Acceptance for the window
│   ├── ⬜ I2: A baseline of the four desktop apps
│   ├── ⬜ I3: A frame-time probe
│   └── ⬜ I4: Offscreen tests of the conversation window
├── CP3.1 · Acceptance for the harness & /eval/
│   ├── ⬜ I5: The task set and root /eval/ pipeline
│   ├── ⬜ I6: A baseline of the five agent CLIs
│   └── ⬜ I7: Tests of the tools, RCU registry, crash recording, and headless command
└── CP4.1 · Acceptance for daily use
    ├── ⬜ I8: Scripts of daily scenarios
    ├── ⬜ I9: A set of daily failures
    ├── ⬜ I10: A measurement of a long stay
    ├── ⬜ I11: A first run on screen with a real model
    ├── ⬜ I13: The prototype pages are behind the window
    ├── ⬜ I14: An idle window builds its whole view at each blink of the caret
    ├── ⬜ I15: The window keeps every conversation it opened
    ├── ⬜ I16: A model sometimes writes the list of an edit as broken text
    ├── ⬜ I17: A file a shell command changed is not shown as changed
    ├── ⬜ I18: A link or a path in the conversation cannot be clicked
    ├── ⬜ I19: The harness does not build for Windows, and nothing has run on Linux
    ├── ⬜ I20: Set Aside may need no warm-Session lease
    ├── ⬜ I22: The window folds the progress when a Run settles
    ├── ⬜ I23: A message sent between two Runs starts a Run of its own
    └── ⬜ I24: A long shell output reaches the model without its end
```

Each checkpoint builds its checks before its features, so the first 9 issues are the acceptance checks themselves, and the last 12 are what the first cut of the app still owes. (`scripts/check.sh apps/desktop` and CI already enforce formatting, build, vet, `-race` tests, and `golangci-lint` across this module.)

---

## I2: A baseline of the four desktop apps

- status: ⬜ open
- checkpoint: [CP2.1](ROADMAP.md#cp21-acceptance-for-the-window)
- type: test
- why: Comparisons [C1](GOALS.md#c1-memory-against-desktop-agent-apps) and [C2](GOALS.md#c2-idle-cpu-against-desktop-agent-apps) need a repeatable resident-memory and idle-CPU reading for each desktop app.
- found: while the goals were set, 2026-11-29
- touches:
  - [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
- next: `scripts/desktop-compare.sh apps` reads the processes, footprint, resident memory and CPU of the apps that run, and its first reading of 2026-12-01 is in the goals. Three things are open: both states with a visible window (the screen was locked), the reference long conversation each app holds for the second state, and a Codex desktop app, which is not on the machine.

---

## I3: A frame-time probe

- status: ⬜ open
- checkpoint: [CP2.1](ROADMAP.md#cp21-acceptance-for-the-window)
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
- checkpoint: [CP2.1](ROADMAP.md#cp21-acceptance-for-the-window)
- type: test
- why: Window UI behavior must pass deterministically in CI without launching a screen window (`Tier 0`). Covers: streaming Markdown, cross-paragraph selection/copy, 1,000-message virtualized scroll, floating composer (`ModelSelector`, `ContextRing`, attachments), and IME safety.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
- next: PoC has 3 composer offscreen tests; extend offscreen tests for streaming at length, text selection, `ui.List` follow/scroll-pause, inline composer controls, and live `ProgressView`.

---

## I5: The task set and root /eval/ pipeline

- status: ⬜ open
- checkpoint: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness)
- type: test
- why: Evaluating Gotato Runtime, `apps/desktop`, and baseline CLIs cleanly across the 6 dimensions and 40 metrics in [GOALS.md](GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers) requires building the independent `/eval/` Go module first ([007](decisions/007-tiered-evaluation-pipeline-at-repo-root.md)).
- found: while goals and evaluation framework were set, 2026-11-29
- touches:
  - [F3: Tools](../features/F3-tools.md)
  - [GOALS.md](GOALS.md)
- next: Settle the initial task list in [Which tasks the task set holds](TODO.md#p2discussion-which-tasks-the-task-set-holds), scaffold `/eval/` (`tasks`, `--extra-tasks`, `pricing.yaml`, `metrics/`, `judge/`, `--variant` + `gotato-eval diff`, `--max-cost` cap), and hook Tier 0 / Tier 1 / Tier 2 / Tier 3 runners.

---

## I6: A baseline of the five agent CLIs

- status: ⬜ open
- checkpoint: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness)
- type: test
- why: Comparison [C3](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis) and effectiveness/cost baselines need `claude --print`, `codex exec`, `agy`, `opencode run`, and `pi --print` adapters inside `/eval/` running on the same task set under `Tier 3`.
- found: while the goals were set, 2026-11-29
- touches:
  - [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- next: `scripts/desktop-compare.sh cli` runs one small task through the headless mode of all 5 (agy's is `agy --print`), and its first reading of 2026-12-01 is in [C3](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis); opencode could not run, because its key had expired. Owed: the adapters inside `/eval/` and the Tier 3 set.

---

## I7: Tests of the tools, RCU registry, crash recording, and headless command

- status: ⬜ open
- checkpoint: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness)
- type: test
- why: Every core harness capability needs `$0` `Tier 0` unit/integration tests before feature code ships: minimal 4 env tools (`read`, `write`, `edit`, `bash` foreground/background), protocol tools (`update_session`, `load_skill`, `spawn_agent`, `send_message`, `read_agent`), RCU `CatalogSnapshot` diff/swap & retired MCP connection draining, Shared MCP Pool reuse (`R4`), and `SIGKILL` faithful interrupted `ToolResult` recovery.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F3: Tools](../features/F3-tools.md)
  - [F4: Configuration](../features/F4-configuration.md)
  - [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

---

## I8: Scripts of daily scenarios

- status: ⬜ open
- checkpoint: [CP4.1](ROADMAP.md#cp41-acceptance-for-daily-use)
- type: test
- why: End-to-end daily verification (`Tier 0` fake-model & offscreen UI scenarios + `Tier 2` targeted runs) must exercise the full Client–Daemon lifecycle before v0.1 release.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
  - [F2: Sessions and Workspaces](../features/F2-sessions-and-workspaces.md)
- next: Cover: UI Client Detach/Reattach via SSE `after_seq`; zero-downtime `NotWriter`/Safe-Point local Daemon upgrade; 30-min/cold-cache `Set Aside` and Daemon lease exit; multi-agent `spawn_agent` + `Notice` wakeup + right Overview sidebar updates; the Agent's `Progress` shown as it reported it; and switching between concurrent conversations. The maintainer confirms that these scenarios make up a day of work, which is the acceptance of [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work).

---

## I9: A set of daily failures

- status: ⬜ open
- checkpoint: [CP4.1](ROADMAP.md#cp41-acceptance-for-daily-use)
- type: test
- why: Every regression or failure mode met during daily dogfooding (bad edits, truncated commands, hung background jobs, stale progress, upgrade races) becomes a permanent regression case in `/eval/` and `Tier 0` suites.
- found: in the first plan, 2026-11-29
- touches:
  - [F3: Tools](../features/F3-tools.md)

---

## I10: A measurement of a long stay

- status: ⬜ open
- checkpoint: [CP4.1](ROADMAP.md#cp41-acceptance-for-daily-use)
- type: test
- why: Measure [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay), idle CPU, automatic `Set Aside` after 30-min / cold prompt caches, and clean lease-based Daemon exit over a multi-hour scripted run.
- found: in the first plan, 2026-11-29
- touches:
  - [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- next: Pick scripted stay length and simulated idle gaps.

---

## I11: A first run on screen with a real model

- status: ⬜ open
- checkpoint: [CP1](ROADMAP.md#cp1-a-proof-of-concept)
- type: test
- why: The app was built with no API key on the machine and with no window on screen, and its checks use a fake model and an offscreen window. On 2026-11-30 the maintainer opened the app with a real model: a reply streamed and a `bash` call ran. On 2026-12-01 a build with the toolkit's automation plugin was driven on the machine's screen with `claude-haiku-5-5`: two tasks that wrote files and ran a command, every Settings page, the context ring and the Context view, and a hard kill of the Daemon in the middle of a command, after which the window brought a Daemon back in 9 seconds and showed the call as interrupted. The screen was locked during that run, so nothing was displayed. What a person sees on a lit screen (motion, the frame interval), the light theme (its switch was pressed, and a later picture of the window was still dark), the system's menus and context menus, a real input method, and the folder and save dialogs are still unproven.
- found: while the first cut was built, 2026-11-30
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
- next: With the screen unlocked, try the menus, an input method and the two dialogs, and watch a reply stream. Each thing that breaks becomes an issue here.

---

## I13: The prototype pages are behind the window

- status: ⬜ open
- checkpoint: [CP4](ROADMAP.md#cp4-the-daily-tool-01)
- type: task
- why: The window was polished on 2026-11-30 and [specs/UIUX.md](../specs/UIUX.md) follows it, but the pages of [prototype/](../prototype/README.md) still draw tool calls as cards with a status dot, a Daemon badge in the sidebar, model IDs in the selector and the `Activity` code in the progress header.
- found: while the window was polished, 2026-11-30
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
- next: Redraw the pages from the window, or state in the prototype's README that the window and the spec are ahead of them.

---

## I14: An idle window builds its whole view at each blink of the caret

- status: ⬜ open
- checkpoint: [CP2.1](ROADMAP.md#cp21-acceptance-for-the-window)
- type: perf
- why: With the composer focused and nothing going on, the window draws 19 frames in 10 seconds, one for each blink of the caret, and each builds the whole view. The toolkit's text area asks for its next blink through the view's timer, which ends in a build, so the window cannot change it; the blinking stops 30 seconds after the last key. Without the keyboard the window draws nothing. A waiting Run draws 129 frames in 10 seconds since 2026-12-01 (614 before): its pulse repaints 10 times a second without a build, and it builds once a second for its clock. A build of a 1,000-message conversation costs a few milliseconds offscreen, so the cost is small, but an idle window should cost nothing.
- found: by `scripts/desktop-measure.sh`, 2026-11-30
- touches:
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams)
- next: Ask the toolkit to blink the caret by a repaint alone, and measure the idle CPU of the visible window against [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps).

---

## I15: The window keeps every conversation it opened

- status: ⬜ open
- checkpoint: [CP4.1](ROADMAP.md#cp41-acceptance-for-daily-use)
- type: perf
- why: Each conversation the window opened stays in its memory with its whole history and its open watch until the window closes. A new window with one short conversation reads 68 MB; a window of an older build, open for 5 hours of use, read 122 MB. How much of the difference the kept conversations make is not measured.
- found: while the window's memory was read, 2026-12-01
- touches:
  - [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay)
- next: Let a conversation go when it is neither shown nor running, and read the window's memory before and after opening 50 conversations.

---

## I16: A model sometimes writes the list of an edit as broken text

- status: ⬜ open
- checkpoint: [CP3.3](ROADMAP.md#cp33-tools--shared-sandbox)
- type: bug
- why: On a task that fixes three bugs, `claude-haiku-5-5` sent `edit` three calls at once whose `edits` was a text that began like a list and broke off, in 1 run of 3; the runtime refused each for its shape, and the model sent them again a request later. Since 2026-12-01 `edit` also takes one replacement as two strings, which the model then used in 4 runs of 6, and the broken list still came in 1 of those 6.
- found: by a comparison run with a real model, 2026-12-01
- touches:
  - [F3.2: Write and edit a file](../features/F3-tools.md#f32-write-and-edit-a-file)
- next: Count the refused calls over the task set once [I5](#i5-the-task-set-and-root-eval-pipeline) exists (`D4.B1`), and decide whether the list stays in the tool at all.

---

## I17: A file a shell command changed is not shown as changed

- status: ⬜ open
- checkpoint: [CP4.4](ROADMAP.md#cp44-inspection)
- type: bug
- why: The window learns that a file changed from the result of a `write` or an `edit` alone. A file that a `bash` command wrote, moved or deleted (a formatter, a script, `sed -i`, `mv`, `git checkout`) appears nowhere: not on the tool's line, not under Changed files in the Overview, not in the line counts. The person then sees a list of changes that is shorter than what happened, which [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent) rules out.
- found: in the review of 2026-12-01
- touches:
  - [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
  - [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress)
- next: Decide how the sandbox learns what a command changed (the state of the Workspace before and after the command, or of the files Git tracks), report it as facts of the `bash` result, and show it where a `write` shows.

---

## I18: A link or a path in the conversation cannot be clicked

- status: ⬜ open
- checkpoint: [CP2.2](ROADMAP.md#cp22-conversation-shell)
- type: task
- why: A URL in a reply is drawn as a link and a click on it does nothing: the toolkit's Markdown hands a clicked link to a function the window does not set. A path the Agent names, in a reply or on a tool's line, is plain text.
- found: in the review of 2026-12-01
- touches:
  - [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
  - [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
- next: Open a URL in the browser on a click. For a path, settle what a click does (open the file, show it in the Finder, or show its change) and how a path in running text is told from other words; a path on a tool's line is known already.

---

## I19: The harness does not build for Windows, and nothing has run on Linux

- status: ⬜ open
- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- type: task
- why: The front page says "one language, one binary, every OS". On 2026-12-01 a build with no cgo for Linux succeeded in every module, and one for Windows failed in `harness` and so in `apps/desktop`: the shell tool starts its command in a process group of its own (`Setpgid`), which Windows does not have. The model layer and the runtime build for both. Nothing has been run on Linux or on Windows, the window least of all: every test and every reading so far is from macOS.
- found: while the front page was rewritten on 2026-12-01, by `GOOS=linux` and `GOOS=windows` builds of each module
- touches:
  - [F3.4: Shell](../features/F3-tools.md#f34-shell)
- next: Give the shell tool a way to end a command and its children on Windows, and add a build for Linux and Windows to CI; then run the headless command on Linux, which is also the first step of the harness in the cloud.

---

## I20: Set Aside may need no warm-Session lease

- status: ⬜ open
- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- type: test
- why: Set Aside waits for a cold provider cache and 30 idle minutes, and a warm Session holds a lease that keeps the Daemon alive. The provider's cache follows the request's prefix, which Gotato builds again from the Record, so a Session held in memory may keep nothing warm.
- found: in the review of 2026-11-30
- touches:
  - [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- next: Write a test that reloads a Session from disk and compares its prefix hash. If the hash holds, one idle timer is enough and the warm-Session lease can go.

---

## I22: The window folds the progress when a Run settles

- status: ⬜ open
- checkpoint: [CP4.3](ROADMAP.md#cp43-tool-calls-progress-and-control-of-a-run)
- type: task
- why: On 2026-12-02 the maintainer settled that clearing the task list is the Agent's own job, and that code promises nothing about it. The window unfolds the progress while a Run goes and folds it to one line once the Run settles, so code takes the list away.
- found: when the maintainer settled the question, 2026-12-02
- touches:
  - [F1.7: Live progress](../features/F1-conversation.md#f17-live-progress)
- next: Keep the progress unfolded after a Run settles, unless the person folds it; then see whether the instruction tells the Agent to clear its list once the work is done.

---

## I23: A message sent between two Runs starts a Run of its own

- status: ⬜ open
- checkpoint: [CP4.3](ROADMAP.md#cp43-tool-calls-progress-and-control-of-a-run)
- type: bug
- why: When a Run fails with a message queued, the runtime starts a following Run with it, and the harness learns of that Run at its `run_started`. For the milliseconds between the first Run's `run_ended` and that Event the harness holds the Session as not running, so a message sent then waits for the following Run to end and starts a Run of its own, where it should have been queued into the Run in flight.
- found: while the harness was made to follow a Run the runtime starts, 2026-12-02
- touches:
  - [F1.6: Control a Run in flight](../features/F1-conversation.md#f16-control-a-run-in-flight)
- next: Know from the watch that a Run left messages queued, or ask the Runner whether it holds the Session, and write a test that sends the message inside the gap.

---

## I24: A long shell output reaches the model without its end

- status: ⬜ open
- checkpoint: [CP3.3](ROADMAP.md#cp33-tools--shared-sandbox)
- type: bug
- why: The shell tool keeps the end of a long output, at most 50 KB or 2,000 lines, because a build or a test says what failed in its last lines. The runtime then moves a result longer than one page of 32 KB out of the Context, and leaves its first 8,000 bytes with a ref. A probe with a fake model and the real tool showed the two together: an output of 40 KB reached the model as its first 99 lines of 500, and an output of 93 KB as the start of the end the tool kept, each without its last line. The model can read the rest page by page with `read_result`, which costs a call and needs the model to know that the end is what it lacks.
- found: by a probe, while the cuts of a tool result were compared with those of other agent tools, 2026-12-02
- touches:
  - [F3.4: Shell](../features/F3-tools.md#f34-shell)
- next: Decide where the fix belongs: a preview that keeps the start and the end of a result, which is the runtime's, or a shell result that stays within one page, which is the harness's. Then keep the probe as a test.
