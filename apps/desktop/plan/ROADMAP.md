# Roadmap

**Current checkpoint**: [CP9: Sessions and folders](#cp9-sessions-and-folders), whose designs come before the install. [CP1: A proof of concept](#cp1-a-proof-of-concept), [CP3: Checks and measures of the window](#cp3-checks-and-measures-of-the-window) and [CP5: Conversation](#cp5-conversation) are met, and [CP2: Documents that serve the goal](#cp2-documents-that-serve-the-goal) waits for the maintainer's reading. The checkpoints of the harness are in [docs/harness/plan/ROADMAP.md](../../../docs/harness/plan/ROADMAP.md).

Each checkpoint is one feature group or area of the window, a small step that lands on its own: its checks are written first and seen to fail, its items are built, and it is met when its items are closed, its checks pass and its measure is read ([GOALS.md](../../../docs/harness/plan/GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers)). The first cut of most groups was built ahead of its checks, so a checkpoint whose group has one is 🟨 and its items are the gaps its features name. A bug is fixed with the checkpoint of the feature it breaks; what only the means of a later checkpoint can mend is written in the feature as a limit, and waits for them.

## Now & Next

- **Order (2026-12-07):** Gotato Desktop is how a person, a developer or not, hands everyday work to an agent: a bug to find, an issue to read, a folder to sort, a document to read, a report to write, a script to run. Until the harness reached its MVP ([docs/harness/plan/ROADMAP.md](../../../docs/harness/plan/ROADMAP.md)), whose every part is built since 2026-12-08, the window took two checkpoints alone: documents that say so, and its checks and measures. Its areas follow, in the order of what that person needs: a conversation that reads well; an app that installs and starts on a Mac; a composer that takes their files; tool calls they can follow and stop; Sessions and folders; what the model sees and costs; Settings; references and quotes; the look of the window; one sitting at a lit screen, which the maintainer put right before the release on 2026-12-08; and the release of 0.1. The app on Windows and Linux comes in the mid and long term.
- **Design waits for logic (2026-12-02):** a discussion that designs a part of the window is taken after the harness logic its checkpoint rests on, one at a time and in its order.
- **Toolkit (2026-12-09):** the window is drawn with the retained views of MyGo `v1.0.0-beta.9`, since 1.0 keeps nothing of the views it was built on; it moved there from `v1.0.0-beta.4` with no change to its code, and its 396 offscreen renders are the same apart from what changes at each run. It moves to 1.0 once that is published, and a person is yet to work in the moved window on a lit screen ([I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model)).
- **Measure:** every change to the window runs its offscreen tests and, after a change to the instruction, a tool, the Context or the stream, the live smoke test; a checkpoint ends with the measures its line names; the release runs the comparisons. A failure met in daily use becomes a test before it is fixed.
- **Next:** the new design of Settings, which the maintainer put right after the zoom on 2026-12-09 ([CP11: Settings](#cp11-settings)); then the open designs of the window, which the maintainer put before the install on 2026-12-08: those of [CP9: Sessions and folders](#cp9-sessions-and-folders) and [CP10: Inspection](#cp10-inspection), then the other areas in their order. An item that comes up is placed in a checkpoint before it is started, and one that waits for the maintainer is passed over until the maintainer acts.

---

## Summary

```text
Roadmap
├── Before the harness's MVP — what every area rests on
│   ├── ✅ CP1: A proof of concept — one window on one Session with a real model
│   ├── 🟨 CP2: Documents that serve the goal — developers and people who are not, every OS, a safe default, a day of work named
│   └── ✅ CP3: Checks and measures of the window — offscreen tests, the live smoke test, the probes, the check of the binary
├── After the MVP — the areas of the window, and its release
│   ├── ✅ CP5: Conversation — streaming, selection, long conversations, links that open, a way back to an earlier message
│   ├── 🟨 CP6: Install and first run — on a Mac, a key added or a ChatGPT plan signed in
│   ├── 🟨 CP7: Composer — input methods, several lines, images and documents
│   ├── 🟨 CP8: Tool calls, progress, and control of a Run — cards, progress, Steer, Interrupt and Stop
│   ├── 🟨 CP9: Sessions and folders — the list, a quick Session, the folder a conversation works in, a search
│   ├── 🟨 CP10: Inspection — what a request holds, compactions, usage and cost, the overview
│   ├── 🟨 CP11: Settings — a new look of the pages, with one of the MCP servers, then a page of skills and one of plugins
│   ├── ⬜ CP15: References and quotes — what a reply refers to, a message or a reply quoted, an annotation
│   ├── 🟨 CP12: The look of the window — zoom, Appearance, icons on the notices, the logo, the prototype pages
│   ├── 🟨 CP4: The window on a lit screen — one sitting before the release: menus, an input method, motion, the desktop apps beside it
│   └── ⬜ CP13: Judgement and release of 0.1 — a day of everyday work on a Mac, beside the desktop agent apps
└── Mid and long term
    └── ⬜ CP14: Install on Windows and Linux — the window built, tested and installed on both
```

Some checkpoints follow the harness's: [CP5: Conversation](#cp5-conversation) its CP6: Sessions and the Daemon for the way back to an earlier message, [CP7: Composer](#cp7-composer) its CP5: Tools, [CP11: Settings](#cp11-settings) its CP9: MCP servers, [CP13: Judgement and release of 0.1](#cp13-judgement-and-release-of-01) its CP17: The web, met on 2026-12-08, since a day of work holds a thing looked up, and [CP14: Install on Windows and Linux](#cp14-install-on-windows-and-linux) its CP7: Platforms.

---

## CP1: A proof of concept

**Status**: ✅ 2026-11-30

One window on one Session reaches a real model, and a headless command runs one prompt. It lives in `apps/desktop` on `main` and proves Gotato Runtime and MyGo work in one zero-cgo binary.

**Delivers** (4), a first cut of each:

- [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
- [F1.3: Composer](../features/F1-conversation.md#f13-composer)
- [F4.1: Model and provider](../../../docs/harness/features/F4-configuration.md#f41-model-and-provider)
- [F6.1: One prompt in and events out](../../../docs/harness/features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

**Exit criteria** (5):

- **Objectives**
  - [O2: A headless run finishes a task from one command](../../../docs/harness/plan/GOALS.md#o2-a-headless-run-finishes-a-task-from-one-command): ✅ 2026-11-29.
- **Its own**
  - The headless command gets a streamed reply from a real model: ✅ 2026-11-29 with 15 pieces of text from `claude-haiku-5-5` at effort `xhigh`.
  - A prompt typed into the composer is answered in the window with no window on screen: ✅ 2026-11-29 by 3 offscreen tests.
  - The window opens on screen and shows the reply of a real model: ✅ 2026-11-30, when the maintainer opened the app with `claude-haiku-5-5`: a reply streamed and a `bash` call ran.
  - The code is on `main` in the Gotato monorepo (`apps/desktop`), passing `scripts/check.sh apps/desktop` and CI: ✅ 2026-11-29.

---

## CP2: Documents that serve the goal

**Status**: 🟨, the documents rewritten on 2026-12-03, and who the day of work is judged for put right on 2026-12-08; the maintainer's reading is owed

The documents of the app described one person's all-day workbench on a Mac, and were rewritten on 2026-12-03 for the people it serves. Every later checkpoint reads them first, so they are put right before the work they steer.

**Delivers** (7):

- `README.md`: the app opens with who it serves and what they get done, says what a person gains in plain words, and leads with installing the app and adding a key in Settings.
- `plan/GOALS.md`: [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work) as the everyday work of a developer and of a person who is not one (the rewrite of 2026-12-03 named the second alone, which the maintainer put right on 2026-12-08), wants for a first run and for documents and images, Windows and Linux as places the goals are checked, and comparisons that include general desktop assistants.
- `specs/UIUX.md`: no prompt per tool call, beside a safe default the person can rely on, and menus, names and keys for each OS.
- `features/`: stories of everyday work beside those of code, the folder a conversation works in, and inspection told in plain words first.
- `specs/ARCHITECTURE.md`: the window's tests on every OS, or the gap recorded.
- ✅ `specs/UIUX.md` again: its counts and the marks of its screens and components agree with [FEATURES.md](../FEATURES.md) and with the window's code since 2026-12-07. It names the 7 pages of Settings with the 6 that are built, and marks as a first cut 4 screens and 4 components it had marked as not built.
- ✅ The scenarios that make up a day of work, 23 in three groups, which the maintainer confirmed on 2026-12-08 as the acceptance of [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work).

**Exit criteria** (2):

- The documents above say what the front page promises, and the maintainer has read them.
- The maintainer has confirmed the scenarios of a day of work: ✅ 2026-12-08.

**Measure**: none; documents only.

---

## CP3: Checks and measures of the window

**Status**: ✅ 2026-12-08, on a Mac; CI has yet to run the check of the binary on Linux

What every change to the window runs, at no cost or a cent, and what a checkpoint reads at its end, so each step shows whether the window got better or worse. It holds the tools the checkpoints share: a test of a feature belongs to the checkpoint of that feature.

**Delivers** (6):

- ✅ The offscreen tests of the window, 103 tests and 50 pictures on 2026-12-07, which `scripts/check.sh apps/desktop` runs.
- ✅ The live smoke test: two tasks through the offscreen window, a real Daemon and a real model.
- ✅ `scripts/desktop-measure.sh`, which reads offscreen the frames of a reply that streams and of a scroll ([M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams), [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls)).
- ✅ `scripts/desktop-compare.sh apps`, which reads the memory and the CPU of the desktop apps that run ([C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps), [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps)).
- ✅ The test of the module's boundary ([R5: A Client reaches the harness through its routes alone](GOALS.md#r5-a-client-reaches-the-harness-through-its-routes-alone)).
- ✅ The check of the binary, `apps/desktop/binary_test.go`: the app builds with no cgo, and no file it ships asks the UI toolkit for a web page, which is what the constraint asks since the maintainer's choice of 2026-12-07.

**Exit criteria** (3):

- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input): its two offscreen layers run: ✅ 2026-12-08, `window/typing_test.go`.
- **Constraints**
  - [R1: One binary with no cgo and no web page in its window](GOALS.md#r1-one-binary-with-no-cgo-and-no-web-page-in-its-window): check runs: ✅ 2026-12-07.
  - [R5: A Client reaches the harness through its routes alone](GOALS.md#r5-a-client-reaches-the-harness-through-its-routes-alone): check runs: ✅ 2026-12-01.

**Measure**: `Tier 0` on every change, and the live smoke test after a change to the instruction, a tool, the Context or the stream.

---

## CP5: Conversation

**Status**: ✅ 2026-12-08, offscreen and with a real model; a person sees it move in [CP4: The window on a lit screen](#cp4-the-window-on-a-lit-screen)

A reply reads well while it streams, any text in it can be copied, a long conversation stays smooth, and a link opens. A path that opens is [CP15: References and quotes](#cp15-references-and-quotes)'s.

**Delivers** (12):

- [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies), [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy) and [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- [F1.8: Go back and edit](../features/F1-conversation.md#f18-go-back-and-edit): Edit and Rewind under a message are built since 2026-12-08, as the maintainer picked them on a sheet, and so are the arrows between the versions of a message.
- [F1.9: Fork a conversation](../features/F1-conversation.md#f19-fork-a-conversation): built since 2026-12-08, the last of the four actions on a message that the maintainer named that day.
- ✅ A web address in a reply opens in the browser, held by a test since 2026-12-08.
- ✅ A selection dragged through a reply and copied, and a conversation of 1,000 messages, each with a test since 2026-12-08.
- ✅ A long conversation shows whole once it was read, since 2026-12-08.
- ✅ The progress stays as the Agent reported it when a Run settles, the person alone makes it smaller, and the Agent can clear it, since 2026-12-08.
- A conversation read from the top of the screen, as the maintainer described it on 2026-12-08, in three steps in their order: what a reply's text is, commentary or the answer, told by the model layer and the runtime (✅ 2026-12-08); what the Agent does now, worked out in the harness and not in the window (✅ 2026-12-08); and the scrolling built on both (✅ 2026-12-08, offscreen and with a real model; a person is yet to see it move on a lit screen).
- ✅ How the conversation window looks, since 2026-12-08: the maintainer picked the opening lines, how they are typed and their size, and left the place of the composer and the rest to the agent. [specs/UIUX.md](../specs/UIUX.md#typography-theme-and-performance-targets) holds the sizes of `S1` and `S2` and the colors of states.
- ✅ An outline of the person's messages at the left of the conversation, with a button to the message before and one to the next, since 2026-12-08, as the maintainer picked it on sheets; offscreen alone.

**Exit criteria** (2):

- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): recorded: ✅ 2026-12-08.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): recorded: ✅ 2026-12-08.

**Measure**: the offscreen tests on every change, and the frame-time probe at the end.

---

## CP6: Install and first run

**Status**: 🟨, the first start and the sign-in built on 2026-12-08, with no person's sign-in yet; the install is open

A person who is not a developer installs the app on a Mac, adds a key in Settings or signs in with a ChatGPT plan, and gets a first reply, with no file to edit and no command to type. Windows and Linux are [CP14: Install on Windows and Linux](#cp14-install-on-windows-and-linux)'s.

**Delivers** (4):

- An install for macOS: the app that `scripts/desktop-app.sh` builds, as a person downloads and opens it; whether the app as built opens on another Mac is not yet verified.
- ✅ A first start that leads to Settings → Models when nothing is connected, since 2026-12-08.
- ✅ The sign-in with a ChatGPT plan, since 2026-12-08, played against a fake of OpenAI's sign-in alone and built as OpenAI asks of an app that uses a plan: a button **Continue with ChatGPT** at the first start beside adding a key, the words **Using ChatGPT plan** by the model selector, and a welcome shown at the first sign-in alone.
- How a person learns of a newer version, Check Updates in the app's menu, once there is a release to update to.

**Exit criteria** (1):

- **Constraints**
  - [R1: One binary with no cgo and no web page in its window](GOALS.md#r1-one-binary-with-no-cgo-and-no-web-page-in-its-window): on macOS.

**Measure**: `Tier 0` with a script of a first start with no key set, which `firststart_test.go` plays by a key and by the sign-in, and the live smoke test once.

---

## CP7: Composer

**Status**: 🟨, files handed over with a message since 2026-12-08; a real input method is tried in [CP4: The window on a lit screen](#cp4-the-window-on-a-lit-screen)

A person types in their own language, writes several lines, and hands over an image or a file with the message. The images follow the harness's CP5: Tools, which views them. A tool that reads a PDF or an office file is the harness's CP16: PDF and office files, and neither this checkpoint nor the release of 0.1 waits for it. Quoting is [CP15: References and quotes](#cp15-references-and-quotes)'s, which this checkpoint does not wait for either.

**Delivers** (1):

- [F1.3: Composer](../features/F1-conversation.md#f13-composer): [F1.3.1: Input methods](../features/F1-conversation.md#f131-input-methods), [F1.3.2: Several lines](../features/F1-conversation.md#f132-several-lines) and [F1.3.3: Paste an image or a file](../features/F1-conversation.md#f133-paste-an-image-or-a-file), the last built on 2026-12-08 in the look the maintainer picked on a sheet.

**Exit criteria** (1):

- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input)

**Measure**: the offscreen tests, with the script of [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios) that hands over an image and a text file, `attach_test.go`, since 2026-12-08.

---

## CP8: Tool calls, progress, and control of a Run

**Status**: 🟨, its scripts pass since 2026-12-08; a call of the runtime that reads a long result whole waits for the maintainer

A person sees what the Agent did and what came back, follows its progress, and changes its course or ends it at any moment.

**Delivers** (7):

- [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
- [F1.6: Control a Run in flight](../features/F1-conversation.md#f16-control-a-run-in-flight)
- [F1.7: Live progress](../features/F1-conversation.md#f17-live-progress)
- ✅ The line of a command that changed files, drawn in an offscreen test since 2026-12-08.
- ✅ An icon in place of the word at the start of a tool call's line, since 2026-12-10; offscreen alone, and the maintainer is yet to pick the look ([Which icons stand for the tool calls in a conversation](TODO.md#p2discussion-which-icons-stand-for-the-tool-calls-in-a-conversation)).
- [I28: What tool calls still owe](ISSUES.md#i28-what-tool-calls-still-owe)
- The idea [A tool that prints a text into the conversation as it is](TODO.md#p2idea-a-tool-that-prints-a-text-into-the-conversation-as-it-is)

**Exit criteria** (1):

- The scripts of [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios) that cover tool cards, progress, Steer, Interrupt and Stop pass: ✅ 2026-12-08, `e2e_test.go` and `day_test.go`.

**Measure**: the offscreen tests, and the live smoke test.

---

## CP9: Sessions and folders

**Status**: 🟨, a first cut built ahead of its checks

A person keeps many conversations, starts a small one in one step, finds an old one, and works in the folder they choose.

**Delivers** (9):

- [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list)
- ✅ [F2.15: Workspaces in the window](../features/F2-sessions-and-workspaces.md#f215-workspaces-in-the-window), since 2026-12-09; offscreen alone.
- [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job), with [How a quick Session for a small job starts](TODO.md#p2discussion-how-a-quick-session-for-a-small-job-starts).
- ✅ A conversation leaves the window's memory once it neither shows nor runs, since 2026-12-08.
- [How the left sidebar shows the folders](TODO.md#p2discussion-how-the-left-sidebar-shows-the-folders)
- ✅ Cards that open at `Full`, pin to a group at the top and shrink to fit, a folded group's line of marks and days that fold, since 2026-12-10; offscreen alone, and end to end on a real Daemon with a fake model for what a card says.
- ✅ [F2.17: Search in the window](../features/F2-sessions-and-workspaces.md#f217-search-in-the-window), since 2026-12-09; offscreen alone, and end to end on a real Daemon with a fake model.
- ✅ Sessions that leave memory and come back whole, through the harness's CP15: Upgrades and idle Sessions, met on 2026-12-08.
- ✅ The measure of a long stay, `TestMeasureLongStay`, played on 2026-12-08.

**Exit criteria** (1):

- **Measures**
  - [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay): recorded: ✅ 2026-12-08.

**Measure**: the offscreen tests, and the long stay at the end.

---

## CP10: Inspection

**Status**: 🟨, a first cut built ahead of its checks

A person sees in plain words what the model sees and what it costs, and a developer opens the detail behind it. The parts of the Context come from the runtime's [F4.7: The Context by part](../../../docs/runtime/FEATURES.md#f47-the-context-by-part).

**Delivers** (9):

- [F5.1: What a request holds](../features/F5-inspection.md#f51-what-a-request-holds), with the parts by group.
- [F5.2: Compactions](../features/F5-inspection.md#f52-compactions)
- [F5.3: Usage and cost](../features/F5-inspection.md#f53-usage-and-cost)
- [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress), with MCP servers and sub-agents once the harness has them.
- ✅ What a compaction kept, the cost of its own request, and the count of the changed files a command does not name, since 2026-12-08.
- ✅ The 9 cards (the Context, the progress, the changed files, the background tasks, the cost, the cache, the files, the extensions and the sources), in the right sidebar or over the composer, dragged and resized with the pointer, since 2026-12-09; offscreen alone.
- [I29: What inspection still owes](ISSUES.md#i29-what-inspection-still-owes)
- [I34: A rule file cut short shows nowhere for a plain folder](ISSUES.md#i34-a-rule-file-cut-short-shows-nowhere-for-a-plain-folder)
- [What the right sidebar and a status bar show](TODO.md#p2discussion-what-the-right-sidebar-and-a-status-bar-show)

**Exit criteria** (1):

- The Overview and the details of its cards match the inspection, the resource ledger and the usage that the harness reports for a test Session.

**Measure**: the offscreen tests.

---

## CP11: Settings

**Status**: 🟨, a first cut built ahead of its checks

A person connects a model and sets up the window without editing a file by hand, and asks the Agent for any other change. A page of skills and one of plugins follow the harness; the page of the MCP servers followed its CP9: MCP servers.

**Delivers** (5):

- [How Settings look](TODO.md#p2discussion-how-settings-look): a new design of the whole view, which the maintainer put right after the zoom on 2026-12-09; `Models` is built so since 2026-12-10, and the rows of the other 3 pages follow it since the same day.
- [I32: A provider's mark is a letter and not its logo](ISSUES.md#i32-a-providers-mark-is-a-letter-and-not-its-logo).
- [F4.6: Settings view](../features/F4-configuration.md#f46-settings-view): a page of `Skills`, once the harness can turn a skill on or off, and one of `Plugins`, with the harness's CP10: Extensions.
- ✅ The MCP servers in the window, a page of their own since 2026-12-10, with the harness's CP9: MCP servers; offscreen, and end to end on a real Daemon and a real server with a fake model. The maintainer picked its look from sheets the window drew, a page of switches with a card for each server, and has not used it on a lit screen.
- ✅ Compaction in Settings and the hint that suggests a size, since 2026-12-08, which the maintainer took ahead of the other items here.

**Exit criteria** (1):

- **Objectives**
  - [O3: A changed configuration counts at the next Run](../../../docs/harness/plan/GOALS.md#o3-a-changed-configuration-counts-at-the-next-run): a change made in Settings.

**Measure**: the offscreen tests.

---

## CP15: References and quotes

**Status**: ⬜, cut from [CP5: Conversation](#cp5-conversation) and [CP7: Composer](#cp7-composer) on 2026-12-08, when the maintainer made it one feature that lands as one piece

A person sees what a reply rests on and opens it, and points the Agent at a part of the conversation: a message of their own, a reply, or a note they wrote on one.

**Delivers** (3):

- [F1.10: References and quotes](../features/F1-conversation.md#f110-references-and-quotes)
- [I18: A path in the conversation cannot be clicked](ISSUES.md#i18-a-path-in-the-conversation-cannot-be-clicked)
- [What references and quotes cover, and how they look](TODO.md#p2discussion-what-references-and-quotes-cover-and-how-they-look)

**Exit criteria** (1):

- The maintainer has picked the look on a sheet, and the window shows each kind of reference and quote in it.

**Measure**: the offscreen tests, and the live smoke test, since a real model writes the references.

---

## CP12: The look of the window

**Status**: 🟨

How the whole window looks and scales, after the areas above have their shapes.

**Delivers** (4):

- ✅ The whole window zooms and makes room for the conversation, since 2026-12-09 ([F4.6: Settings view](../features/F4-configuration.md#f46-settings-view)); how Appearance offers it is part of [How Settings look](TODO.md#p2discussion-how-settings-look).
- [Which icons the tips and notices get](TODO.md#p2discussion-which-icons-the-tips-and-notices-get)
- [What the logo looks like](TODO.md#p2discussion-what-the-logo-looks-like)
- ✅ The prototype's README says since 2026-12-08 that the window and the spec are ahead of its pages.

**Exit criteria** (1):

- The maintainer has picked each design on a sheet, and the window shows it.

**Measure**: the offscreen tests, and the frame-time probe.

---

## CP4: The window on a lit screen

**Status**: 🟨, the frame probe, the app's own menus, the light theme and the memory and CPU of the window's two states read on a lit screen on 2026-12-08, through a driven window; the sitting is owed, and no person has worked in the window since it moved to the toolkit's retained views on 2026-12-07

What no offscreen test shows, proven in one sitting with the screen unlocked, once the areas of the window are built and before 0.1 is released: the maintainer works through a list prepared for it, and each thing that breaks becomes an issue.

**Delivers** (5):

- [I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model): the menus, the folder and save dialogs, the light theme, and a reply as it streams.
- The third layer of [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input): a short list the maintainer types by hand with a real input method.
- ✅ The frame probe, `scripts/desktop-frames.sh`: the frame interval on a screen, read on 2026-12-08.
- [I2: A baseline of the four desktop apps](ISSUES.md#i2-a-baseline-of-the-four-desktop-apps): both states with a visible window.
- [How scrolling and folding move](TODO.md#p2discussion-how-scrolling-and-folding-move): the maintainer names what feels wrong, and each motion is then changed.

**Exit criteria** (5):

- Each item of the sitting's list has a result, and each thing that broke is an issue.
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): the frame interval on a screen recorded: ✅ 2026-12-08.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): the frame interval on a screen recorded: ✅ 2026-12-08.
- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): baselines recorded.
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): baselines recorded.

**Measure**: the probes on the screen, which the maintainer's leave opens.

---

## CP13: Judgement and release of 0.1

**Status**: ⬜

The checks of every checkpoint run again, a day of everyday work is carried, and the app is set beside the desktop agent apps people use today. It is the app on a Mac, and Windows and Linux follow in [CP14: Install on Windows and Linux](#cp14-install-on-windows-and-linux).

**Exit criteria** (8):

- **Objectives**
  - [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work): the scripts of [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios) pass.
- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): recorded (`D5.S1`, `D5.S2`).
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): recorded (`D5.S7`).
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): recorded.
- **Constraints**
  - [R1: One binary with no cgo and no web page in its window](GOALS.md#r1-one-binary-with-no-cgo-and-no-web-page-in-its-window)
  - [R5: A Client reaches the harness through its routes alone](GOALS.md#r5-a-client-reaches-the-harness-through-its-routes-alone)
- **Do not hold the release**
  - [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay)

**Measure**: `Tier 3`, which the maintainer starts.

---

## CP14: Install on Windows and Linux

**Status**: ⬜, cut from [CP6: Install and first run](#cp6-install-and-first-run) on 2026-12-07; it follows the harness's CP7: Platforms

The same app on the other two systems the front page names.

**Delivers** (3):

- An install for Windows and one for Linux.
- The window built and its offscreen tests run on Linux and Windows.
- The menus, the names and the keys of each system, which [specs/UIUX.md](../specs/UIUX.md) leaves open.

**Exit criteria** (1):

- **Constraints**
  - [R1: One binary with no cgo and no web page in its window](GOALS.md#r1-one-binary-with-no-cgo-and-no-web-page-in-its-window): on each of the two systems.

**Measure**: `Tier 0` on each system, and the live smoke test once on each.
