# Issues

Concrete test, acceptance, and baseline work items for `apps/desktop`. Open design discussions and future ideas live in [TODO.md](TODO.md). The issues of the harness are in [docs/harness/plan/ISSUES.md](../../../docs/harness/plan/ISSUES.md).

---

## Summary

```text
Issues
├── CP7 · Composer
│   └── ⬜ I31: A provider's name that is cut leaves room before the slash
├── CP8 · Tool calls, progress, and control of a Run
│   └── ⬜ I28: What tool calls still owe
├── CP9 · Sessions and folders
│   └── ⬜ I30: A match in a reply is marked by its row
├── CP10 · Inspection
│   ├── ⬜ I29: What inspection still owes
│   └── ⬜ I34: A rule file cut short shows nowhere for a plain folder
├── CP11 · Settings
│   └── ⬜ I32: A provider's mark is a letter and not its logo
├── CP15 · References and quotes
│   └── ⬜ I18: A path in the conversation cannot be clicked
├── CP3 · Checks and measures of the window
│   └── ⬜ I33: The test of a Daemon killed during a tool call failed once under load
├── CP4 · The window on a lit screen
│   ├── ⬜ I2: A baseline of the four desktop apps
│   └── ⬜ I11: A first run on screen with a real model
└── CP13 · Judgement and release of 0.1
    └── ⬜ I8: Scripts of daily scenarios
```

Of the 10 issues, 3 are checks and measures (`I2`, `I11` and `I33`), 1 is the scripts a day of work is judged by (`I8`), and the other 6 are what the first cut of the app still owes. A gap that a feature names has an issue here, so no unfinished work lives in a feature's line alone. (`scripts/check.sh apps/desktop` and CI already enforce formatting, build, vet, `-race` tests, and `golangci-lint` across this module.)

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
- next: The 23 scenarios of a day of work are the acceptance of [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work), which the maintainer confirmed on 2026-12-08. A script plays the window, the Daemon and the tools for real, with a fake model. 8 of the 23 have one: an image handed over (`attach_test.go`); a first start with no key set (`firststart_test.go`); a Run steered, interrupted and stopped; an earlier message gone back to; several tasks side by side; a window closed and opened again during a Run; the model or the effort changed, played with the effort (`day_test.go`); and a conversation found again after a restart of the Daemon (`e2e_test.go`). For a rule stated once and a skill installed, `day_test.go` plays that a file written by hand reaches the next message, and not yet that the Agent writes it. `live_test.go` plays two tasks with a real model. The rest are written in the checkpoint whose area each checks, and those that judge what a model does need a run with a real one. The issue closes when each of the 23 has a script that passes.

---

## I11: A first run on screen with a real model

