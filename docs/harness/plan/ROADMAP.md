# Roadmap

**Current checkpoint**: [CP1: Documents that serve the goal](#cp1-documents-that-serve-the-goal). The checkpoints of the window are in [apps/desktop/plan/ROADMAP.md](../../../apps/desktop/plan/ROADMAP.md).

Each checkpoint is one feature group, area or module, a small step that lands on its own: its checks are written first and seen to fail, its items are built, and it is met when its checks pass and its measure is read ([GOALS.md](GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers)). A checkpoint adds tasks of its group to the light evaluation, so a later change that breaks the group shows in the next light run. The first cut of most groups was built ahead of its checks, so a checkpoint whose group has one is 🟨 and its items are the gaps its features name.

## Now & Next

- **Order (2026-12-03):** Gotato aims to be the benchmark open-source Go-native harness, for people who hand their everyday work to a general-purpose agent and for the developers and teams who embed, extend or deploy it. The checkpoints follow what they need: documents that say so, since every change reads them first; measurement, light before heavy; the harness with their model; the tools of everyday work; durable Sessions; Linux and Windows; the same harness on a server; MCP servers and hot reload; extensions; many agents; the headless command and a Go SDK; and the full comparison last.
- **Measure:** every change runs the light evaluation, its `Tier 0` checks and the tasks it moves against its base, 3 trials a side, recorded with the change; a checkpoint ends with the heavy evaluation where its line says so, proposed with its cost and approved by the maintainer; a release runs the full one, which the maintainer starts.
- **Next:** [CP1: Documents that serve the goal](#cp1-documents-that-serve-the-goal) waits for the maintainer's reading; the image work of [CP5: Tools](#cp5-tools) is done since 2026-12-07, so next is [CP14: Events and notices](#cp14-events-and-notices), which the maintainer opened on 2026-12-04, and then the rest of CP5. An item that comes up is placed in a checkpoint before it is started, and one that waits for a choice of the maintainer is passed over until the choice is made.

---

## Summary

```text
Roadmap
├── 🟨 CP1: Documents that serve the goal — audiences, a supported command, safety, everyday work, every OS
├── ✅ CP2: Light evaluation — Tier 0–1 on every change: the tasks it moves against its base, everyday tasks, every run kept
├── ✅ CP3: Heavy evaluation — Tier 2 at a checkpoint's end: the current main measured; a judge and variants at their first use
├── ✅ CP4: Models and configuration — every wire against a real model, a first reading across models
├── 🟨 CP5: Tools — viewing an image, PDF and office files, changed files, the Scratchpad
├── 🟨 CP6: Sessions and the Daemon — an upgrade beside a running Daemon, messages between Runs, Set Aside
├── 🟨 CP7: Platforms — the harness built and run on Linux and Windows
├── ⬜ CP8: Servers and remote Sessions — the same harness behind HTTPS, a remote Session in the window, a boundary for the shell
├── ⬜ CP9: MCP servers and hot reload — a shared pool, drained on a change, started on first use
├── ⬜ CP10: Extensions — the extension host and the contract of a hook
├── ⬜ CP11: Many agents — sub-agents, messages between Sessions, the timeline of update_session
├── 🟨 CP12: The headless command and a Go SDK — a supported contract for scripts and programs
├── ⬜ CP13: Full evaluation — the task set on several models and beside five agent CLIs
└── 🟨 CP14: Events and notices — what happens outside the model's view, recorded and told to it; taken up on 2026-12-07
```

The window's checkpoints follow some of these: its composer takes images and documents once CP5 reads them, it runs on Linux and Windows once CP7 is met, and its Settings show MCP servers once CP9 is.

---

## CP1: Documents that serve the goal

**Status**: 🟨, the documents rewritten on 2026-12-03; the maintainer's reading is owed

The documents described the harness as one person's daily workbench on a Mac, for code, and were rewritten on 2026-12-03 for the people it serves. Every later checkpoint reads them first, so they are put right before the work they steer. The audiences come in the maintainer's order of 2026-12-03: people who hand everyday work to an agent, Go developers, and teams that run agents on servers.

**Delivers** (6):

- `PROPOSAL.md`: *Who it is for* names the people who hand everyday work to an agent, Go developers and teams on servers, with no row for the maintainer and no "later"; its pains and risks are told from their side.
- `features/F6-headless-command.md` and `GLOSSARY.md`: the headless command is a supported way to use the harness, for scripts and servers, and not a test tool alone.
- `PHILOSOPHY.md`, `features/F3-tools.md` and *Risks* in `PROPOSAL.md`: refusing a prompt per call stays, and a boundary that protects a person who cannot judge a command, or a server nobody watches, is planned.
- `features/F3-tools.md`, `features/F4-configuration.md`, `GLOSSARY.md` and `PHILOSOPHY.md`: everyday work beside code in the stories, a Workspace as any folder of work, the shell and its search as they work on each OS, and images and documents in what the tools plan to take.
- `features/F7-remote-and-extensions.md`, `FEATURES.md` and *What we don't want* in `PROPOSAL.md`: servers and extensions are commitments to their audiences, with no wait for one person's daily work.
- `plan/GOALS.md`: Linux, Windows and a server are named as places the goals are checked, each open until it is measured.

**Exit criteria** (1):

- The documents above say what the front page promises, and the maintainer has read them.

**Measure**: none; documents only.

---

## CP2: Light evaluation

**Status**: ✅ 2026-12-03, met by the first change of a tool it measured: the shell tool's code split by system for [CP7: Platforms](#cp7-platforms), played against its base on 7 tasks, 3 trials a side, all 42 passed, for $0.1523, recorded in `eval/runs/`. It was played after the change had landed, and its runs landed in the next commit.

What every change runs, at no cost or a few cents, so each step shows whether it made the harness better or worse.

**Delivers** (4):

- ✅ The tasks a change moves, played on its base and on itself, 3 trials a side, and every run recorded in `eval/runs/` with the change, as the maintainer chose on 2026-12-03: `gotato-eval changed`.
- ✅ The tasks a branch plays, when it names none, chosen from the files it touched, as `scripts/check-changed.sh` chooses modules.
- ✅ Tasks of everyday work beside those of code in the suite `smoke`: a folder to sort (`sort-downloads`), a document to read (`read-a-lease`), a report to write (`incident-report`).
- ✅ A rule: each checkpoint adds the tasks of its own group to the light evaluation, at the head of this page.

**Exit criteria** (1):

- A change to a tool or to the instruction plays the tasks it moves on its base and on itself, with no person to start it, and the two are read side by side and recorded with the change.

**Measure**: `Tier 0` and `Tier 1`, on every change.

---

## CP3: Heavy evaluation

**Status**: ✅ 2026-12-03, met when the current `main` was measured. The maintainer chose that day to leave the rest to the first change that needs each, since a heavy run answers a question and none of the three had one; the scores of [B1: The task set](GOALS.md#b1-the-task-set) went with them to [CP13: Full evaluation](#cp13-full-evaluation).

What a checkpoint runs at its end, with several trials, so a reading is told apart from noise.

**Delivers** (1):

- ✅ The current `main` measured: the suites `smoke` and `context`, 3 trials each, since [F4.7: The Context by part](../../runtime/FEATURES.md#f47-the-context-by-part) and two changes of compaction came after the kept baseline with no run recorded, and `smoke` took 3 tasks of everyday work. On 2026-12-03 the 6 tasks of `smoke` were played as the head of the platform change, and `ledger-in-steps` 3 times for $0.0609, all passed, both recorded in `eval/runs/`; against the kept baseline no reading of `ledger-in-steps` moved past the spread of the two, and its cost per trial went from $0.0254 to $0.0209.
**Left to their first use** (3):

- [I5: The task set and root /eval/ pipeline](ISSUES.md#i5-the-task-set-and-root-eval-pipeline): a judge, with the first task that needs one, and at the latest in [CP13: Full evaluation](#cp13-full-evaluation).
- [How the Context grows more slowly](TODO.md#p2discussion-how-the-context-grows-more-slowly), read part by part with the first change of the Context.
- Variants read against their base, such as another description of `edit`, with the first change of a tool's description in [CP5: Tools](#cp5-tools).

**Exit criteria** (1):

- The current `main` plays the suites `smoke` and `context`, 3 trials each, recorded in `eval/runs/` and read against the kept baseline.

**Measure**: `Tier 2`, each run proposed with its cost and approved by the maintainer.

---

## CP4: Models and configuration

**Status**: ✅, met on 2026-12-04: the suite `smoke` passed 18 of 18 trials on `anthropic/claude-haiku-5-5` and 17 of 18 on `chatgpt/gpt-6-luna` through a ChatGPT plan, and every task passed at least 2 of its 3 trials on each; the part of O3 for rules and skills is met; `openai-chat-completions` went to [I24: The chat-completions wire has not run against a real model](ISSUES.md#i24-the-chat-completions-wire-has-not-run-against-a-real-model) in [CP13: Full evaluation](#cp13-full-evaluation) that day, as the maintainer has no key of a provider on it

A person brings the model they already pay for, and their rules and skills count at the next Run.

**Delivers** (4):

- ✅ [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider): `anthropic-messages` and `openai-responses` run against a real model, the second since 2026-12-04.
- ✅ A person signs in with a ChatGPT Plus or Pro plan, through OpenAI's sign-in for open-source apps, and its models run on `openai-responses` at the plan's cost, read at the API's rates: built on 2026-12-04 and signed in with a real plan that day; a refusal on OpenAI's page is named beside the address, since it never comes back to the command.
- ✅ [F4.4: Layers](../features/F4-configuration.md#f44-layers): the layers add up as the feature says, which the registry's tests hold.
- ✅ The suite `smoke` on a model of each of the two wires, read side by side as the first reading of `D1.T7`, how a task carries from one model to another, ahead of the task set on several models in [CP13: Full evaluation](#cp13-full-evaluation): on 2026-12-04 the plan's model took 1.6 to 3.5 times the wall time and 1.25 to 4 times the requests of each task, and read a median of 0% to 18% of its prompts from the cache against 56% to 81%, which is OpenAI's side, as [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider) says.

**Left to its first use** (1):

- [I26: A plan request past about 1 MiB may be refused](ISSUES.md#i26-a-plan-request-past-about-1-mib-may-be-refused), with the first Session on a plan whose request passes 1 MiB.

**Exit criteria** (2):

- The suite `smoke` is played once on a model of `anthropic-messages` and of `openai-responses`, and a task that fails on one and passes on the other is named in [ISSUES.md](ISSUES.md).
- **Objectives**
  - [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run): its part of rules and skills, whose test passes since 2026-12-02; its part of MCP servers is [CP9: MCP servers and hot reload](#cp9-mcp-servers-and-hot-reload)'s.

**Measure**: `Tier 0`, and the suite `smoke` once on each of the two wires.

---

## CP5: Tools

**Status**: 🟨, a first cut built ahead of its checks

The tools of everyday work: read what a person hands over, change files they can see, and run commands within a boundary that protects them.

**Delivers** (5):

- ✅ [F3.7: View an image](../features/F3-tools.md#f37-view-an-image): `view` is built since 2026-12-04, and since 2026-12-07 it finds the fine detail of an image and sends it in the same call; every wire carries an image in a tool result, and a model that takes none is told that it cannot see; what a run with two real models left open is in [What a change of model does to an image](TODO.md#p2discussion-what-a-change-of-model-does-to-an-image).
- [I29: What view has not been tried on](ISSUES.md#i29-what-view-has-not-been-tried-on), [I30: A Message holds each image twice](ISSUES.md#i30-a-message-holds-each-image-twice) and [I32: A Context of more than 600 images is refused](ISSUES.md#i32-a-context-of-more-than-600-images-is-refused).
- [F3.8: Read and change a PDF](../features/F3-tools.md#f38-read-and-change-a-pdf), [F3.9: Read and change a Word document](../features/F3-tools.md#f39-read-and-change-a-word-document), [F3.10: Read and change an Excel workbook](../features/F3-tools.md#f310-read-and-change-an-excel-workbook) and [F3.11: Read and change a PowerPoint deck](../features/F3-tools.md#f311-read-and-change-a-powerpoint-deck), each a feature of its own, designed after `view`.
- ✅ [F3.4: Shell](../features/F3-tools.md#f34-shell): a command's result names the files of the Workspace it changed, which the window lists beside a `write`'s, since 2026-12-04.
- [What the Scratchpad leaves open](TODO.md#p2discussion-what-the-scratchpad-leaves-open).

**Exit criteria** (1):

- `Tier 0` tests of the 4 environment tools, `view`, the protocol tools and crash recording pass.

**Measure**: the suites `smoke` and `edit` against the base on each change of a tool or its description; the heavy evaluation of `edit` at the end.

---

## CP6: Sessions and the Daemon

**Status**: 🟨, a first cut built ahead of its checks

A conversation survives a closed window, a crash and an upgrade, and leaves memory when it is idle.

**Delivers** (5):

- The upgrade beside a running Daemon ([F2.3: Session lifecycle, Detach, and zero-downtime upgrade](../features/F2-sessions-and-workspaces.md#f23-session-lifecycle-detach-and-zero-downtime-upgrade)).
- [I23: A message sent between two Runs starts a Run of its own](ISSUES.md#i23-a-message-sent-between-two-runs-starts-a-run-of-its-own).
- [I33: A title the Agent reported is lost when the Daemon stops during the Run](ISSUES.md#i33-a-title-the-agent-reported-is-lost-when-the-daemon-stops-during-the-run).
- [I20: Set Aside may need no warm-Session lease](ISSUES.md#i20-set-aside-may-need-no-warm-session-lease), whose test is in and whose documents are owed.
- [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory), measured.

**Exit criteria** (2):

- **Objectives**
  - [O4: A detached, upgraded, or crashed Session recovers cleanly](GOALS.md#o4-a-detached-upgraded-or-crashed-session-recovers-cleanly)
  - [O5: An idle Session leaves memory and comes back whole](GOALS.md#o5-an-idle-session-leaves-memory-and-comes-back-whole)

**Measure**: `Tier 0` checks that detach, upgrade and kill the Daemon.

---

## CP7: Platforms

**Status**: 🟨, put after [CP6: Sessions and the Daemon](#cp6-sessions-and-the-daemon) by the maintainer on 2026-12-03, as Linux and Windows wait behind the work on macOS; since that day the harness builds for Windows, passes its checks in a Linux container and plays the suite `smoke` there; CI's first run on Windows failed in 8 packages, which [I19](ISSUES.md#i19-the-harness-does-not-build-for-windows-and-nothing-has-run-on-linux) lists, and the job is out of CI until this checkpoint starts

The front page promises one binary on every OS, and the people the harness serves use Linux and Windows as much as macOS.

**Delivers** (2):

- [I19: The harness does not build for Windows, and nothing has run on Linux](ISSUES.md#i19-the-harness-does-not-build-for-windows-and-nothing-has-run-on-linux), also the first step of [F7.3: The harness on a server](../features/F7-remote-and-extensions.md#f73-the-harness-on-a-server).
- [Which shell the shell tool runs on Windows](TODO.md#p2discussion-which-shell-the-shell-tool-runs-on-windows), which the maintainer chooses.

**Exit criteria** (1):

- CI builds the module `harness` with no cgo and runs its tests on Linux and Windows.

**Measure**: `Tier 0` on each system, and the suite `smoke` once on Linux.

---

## CP8: Servers and remote Sessions

**Status**: ⬜; a ChatGPT plan signs in on a server only once OpenAI admits the harness through its interest form for apps hosted remotely

The first promise of the front page: the same harness in the cloud and at a desk, for teams that run agents on servers.

**Delivers** (7):

- [F7.3: The harness on a server](../features/F7-remote-and-extensions.md#f73-the-harness-on-a-server).
- [What bounds the shell tool](TODO.md#p2discussion-what-bounds-the-shell-tool), since a Run on a server goes on with nobody watching it; on 2026-12-04 the maintainer judged the harness not yet at the stage of a sandbox.
- [I28: What the changed files of a command leave out](ISSUES.md#i28-what-the-changed-files-of-a-command-leave-out), with the shell's bounds.
- [F7.1: Local and remote Sessions in one window](../features/F7-remote-and-extensions.md#f71-local-and-remote-sessions-in-one-window).
- [When the file store gives way to SQLite](TODO.md#p2discussion-when-the-file-store-gives-way-to-sqlite).
- The ideas [Tasks that run on a schedule or on an event](TODO.md#p2idea-tasks-that-run-on-a-schedule-or-on-an-event) and [Move a conversation between the desk and a server](TODO.md#p2idea-move-a-conversation-between-the-desk-and-a-server).
- The runtime's idea [Operators see little of an instance](../../runtime/plan/TODO.md#p3idea-operators-see-little-of-an-instance), with the runtime's CP11.

**Exit criteria** (1):

- A server serves the same routes, tools, rules and skills behind HTTPS with authentication, and the window works a Session on it.

**Measure**: `Tier 0` over HTTPS, and the suite `smoke` once against a server.

---

## CP9: MCP servers and hot reload

**Status**: ⬜

The tools a person already has as MCP servers reach every Session through one shared connection each, and a changed configuration counts at the next Run.

**Delivers** (3):

- [F3.5: MCP servers](../features/F3-tools.md#f35-mcp-servers).
- [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run): retired MCP connections drained.
- An MCP server started on first use and stopped after its last lease, as [What shape the extension host takes](TODO.md#p2discussion-what-shape-the-extension-host-takes) describes.

**Exit criteria** (3):

- `Tier 0` tests of the pool and of how it drains a retired connection, written before the pool and seen to fail, pass.
- **Objectives**
  - [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run): its part of MCP servers, a retired connection drained once its last Run ends.
- **Constraints**
  - [R4: One more Session starts no process](GOALS.md#r4-one-more-session-starts-no-process)

**Measure**: a task with an MCP server added to the light evaluation.

---

## CP10: Extensions

**Status**: ⬜

The front page promises pluggable extensions: a developer adds a tool or a hook without forking the harness, and it loads, stops and reloads without a restart.

**Delivers** (2):

- [F7.2: Extensions in Go and UI boundaries](../features/F7-remote-and-extensions.md#f72-extensions-in-go-and-ui-boundaries), with [What shape the extension host takes](TODO.md#p2discussion-what-shape-the-extension-host-takes).
- The contract of a hook the Loop waits on, such as `PreToolUse`, between processes.

**Exit criteria** (1):

- An extension built outside the repository starts on first use, stops after its last lease and reloads at the next Run, with no restart of the Daemon.

**Measure**: `Tier 0`, and the memory of one extension beside the readings of 2026-12-03.

---

## CP11: Many agents

**Status**: ⬜

Sub-agents and helper Sessions share one process and its pools, which is where a light harness pays off most.

**Delivers** (6):

- [F2.9: Multi-agent orchestration](../features/F2-sessions-and-workspaces.md#f29-multi-agent-orchestration), whose tests come before the tools.
- The idea [Read a large file or an image in a fork](TODO.md#p2idea-read-a-large-file-or-an-image-in-a-fork).
- [F3.3: Protocol tools](../features/F3-tools.md#f33-protocol-tools): `spawn_agent`, `send_message` and `read_agent`.
- [F2.8: Self-reporting sessions](../features/F2-sessions-and-workspaces.md#f28-self-reporting-sessions): a lifecycle beyond running and idle, and the timeline of `update_session` once the runtime's [I3](../../runtime/plan/ISSUES.md#i3-support-mid-run-custom-application-events-or-metadata-updates-in-record) persists mid-Run events.
- [F2.6: Many Sessions at once](../features/F2-sessions-and-workspaces.md#f26-many-sessions-at-once), with the pools shared.
- The idea [Agents that watch a conversation in the background](TODO.md#p2idea-agents-that-watch-a-conversation-in-the-background).

**Exit criteria** (2):

- `Tier 0` tests of `spawn_agent`, `send_message` and `read_agent`, written before the tools and seen to fail, pass.
- **Do not hold the release**
  - [M4: Memory for one more Session](GOALS.md#m4-memory-for-one-more-session)

**Measure**: a task of several agents added to the light evaluation (`D2.L4`, `D4.B4`–`D4.B6`).

---

## CP12: The headless command and a Go SDK

**Status**: 🟨, a first cut built ahead of its checks

Developers script the harness from a command and embed it in their programs, so both get a contract.

**Delivers** (3):

- [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out): its flags, and a contract for its output.
- [I31: A failed Run does not say what the provider answered](ISSUES.md#i31-a-failed-run-does-not-say-what-the-provider-answered).
- The idea [The harness as a public Go SDK](TODO.md#p2idea-the-harness-as-a-public-go-sdk).

**Exit criteria** (2):

- **Objectives**
  - [O2: A headless run finishes a task from one command](GOALS.md#o2-a-headless-run-finishes-a-task-from-one-command)
- **Constraints**
  - [R3: Public API of the runtime only](GOALS.md#r3-public-api-of-the-runtime-only)

**Measure**: `Tier 0`.

---

## CP13: Full evaluation

**Status**: ⬜

The numbers that make the harness a benchmark: the whole task set on several models, beside the agent CLIs people use today.

**Delivers** (4):

- [I6: A baseline of the five agent CLIs](ISSUES.md#i6-a-baseline-of-the-five-agent-clis).
- The task set on several models with `pass^3`.
- [I5: The task set and root /eval/ pipeline](ISSUES.md#i5-the-task-set-and-root-eval-pipeline): its judge, for the rubric score `D1.T3`, unless a task needed it before.
- [I24: The chat-completions wire has not run against a real model](ISSUES.md#i24-the-chat-completions-wire-has-not-run-against-a-real-model), with the keys of the models it plays.

**Exit criteria** (7):

- **Benchmarks**
  - [B1: The task set](GOALS.md#b1-the-task-set): its scores (`D1.T1`–`D1.T8`, `D2.L1`–`D2.L3`, `D3.C1`–`D3.C3`) recorded, and beside the five agent CLIs.
- **Comparisons**
  - [C3: Memory of a headless run against agent CLIs](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis): recorded.
- **Constraints**
  - [R2: The harness imports no window](GOALS.md#r2-the-harness-imports-no-window)
  - [R3: Public API of the runtime only](GOALS.md#r3-public-api-of-the-runtime-only)
- **Do not hold the release**
  - [M1: Tokens and cost for a task](GOALS.md#m1-tokens-and-cost-for-a-task)
  - [M2: Time for a task](GOALS.md#m2-time-for-a-task)
  - [M4: Memory for one more Session](GOALS.md#m4-memory-for-one-more-session)

**Measure**: `Tier 3`, which the maintainer starts.

---

## CP14: Events and notices

**Status**: 🟨, opened by the maintainer on 2026-12-04 and taken up on 2026-12-07, when its terms were set and a stopped Run was measured; the inventory is written, and the part that writes notices has a first cut, which sends the one notice the harness had

A model sees only its Context, so what happens outside it, such as a compaction, a change of model or an interruption, is kept in the Record as an Event and told to the model where it needs it.

**Delivers** (5):

- ✅ An inventory of the Events: for each kind, whether the Record keeps it and what of it reaches the Context, written on 2026-12-07 with the kinds of notice beside them ([specs/events-and-notices.md](../specs/events-and-notices.md)); what it leaves open is in [Which events the model is told of](TODO.md#p2discussion-which-events-the-model-is-told-of).
- The gaps the maintainer chooses from the inventory, each told to the model.
- 🟨 The part of the harness that writes notices, with its table of notices: what triggers each, an Event or a condition, and its text. A first cut of 2026-12-07 holds the table and sends the notice of a change of model (`harness/postoffice`); a test holds the inventory to the table and to the Events of the code; it reads no Event yet.
- A Run the person stopped, told in a notice that the Run's end as canceled triggers, as the maintainer chose on 2026-12-07.
- ✅ A change of model, told in a notice since 2026-12-04 ([F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)).

**Exit criteria** (1):

- Every kind of Event is in the inventory, and each gap is closed or left with its reason.

**Measure**: `Tier 0`, and a conversation with a real model for each event told.
