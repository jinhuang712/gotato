# Roadmap

**Current checkpoints**: `CP2` and `CP4`, whose first cut is on `main`. [CP1: A proof of concept](#cp1-a-proof-of-concept) is met. The first cut is checked with fake models, offscreen tests, a live smoke test and one scripted run of the real window with a real model, and no checkpoint after `CP1` is met: each still owes its acceptance checks, its baselines in their stated form, and its judgement. The checkpoints of the harness, `CP3`, `CP4.2` and `CP5`, are in [docs/harness/plan/ROADMAP.md](../../../docs/harness/plan/ROADMAP.md).

Every checkpoint follows the same shape: build its acceptance checks first and see them fail, build its features, then run those checks plus the applicable `/eval/` tier to judge it ([../../../docs/harness/plan/GOALS.md](../../../docs/harness/plan/GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers)).

## Now & Next

- **Met (`✅ CP1`):** all 5 criteria, the last on 2026-11-30, when the maintainer opened the app on screen with a real model.
- **Built ahead of its checks (`🟨 CP2`, `🟨 CP4`):** the window as a Client of the Daemon, tool cards, progress, the queue, the Overview pane and the Settings view. Its checks are offscreen window tests and one end-to-end test; [FEATURES.md](../FEATURES.md) names the gap of each item.
- **Next, by stage (2026-12-03):** all work follows the nine stages of the root `ROADMAP.md`, where daily use leads: the maintainer works in this app every day, and what stops that work comes first. Every item that designs or redesigns a part of the window waits for stage 6. The app's items, by stage:
  - **1. Use it every day:** [I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model), which the first day on a lit screen closes.
  - **2. Clear what stops daily work:** [I22: The window folds the progress when a Run settles](ISSUES.md#i22-the-window-folds-the-progress-when-a-run-settles), [I18: A link or a path in the conversation cannot be clicked](ISSUES.md#i18-a-link-or-a-path-in-the-conversation-cannot-be-clicked), [I14: An idle window builds its whole view at each blink of the caret](ISSUES.md#i14-an-idle-window-builds-its-whole-view-at-each-blink-of-the-caret) and [I15: The window keeps every conversation it opened](ISSUES.md#i15-the-window-keeps-every-conversation-it-opened), then what the log of the days adds.
  - **3. Check against real days:** [CP4.1: Acceptance for daily use](#cp41-acceptance-for-daily-use), its scripts written from the days, then [CP2.1: Acceptance for the window](#cp21-acceptance-for-the-window).
  - **4. Finish what 0.1 owes:** [CP4.3: Tool calls, progress, and control of a Run](#cp43-tool-calls-progress-and-control-of-a-run) and [CP4.4: Inspection](#cp44-inspection), with the harness's MCP pool and sub-agents.
  - **6. Design the window:** the discussions of [TODO.md](TODO.md#design-of-the-window), one at a time and in their order, then [I13: The prototype pages are behind the window](ISSUES.md#i13-the-prototype-pages-are-behind-the-window), [CP2.2: Conversation shell](#cp22-conversation-shell) and [CP2.3: Composer](#cp23-composer).
  - **7. Judge and release Gotato Desktop 0.1:** [CP2.4: Judgement of the window](#cp24-judgement-of-the-window) and [CP4.5: Judgement of daily use](#cp45-judgement-of-daily-use), which a working day closes.

---

## Summary

```text
Roadmap
├── ✅ CP1: A proof of concept — one window on one Session with a real model
├── 🟨 CP2: The native window holds a conversation — the toolkit passes or gets fixed
│   ├── ⬜ CP2.1: Acceptance for the window — the checks, built first
│   ├── ⬜ CP2.2: Conversation shell — streaming, selection, and long conversations
│   ├── ⬜ CP2.3: Composer — input methods, several lines, paste, inline model/effort
│   └── ⬜ CP2.4: Judgement of the window — the same checks, run again
└── 🟨 CP4: The daily tool, 0.1 — Client–Daemon separation, Multi-Agent, and a day of work
    ├── ⬜ CP4.1: Acceptance for daily use — Client–Daemon, crash, Set Aside & daily scenarios
    ├── ⬜ CP4.3: Tool calls, progress, and control of a Run — inline cards, ProgressView, Steer/Interrupt/Stop
    ├── ⬜ CP4.4: Inspection — Composer ContextRing, Overview sidebar, exact cost & compactions
    └── ⬜ CP4.5: Judgement of daily use — Tier 0–3 gates & a working day
```

CP2 does not depend on CP3, the harness's checkpoint, and CP4 joins both.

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

## CP2: The native window holds a conversation

**Status**: 🟨, a first cut built ahead of its checks

Proves that pure-Go native UI can carry an entire workday conversation cleanly without falling back to a webview. Failing UI behavior is fixed in `window/` or MyGo until every check passes.

**Exit criteria** (4):

- **Sub-checkpoints**
  - [CP2.1: Acceptance for the window](#cp21-acceptance-for-the-window) is met.
  - [CP2.2: Conversation shell](#cp22-conversation-shell) is met.
  - [CP2.3: Composer](#cp23-composer) is met.
  - [CP2.4: Judgement of the window](#cp24-judgement-of-the-window) is met.

---

### CP2.1: Acceptance for the window

**Status**: ⬜

Builds every `Tier 0` window check before feature work and sees them fail on an empty shell.

**Delivers** (3):

- [I2: A baseline of the four desktop apps](ISSUES.md#i2-a-baseline-of-the-four-desktop-apps)
- [I3: A frame-time probe](ISSUES.md#i3-a-frame-time-probe)
- [I4: Offscreen tests of the conversation window](ISSUES.md#i4-offscreen-tests-of-the-conversation-window)

**Exit criteria** (7):

- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): baselines recorded.
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): baselines recorded.
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): probe runs.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): probe runs.
- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input): check runs.
- **Constraints**
  - [R1: One binary with no cgo and no webview](GOALS.md#r1-one-binary-with-no-cgo-and-no-webview): check runs.
  - [R3: Public API of the runtime only](../../../docs/harness/plan/GOALS.md#r3-public-api-of-the-runtime-only): check runs.

---

### CP2.2: Conversation shell

**Status**: ⬜

Builds the centered reading column, Markdown streaming, selection, and 1,000-message virtualization on Gotato's core with a fake model.

**Delivers** (3):

- [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
- [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy)
- [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)

**Exit criteria** (2):

- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): recorded.

Open: [How the conversation window looks](TODO.md#p2discussion-how-the-conversation-window-looks) (wireframe baseline in [specs/UIUX.md](../specs/UIUX.md) and [prototype/](../prototype/README.md)).

---

### CP2.3: Composer

**Status**: ⬜

Builds the floating Composer card with 1–8 line auto-grow, Chinese IME safety, attachments, and inline `ModelSelector`.

**Delivers** (1):

- [F1.3: Composer](../features/F1-conversation.md#f13-composer)

**Exit criteria** (1):

- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input)

---

### CP2.4: Judgement of the window

**Status**: ⬜

Runs every window check again and records Gotato Desktop against desktop app baselines.

**Exit criteria** (7):

- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): recorded.
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): recorded.
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): recorded.
- **Objectives**
  - [O1: The composer takes Chinese input](GOALS.md#o1-the-composer-takes-chinese-input)
- **Constraints**
  - [R1: One binary with no cgo and no webview](GOALS.md#r1-one-binary-with-no-cgo-and-no-webview)
  - [R3: Public API of the runtime only](../../../docs/harness/plan/GOALS.md#r3-public-api-of-the-runtime-only)

---

## CP4: The daily tool, 0.1

**Status**: 🟨, a first cut built ahead of its checks

Joins the native window Client and the decoupled Daemon cluster into Gotato Desktop 0.1 for daily work.

**Exit criteria** (5):

- **Sub-checkpoints**
  - [CP4.1: Acceptance for daily use](#cp41-acceptance-for-daily-use) is met.
  - [CP4.2: Sessions, Client Daemon, and Multi-Agent](../../../docs/harness/plan/ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent) is met.
  - [CP4.3: Tool calls, progress, and control of a Run](#cp43-tool-calls-progress-and-control-of-a-run) is met.
  - [CP4.4: Inspection](#cp44-inspection) is met.
  - [CP4.5: Judgement of daily use](#cp45-judgement-of-daily-use) is met.

---

### CP4.1: Acceptance for daily use

**Status**: ⬜

Writes end-to-end daily, failure, upgrade, `Set Aside`, and multi-agent scripts before wiring the daily workbench.

**Delivers** (3):

- [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios)
- [I9: A set of daily failures](ISSUES.md#i9-a-set-of-daily-failures)
- [I10: A measurement of a long stay](ISSUES.md#i10-a-measurement-of-a-long-stay)

**Exit criteria** (3):

- **Objectives**
  - [O4: A detached, upgraded, or crashed Session recovers cleanly](../../../docs/harness/plan/GOALS.md#o4-a-detached-upgraded-or-crashed-session-recovers-cleanly): `Tier 0` checks run and fail prior to implementation.
  - [O5: An idle Session leaves memory and comes back whole](../../../docs/harness/plan/GOALS.md#o5-an-idle-session-leaves-memory-and-comes-back-whole): `Tier 0` check runs and fails prior to implementation.
  - [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work): scenarios written.

Open: the scenarios of [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios).

---

### CP4.3: Tool calls, progress, and control of a Run

**Status**: ⬜

Shows collapsible inline tool call cards and live `ProgressView` inside the main conversation window, paired with non-blocking `Steer`, `Interrupt`, and `Stop` controls in the Composer.

**Delivers** (3):

- [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
- [F1.6: Control a Run in flight](../features/F1-conversation.md#f16-control-a-run-in-flight)
- [F1.7: Live progress](../features/F1-conversation.md#f17-live-progress)

**Exit criteria** (1):

- The scripts of [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios) covering tool cards, `ProgressView`, Steer, Interrupt, and Stop pass.

---

### CP4.4: Inspection

**Status**: ⬜

Surfaces Context occupancy (`ContextRing` in Composer footer), Compactions, exact Turn/Session token & cost breakdowns, and the 7-section right `Overview` sidebar (`Context`, `Changed files`, `Files`, `Skills`, `MCP servers`, `Sub-agents`, `Background tasks`). The parts of the Context come from the runtime's [F4.7: The Context by part](../../../docs/runtime/FEATURES.md#f47-the-context-by-part), built on 2026-12-03.

**Delivers** (4):

- [F5.1: What a request holds](../features/F5-inspection.md#f51-what-a-request-holds)
- [F5.2: Compactions](../features/F5-inspection.md#f52-compactions)
- [F5.3: Usage and cost](../features/F5-inspection.md#f53-usage-and-cost)
- [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress)

**Exit criteria** (1):

- The `Overview` sidebar and `ContextRing` match the exact inspection, resource ledger, and usage data reported by Gotato and the Daemon for a test Session.

---

### CP4.5: Judgement of daily use

**Status**: ⬜

Runs all `Tier 0` checks and authorized `Tier 1`–`Tier 3` `/eval/` evaluations across the complete v0.1 tool.

**Exit criteria** (6):

- **Objectives**
  - [O6: Gotato Desktop carries a day of work](GOALS.md#o6-gotato-desktop-carries-a-day-of-work)
- **Comparisons**
  - [C1: Memory against desktop agent apps](GOALS.md#c1-memory-against-desktop-agent-apps): recorded (`D5.S1`, `D5.S2`).
  - [C2: Idle CPU against desktop agent apps](GOALS.md#c2-idle-cpu-against-desktop-agent-apps): recorded (`D5.S7`).
- **Measures**
  - [M5: Frame time while a reply streams](GOALS.md#m5-frame-time-while-a-reply-streams): recorded.
  - [M6: Frame time while a long conversation scrolls](GOALS.md#m6-frame-time-while-a-long-conversation-scrolls): recorded.
- **Do not hold the release**
  - [M3: Memory over a long stay](GOALS.md#m3-memory-over-a-long-stay)
