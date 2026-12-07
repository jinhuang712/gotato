# Issues

Concrete test, acceptance, and baseline work items for `apps/desktop`. Open design discussions and future ideas live in [TODO.md](TODO.md). The issues of the harness are in [docs/harness/plan/ISSUES.md](../../../docs/harness/plan/ISSUES.md).

---

## Summary

```text
Issues
├── CP4 · The window on a lit screen
│   ├── ⬜ I2: A baseline of the four desktop apps
│   └── ⬜ I11: A first run on screen with a real model
├── CP5 · Conversation
│   └── ⬜ I18: A path in the conversation cannot be clicked
├── CP8 · Tool calls, progress, and control of a Run
│   └── ⬜ I28: What tool calls and the queue still owe
├── CP10 · Inspection
│   └── ⬜ I29: What inspection still owes
└── CP13 · Judgement and release of 0.1
    └── ⬜ I8: Scripts of daily scenarios
```

Of the 6 issues, 2 are checks and measures (`I2` and `I11`), 1 is the scripts a day of work is judged by (`I8`), and the other 3 are what the first cut of the app still owes. A gap that a feature names has an issue here, so no unfinished work lives in a feature's line alone. (`scripts/check.sh apps/desktop` and CI already enforce formatting, build, vet, `-race` tests, and `golangci-lint` across this module.)

---

## I2: A baseline of the four desktop apps

- status: ⬜ open
- checkpoint: [CP4: The window on a lit screen](ROADMAP.md#cp4-the-window-on-a-lit-screen)
- type: test
- why: Comparisons [C1](GOALS.md#c1-memory-against-desktop-agent-apps) and [C2](GOALS.md#c2-idle-cpu-against-desktop-agent-apps) need a repeatable resident-memory and idle-CPU reading for each desktop app.
- found: while the goals were set, 2026-11-29
- touches:
  - [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
- next: `scripts/desktop-compare.sh apps` reads the processes, footprint, resident memory and CPU of the apps that run, and its reading of 2026-12-08 is in the goals: Gotato Desktop in both states with its window on a lit screen, and Claude and Antigravity as they were left. Three things are open: the other apps in both states with a window that shows, each with the reference long conversation it holds for the second state; OpenCode, which did not run that day; and a Codex desktop app, which is not on the machine.

---

## I8: Scripts of daily scenarios

- status: ⬜ open
- checkpoint: [CP13: Judgement and release of 0.1](ROADMAP.md#cp13-judgement-and-release-of-01), where the day is judged; each script is written in the checkpoint whose area it checks
- type: test
- why: End-to-end daily verification (`Tier 0` fake-model & offscreen UI scenarios + `Tier 2` targeted runs) must exercise the full Client–Daemon lifecycle before v0.1 release.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
  - [F2: Sessions and Workspaces](../features/F2-sessions-and-workspaces.md)
- next: Two scripts exist since 2026-11-30: one task from the window to the files and back, across a closed window and a restarted Daemon, with a fake model (`e2e_test.go`), and two tasks with a real model (`live_test.go`). The 25 scenarios of a day of work are the acceptance of [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work), which the maintainer confirmed on 2026-12-08, and none of them but what these two scripts cover is scripted. Each script is written in the checkpoint whose area it checks, and the issue closes when each of the 25 has one that passes.

---

## I11: A first run on screen with a real model

- status: ⬜ open
- checkpoint: [CP4: The window on a lit screen](ROADMAP.md#cp4-the-window-on-a-lit-screen)
- type: test
- why: The app was built with no API key on the machine and with no window on screen, and its checks use a fake model and an offscreen window. On 2026-11-30 the maintainer opened the app with a real model: a reply streamed and a `bash` call ran. On 2026-12-01 a build with the toolkit's automation plugin was driven on the machine's screen with `claude-haiku-5-5`: two tasks that wrote files and ran a command, every Settings page, the context ring and the Context view, and a hard kill of the Daemon in the middle of a command, after which the window brought a Daemon back in 9 seconds and showed the call as interrupted. The screen was locked during that run, so nothing was displayed. On 2026-12-07 the window moved to the retained views of the toolkit's 1.0 beta. On 2026-12-08 the moved window was driven on a lit screen through the automation plugin. The frame probe read its frames, which the screen showed ([M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams), [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls)). The 5 items of the app's own menus did what they name, the light theme changed the whole window, which the run of 2026-12-01 had left in doubt, the text size changed the conversation's text, the window kept both across a restart, and the Daemon went on when the window ended. These were read from the window's elements and from pictures the window drew of itself, not by a person. Still unproven: what a person sees on a lit screen (motion), context menus, the keys of the menus, a real input method, and the folder and save dialogs.
- found: while the first cut was built, 2026-11-30
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
- next: With the screen unlocked, the maintainer tries the context menus, the keys of the menus, an input method and the two dialogs, and watches a reply stream. Each thing that breaks becomes an issue here.

---

## I18: A path in the conversation cannot be clicked

- status: ⬜ open
- checkpoint: [CP5: Conversation](ROADMAP.md#cp5-conversation)
- type: task
- why: A path the Agent names, in a reply or on a tool's line, is plain text. A web address in a reply opens in the person's browser on a click, which a test holds since 2026-12-08.
- found: in the review of 2026-12-01
- touches:
  - [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
  - [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
- next: The maintainer settles what a click on a path does (open the file, show it in the Finder, or show its change) and how a path in running text is told from other words; a path on a tool's line is known already.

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