- status: ⬜ open
- checkpoint: [CP4: The window on a lit screen](ROADMAP.md#cp4-the-window-on-a-lit-screen)
- type: test
- why: The app was built with no API key on the machine and with no window on screen, and its checks use a fake model and an offscreen window. On 2026-11-30 the maintainer opened the app with a real model: a reply streamed and a `bash` call ran. On 2026-12-01 a build with the toolkit's automation plugin was driven on the machine's screen with `claude-haiku-5-5`: two tasks that wrote files and ran a command, every Settings page, the context ring and the Context view, and a hard kill of the Daemon in the middle of a command, after which the window brought a Daemon back in 9 seconds and showed the call as interrupted. The screen was locked during that run, so nothing was displayed. On 2026-12-07 the window moved to the retained views of the toolkit's 1.0 beta. On 2026-12-08 the moved window was driven on a lit screen through the automation plugin. The frame probe read its frames, which the screen showed ([M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams), [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls)). The 5 items of the app's own menus did what they name, the light theme changed the whole window, which the run of 2026-12-01 had left in doubt, the text size changed the conversation's text, the window kept both across a restart, and the Daemon went on when the window ended. These were read from the window's elements and from pictures the window drew of itself, not by a person. Still unproven: what a person sees on a lit screen (motion), context menus, the keys of the menus, a real input method, the folder, file and save dialogs, an image pasted from the real clipboard, a file dragged from Finder, a card dragged and resized, and the zoom by its keys and its menu.
- found: while the first cut was built, 2026-11-30
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
- next: Before the release of 0.1, as the maintainer set on 2026-12-08, and with the screen unlocked, the maintainer tries the context menus, the keys of the menus, an input method and the three dialogs, pastes a screenshot, drags a file in from Finder, drags and resizes a card, and watches a reply stream. Each thing that breaks becomes an issue here.

---

## I18: A path in the conversation cannot be clicked

- status: ⬜ open
- checkpoint: [CP15: References and quotes](ROADMAP.md#cp15-references-and-quotes)
- type: task
- why: A path the Agent names, in a reply or on a tool's line, is plain text. A web address in a reply opens in the person's browser on a click, which a test holds since 2026-12-08.
- found: in the review of 2026-12-01
- touches:
  - [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
  - [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
  - [F1.10: References and quotes](../features/F1-conversation.md#f110-references-and-quotes)
- next: The maintainer settles what a click on a path does (open the file, show it in the Finder, or show its change) and how a path in running text is told from other words; a path on a tool's line is known already.

---

## I28: What tool calls still owe

- status: ⬜ open
- checkpoint: [CP8: Tool calls, progress, and control of a Run](ROADMAP.md#cp8-tool-calls-progress-and-control-of-a-run)
- type: task
- why: A tool's result too long to keep in the Context shows its start only, and the rest needs a public call that Gotato Runtime does not have. Its whole text is in the Record and reaches no Client: the runtime takes it out of every Event it sends, and only the model's `read_result` reads it back.
- found: while the roadmap was ordered by the harness's MVP, 2026-12-07
- touches:
  - [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
- next: The maintainer decides whether the runtime gets a call that reads the whole text of a spilled result, with a route for a Client. Until then a long result says how much of it is shown. The other gap, a queued message that could not be taken back, closed on 2026-12-08.

---

## I34: A rule file cut short shows nowhere for a plain folder

- status: ⬜ open
- checkpoint: [CP10: Inspection](ROADMAP.md#cp10-inspection)
- type: task
- why: the harness reads only the first 64 KiB of a rule file and says so in the catalog's problems, such as "apps/AGENTS.md is larger than 64 KiB and was cut". Settings → Agent was the one place that showed it for a plain folder, and left Settings on 2026-12-10; a named Workspace's view still shows its own. The Agent then works without the end of its rules, and the person cannot tell.
- found: when the maintainer took `Agent` out of Settings, 2026-12-10
- touches:
  - [F5.1: What a request holds](../features/F5-inspection.md#f51-what-a-request-holds)
  - [F4.6: Settings view](../features/F4-configuration.md#f46-settings-view)
- next: the maintainer picks where the window says it: the line over the composer that says a key is missing, or the Context view's row of the instruction; then show it there, once a folder's catalog reports it.

---

## I33: The test of a Daemon killed during a tool call failed once under load

- status: ⬜ open
- checkpoint: [CP3: Checks and measures of the window](ROADMAP.md#cp3-checks-and-measures-of-the-window)
- type: test
- why: `TestAKillDuringAToolCallIsRecorded` in `cmd/gotato-desktop` failed once on 2026-12-10, in `go test ./...` of the module, where every package's tests ran at once: the second Daemon's watch ended after `crashWait`, 20 seconds, having seen the Events up to `tool_started` and not the release that ends the settling of the killed Daemon's Session. The same test passed in 3 runs of `scripts/check.sh apps/desktop` that day and in 4 runs alone. Why the settling came late is not known; the guess is that the killed Daemon's liveness row lapses late on a loaded machine.
- found: after Settings → Models landed, 2026-12-10
- touches:
  - [CP3: Checks and measures of the window](ROADMAP.md#cp3-checks-and-measures-of-the-window)
- next: run the test many times under a load like that of `go test ./...`, and time the lapse of the liveness row and the settling; then make the test wait on what the settling waits for, or fix what makes it late.

---

## I32: A provider's mark is a letter and not its logo

- status: ⬜ open
- checkpoint: [CP11: Settings](ROADMAP.md#cp11-settings)
- type: task
- why: Settings → Models draws each provider's mark as the first letter of its name on a tile, where the sheet the maintainer chose on 2026-12-09 drew the provider's logo; the window ships no logo.
- found: when Settings → Models was built, 2026-12-10
- touches:
  - [F4.6: Settings view](../features/F4-configuration.md#f46-settings-view)
- next: have `scripts/desktop-catalog.sh` fetch each provider's logo from models.dev with the catalog, after the terms of the logos are read, and draw the logo in the mark's place wherever one exists.

---

## I31: A provider's name that is cut leaves room before the slash

- status: ⬜ open
- checkpoint: [CP7: Composer](ROADMAP.md#cp7-composer)
- type: task
- why: The model's button cuts a provider's name past `120pt` (`Tencent Token Plan (International)`). The toolkit keeps the box of a cut single-line text at the width it was given, which is wider than the line it draws by up to one glyph, so the slash after the name stands up to about `7pt` further than after a name that is not cut.
- found: while the effort was set apart from the model, 2026-12-09
- touches:
  - [F1.3: Composer](../features/F1-conversation.md#f13-composer)
- next: The toolkit was asked on 2026-12-09, with the maintainer's leave, for a way to give a cut text the width of the line it draws ([egoist/mygo#3226](https://github.com/egoist/mygo/issues/3226)). When the toolkit is upgraded, read that issue; once it has the way, use it on the provider's name.

---

## I30: A match in a reply is marked by its row

- status: ⬜ open
- checkpoint: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders)
- type: task
- why: The find field marks each match in a message and on a tool's line, but a reply's Markdown is drawn by the toolkit, whose options give no way to mark a run of its text, so the current match in a reply marks its row and the other matches there are not marked. A sentence the search found in a reply opens to that row.
- found: while the words were marked, 2026-12-09
- touches:
  - [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
  - [F2.17: Search in the window](../features/F2-sessions-and-workspaces.md#f217-search-in-the-window)
- next: The toolkit was asked on 2026-12-09, with the maintainer's leave, for a way to mark runs of a Markdown view's text and to bring one into view ([egoist/mygo#3200](https://github.com/egoist/mygo/issues/3200)). When the toolkit is upgraded, read that issue; once it has the way, mark a reply's matches as a message's.

---

## I29: What inspection still owes

- status: ⬜ open
- checkpoint: [CP10: Inspection](ROADMAP.md#cp10-inspection)
- type: task
- why: The first cut of inspection leaves 2 gaps.
  - No view shows the messages the model is sent.
  - A compaction that fails after its model call is paid for and not counted, since its Event carries no usage.
- found: while the roadmap was ordered by the harness's MVP, 2026-12-07
- touches:
  - [F5.1: What a request holds](../features/F5-inspection.md#f51-what-a-request-holds)
  - [F5.3: Usage and cost](../features/F5-inspection.md#f53-usage-and-cost)
- next: The preview of the messages is a part of [What the right sidebar and a status bar show](TODO.md#p2discussion-what-the-right-sidebar-and-a-status-bar-show); the usage of a failed compaction counts since the harness has a model write Recaps: a message that cancels the compaction of an idle conversation leaves a request that is paid for and not shown. Past the soft ceiling the next Run uses that request since 2026-12-09, and counts it.
