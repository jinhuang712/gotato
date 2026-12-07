# Roadmap

**Current checkpoint**: [CP2: Documents that serve the goal](#cp2-documents-that-serve-the-goal). [CP1: A proof of concept](#cp1-a-proof-of-concept) is met. The checkpoints of the harness are in [docs/harness/plan/ROADMAP.md](../../../docs/harness/plan/ROADMAP.md).

Each checkpoint is one feature group or area of the window, a small step that lands on its own: its checks are written first and seen to fail, its items are built, and it is met when its checks pass and its measure is read ([GOALS.md](../../../docs/harness/plan/GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers)). The first cut of most groups was built ahead of its checks, so a checkpoint whose group has one is 🟨 and its items are the gaps its features name.

## Now & Next

- **Order (2026-12-03):** Gotato Desktop is how a person who is not a developer hands everyday work to an agent: a folder to sort, a document to read, a report to write, a script to run. The checkpoints follow what that person needs: documents that say so; checks and measures of the window, light before heavy; a conversation that reads well; an app that installs and starts on their system; a composer that takes their files; tool calls they can follow and stop; Sessions and folders; what the model sees and costs; Settings; the look of the window; and the release of 0.1 last.
- **Design waits for logic (2026-12-02):** a discussion that designs a part of the window is taken after the harness logic its checkpoint rests on, one at a time and in its order.
- **Toolkit (2026-12-07):** the window is drawn with the retained views of MyGo `v1.0.0-beta.2`, since 1.0 keeps nothing of the views it was built on; what the move left open is [I24: What the move to the toolkit's 1.0 beta left open](ISSUES.md#i24-what-the-move-to-the-toolkits-10-beta-left-open).
- **Measure:** every change to the window runs its offscreen tests and, after a change to the instruction, a tool, the Context or the stream, the live smoke test; a checkpoint ends with the measures its line names; the release runs the comparisons.
- **Next:** [CP2: Documents that serve the goal](#cp2-documents-that-serve-the-goal), then [CP3: Checks of the window](#cp3-checks-of-the-window). An item that comes up is placed in a checkpoint before it is started.

---

## Summary

```text
Roadmap
├── ✅ CP1: A proof of concept — one window on one Session with a real model
├── 🟨 CP2: Documents that serve the goal — a person who is not a developer, every OS, a safe default
├── 🟨 CP3: Checks of the window — offscreen tests, scripts of everyday work, the failures of a day
├── ⬜ CP4: Measures of the window — frame time, a long stay, the four desktop apps beside it
├── 🟨 CP5: Conversation — streaming, selection, long conversations, links that open
├── ⬜ CP6: Install and first run — on macOS, Windows and Linux, a key added or a ChatGPT plan signed in
├── 🟨 CP7: Composer — input methods, several lines, images and documents
├── 🟨 CP8: Tool calls, progress, and control of a Run — cards, progress, Steer, Interrupt and Stop
├── 🟨 CP9: Sessions and folders — the list, a quick Session, the folder a conversation works in
├── 🟨 CP10: Inspection — what a request holds, compactions, usage and cost, the overview
├── 🟨 CP11: Settings — an MCP page, rules and skills edited in the window
├── ⬜ CP12: The look of the window — zoom, Appearance, the logo, the prototype pages
└── ⬜ CP13: Judgement and release of 0.1 — a day of everyday work, beside the desktop agent apps
```

Some checkpoints follow the harness's: [CP6: Install and first run](#cp6-install-and-first-run) its CP7: Platforms, [CP7: Composer](#cp7-composer) its CP5: Tools, and [CP11: Settings](#cp11-settings) its CP9: MCP servers and hot reload.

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

**Status**: 🟨, the documents rewritten on 2026-12-03; the maintainer's reading is owed

The documents of the app described one person's all-day workbench on a Mac, and were rewritten on 2026-12-03 for the people it serves. Every later checkpoint reads them first, so they are put right before the work they steer.

**Delivers** (5):

- `README.md`: the app opens with who it serves and what they get done, says what a person gains in plain words, and leads with installing the app and adding a key in Settings.
- `plan/GOALS.md`: [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work) as everyday work by a person who is not a developer, wants for a first run and for documents and images, Windows and Linux as places the goals are checked, and comparisons that include general desktop assistants.
- `specs/UIUX.md`: no prompt per tool call, beside a safe default the person can rely on, and menus, names and keys for each OS.
- `features/`: stories of everyday work beside those of code, the folder a conversation works in, and inspection told in plain words first.
- `specs/ARCHITECTURE.md`: the window's tests on every OS, or the gap recorded.

**Exit criteria** (1):

- The documents above say what the front page promises, and the maintainer has read them.

**Measure**: none; documents only.

---

## CP3: Checks of the window

**Status**: 🟨, the offscreen tests and the live smoke test run

What every change to the window runs, at no cost or a cent, so each step shows whether the window got better or worse.

**Delivers** (5):

- [I24: What the move to the toolkit's 1.0 beta left open](ISSUES.md#i24-what-the-move-to-the-toolkits-10-beta-left-open), first, since the checks are written against the toolkit the window stays on.
- [I25: A frame while a reply streams costs 7 times what it did before the toolkit move](ISSUES.md#i25-a-frame-while-a-reply-streams-costs-7-times-what-it-did-before-the-toolkit-move), which the same move brought.
- [I4: Offscreen tests of the conversation window](ISSUES.md#i4-offscreen-tests-of-the-conversation-window)
- [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios), written from everyday work and not only from code.
- [I9: A set of daily failures](ISSUES.md#i9-a-set-of-daily-failures)

**Exit criteria** (4):

- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input): check runs.
  - [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work): scenarios written.
- **Constraints**
  - [R1: One binary with no cgo and no webview](GOALS.md#r1-one-binary-with-no-cgo-and-no-webview): check runs.
  - [R5: A Client reaches the harness through its routes alone](GOALS.md#r5-a-client-reaches-the-harness-through-its-routes-alone): check runs.

**Measure**: `Tier 0` on every change, and the live smoke test after a change to the instruction, a tool, the Context or the stream.

---

## CP4: Measures of the window

**Status**: ⬜

What a checkpoint of the window reads at its end, and the first readings of the desktop agent apps beside it, so no limit is set before a baseline exists.

**Delivers** (3):

- [I3: A frame-time probe](ISSUES.md#i3-a-frame-time-probe)
- [I10: A measurement of a long stay](ISSUES.md#i10-a-measurement-of-a-long-stay)
- [I2: A baseline of the four desktop apps](ISSUES.md#i2-a-baseline-of-the-four-desktop-apps)

**Exit criteria** (5):

- **Measures**
  - [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay): probe runs.
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): probe runs.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): probe runs.
- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): baselines recorded.
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): baselines recorded.

**Measure**: the probes, at a checkpoint's end; a run on the screen only with the maintainer's leave.

---

## CP5: Conversation

**Status**: 🟨, a first cut built ahead of its checks

A reply reads well while it streams, any text in it can be copied, a long conversation stays smooth, and a link or a path opens.

**Delivers** (9):

- [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies), [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy) and [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- [I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model)
- [I18: A link or a path in the conversation cannot be clicked](ISSUES.md#i18-a-link-or-a-path-in-the-conversation-cannot-be-clicked)
- [I22: The window folds the progress when a Run settles](ISSUES.md#i22-the-window-folds-the-progress-when-a-run-settles)
- [How the conversation window looks](TODO.md#p2discussion-how-the-conversation-window-looks)
- [How a person moves through a long conversation](TODO.md#p2discussion-how-a-person-moves-through-a-long-conversation)
- [How scrolling and folding move](TODO.md#p2discussion-how-scrolling-and-folding-move)

**Exit criteria** (2):

- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): recorded.

**Measure**: the offscreen tests on every change, and the frame-time probe at the end.

---

## CP6: Install and first run

**Status**: ⬜

A person who is not a developer installs the app on macOS, Windows or Linux, adds a key in Settings or signs in with a ChatGPT plan, and gets a first reply, with no file to edit and no command to type. It follows the harness's CP7: Platforms.

**Delivers** (4):

- An install for each system, beside the macOS app that `scripts/desktop-app.sh` builds.
- A first start that leads to Settings → Models when no key is set.
- The sign-in with a ChatGPT plan, which the harness has since 2026-12-04, as OpenAI asks of an app that uses a plan: a button **Continue with ChatGPT** at the first start beside adding a key, the words **Using ChatGPT plan** by the model selector, and a welcome shown at the first sign-in alone.
- The window built and its offscreen tests run on Linux and Windows.

**Exit criteria** (1):

- **Constraints**
  - [R1: One binary with no cgo and no webview](GOALS.md#r1-one-binary-with-no-cgo-and-no-webview): on each of the three systems.

**Measure**: `Tier 0` on each system, and the live smoke test once on each.

---

## CP7: Composer

**Status**: 🟨, a first cut built ahead of its checks

A person types in their own language, writes several lines, and hands over an image or a document with the message. The documents and images follow the harness's CP5: Tools, which reads them.

**Delivers** (2):

- [F1.3: Composer](../features/F1-conversation.md#f13-composer): [F1.3.1: Input methods](../features/F1-conversation.md#f131-input-methods), [F1.3.2: Several lines](../features/F1-conversation.md#f132-several-lines) and [F1.3.3: Paste an image or a file](../features/F1-conversation.md#f133-paste-an-image-or-a-file).
- [What quoting covers](TODO.md#p2discussion-what-quoting-covers)

**Exit criteria** (1):

- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input)

**Measure**: the offscreen tests, and a script of [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios) that hands over a document.

---

## CP8: Tool calls, progress, and control of a Run

**Status**: 🟨, a first cut built ahead of its checks

A person sees what the Agent did and what came back, follows its progress, and changes its course or ends it at any moment.

**Delivers** (4):

- [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
- [F1.6: Control a Run in flight](../features/F1-conversation.md#f16-control-a-run-in-flight)
- [F1.7: Live progress](../features/F1-conversation.md#f17-live-progress)
- The idea [A tool that prints a text into the conversation as it is](TODO.md#p2idea-a-tool-that-prints-a-text-into-the-conversation-as-it-is)

**Exit criteria** (1):

- The scripts of [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios) that cover tool cards, progress, Steer, Interrupt and Stop pass.

**Measure**: the offscreen tests, and the live smoke test.

---

## CP9: Sessions and folders

**Status**: 🟨, a first cut built ahead of its checks

A person keeps many conversations, starts a small one in one step, finds an old one, and works in the folder they choose.

**Delivers** (6):

- [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list)
- [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job), with [How a quick Session for a small job starts](TODO.md#p2discussion-how-a-quick-session-for-a-small-job-starts).
- [I15: The window keeps every conversation it opened](ISSUES.md#i15-the-window-keeps-every-conversation-it-opened)
- [What a Workspace is, and how the left sidebar shows it](TODO.md#p2discussion-what-a-workspace-is-and-how-the-left-sidebar-shows-it)
- [What a global search finds](TODO.md#p2discussion-what-a-global-search-finds)
- Sessions that leave memory and come back whole, through the harness's CP6: Sessions and the Daemon.

**Exit criteria** (1):

- **Measures**
  - [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay): recorded.

**Measure**: the offscreen tests, and the long stay at the end.

---

## CP10: Inspection

**Status**: 🟨, a first cut built ahead of its checks

A person sees in plain words what the model sees and what it costs, and a developer opens the detail behind it. The parts of the Context come from the runtime's [F4.7: The Context by part](../../../docs/runtime/FEATURES.md#f47-the-context-by-part).

**Delivers** (5):

- [F5.1: What a request holds](../features/F5-inspection.md#f51-what-a-request-holds), with the parts by group.
- [F5.2: Compactions](../features/F5-inspection.md#f52-compactions)
- [F5.3: Usage and cost](../features/F5-inspection.md#f53-usage-and-cost)
- [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress), with MCP servers and sub-agents once the harness has them.
- [What the right sidebar and a status bar show](TODO.md#p2discussion-what-the-right-sidebar-and-a-status-bar-show)

**Exit criteria** (1):

- The Overview and the context ring match the inspection, the resource ledger and the usage that the harness reports for a test Session.

**Measure**: the offscreen tests.

---

## CP11: Settings

**Status**: 🟨, a first cut built ahead of its checks

A person changes what the agent may use without editing a file by hand. The MCP page follows the harness's CP9: MCP servers and hot reload.

**Delivers** (2):

- [F4.6: Settings view](../features/F4-configuration.md#f46-settings-view): an MCP page.
- Rules and skills read and changed in the window, with the folder on disk still one click away.

**Exit criteria** (1):

- **Objectives**
  - [O3: A changed configuration counts at the next Run](../../../docs/harness/plan/GOALS.md#o3-a-changed-configuration-counts-at-the-next-run): a change made in Settings.

**Measure**: the offscreen tests.

---

## CP12: The look of the window

**Status**: ⬜

How the whole window looks and scales, after the areas above have their shapes.

**Delivers** (3):

- [How the window zooms, and what Appearance holds](TODO.md#p2discussion-how-the-window-zooms-and-what-appearance-holds)
- [What the logo looks like](TODO.md#p2discussion-what-the-logo-looks-like)
- [I13: The prototype pages are behind the window](ISSUES.md#i13-the-prototype-pages-are-behind-the-window)

**Exit criteria** (1):

- The maintainer has picked each design on a sheet, and the window and the prototype pages show it.

**Measure**: the offscreen tests, and the frame-time probe.

---

## CP13: Judgement and release of 0.1

**Status**: ⬜

The checks of every checkpoint run again, a day of everyday work is carried, and the app is set beside the desktop agent apps people use today.

**Exit criteria** (8):

- **Objectives**
  - [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work)
- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): recorded (`D5.S1`, `D5.S2`).
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): recorded (`D5.S7`).
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): recorded.
- **Constraints**
  - [R1: One binary with no cgo and no webview](GOALS.md#r1-one-binary-with-no-cgo-and-no-webview)
  - [R5: A Client reaches the harness through its routes alone](GOALS.md#r5-a-client-reaches-the-harness-through-its-routes-alone)
- **Do not hold the release**
  - [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay)

**Measure**: `Tier 3`, which the maintainer starts.
