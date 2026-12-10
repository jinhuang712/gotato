# Roadmap

**Current checkpoint**: [CP1: Documents that serve the goal](#cp1-documents-that-serve-the-goal). The checkpoints of the window are in [apps/desktop/plan/ROADMAP.md](../../../apps/desktop/plan/ROADMAP.md).

Each checkpoint is one feature group, area or module, or one step of a group, a small step that lands on its own: its checks are written first and seen to fail, its items are built, and it is met when its checks pass and its measure is read ([GOALS.md](GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers)). A checkpoint adds tasks of its group to the light evaluation, so a later change that breaks the group shows in the next light run. The first cut of most groups was built ahead of its checks, so a checkpoint whose group has one is 🟨 and its items are the gaps its features name. A bug is fixed with the checkpoint of the feature it breaks; what only the means of a later checkpoint can mend is written in the feature as a limit, and waits for them. The checkpoints stand in the order they are taken: a number names a checkpoint and says nothing of its place.

## Now & Next

- **Order (2026-12-03):** Gotato aims to be the benchmark open-source Go-native harness, for people who hand their everyday work to a general-purpose agent and for the developers and teams who embed, extend or deploy it. The checkpoints follow what they need, in the order the maintainer set on 2026-12-07: to the MVP, what every agent harness does; after it, what the agent tools beside the harness do not do; then a tool for the web and MCP servers, which most of them have; and in the mid and long term, Linux and Windows, the same harness on a server, extensions with their hot reload, many agents, and the full comparison.
- **MVP (2026-12-07):** the first line to reach, as the maintainer set it, is a harness that does what the agent tools it is read beside all do (Claude Code, Codex CLI, opencode and pi): it runs on a person's own model, reads and changes files, runs commands, follows rules and skills, keeps its Sessions, goes back to an earlier message of one, and is driven by a command with no window. Of these, [CP12: The headless command](#cp12-the-headless-command) and [CP6: Sessions and the Daemon](#cp6-sessions-and-the-daemon), whose way back to an earlier message was the last part not built, are met since 2026-12-08, so every part of the MVP is built. What the harness already does and those tools do not, such as a Run that outlives its window and a dozen Sessions in one process, is shown with the MVP and adds no work to it. A tool for the web, a way back from what the Agent changed, MCP servers, extensions with their hot reload, and many agents are not part of it.
- **Measure:** every change runs the light evaluation, its `Tier 0` checks and the tasks it moves against its base, 3 trials a side, recorded with the change; a checkpoint ends with the heavy evaluation where its line says so, proposed with its cost and approved by the maintainer; a release runs the full one, which the maintainer starts.
- **Next:** [CP1: Documents that serve the goal](#cp1-documents-that-serve-the-goal) waits for the maintainer's reading; the image work of [CP5: Tools](#cp5-tools) is done since 2026-12-07, and [CP14: Events and notices](#cp14-events-and-notices), [CP6: Sessions and the Daemon](#cp6-sessions-and-the-daemon) and [CP12: The headless command](#cp12-the-headless-command) are met since 2026-12-08, as is [CP15: Upgrades and idle Sessions](#cp15-upgrades-and-idle-sessions), the first after the MVP, and [CP17: The web](#cp17-the-web), which the maintainer took next, so next is the rest of CP5, then [CP16: PDF and office files](#cp16-pdf-and-office-files), to which the maintainer gave a low priority on 2026-12-08; [CP18: A way back](#cp18-a-way-back) was put off that day, to the mid and long term. The release of the window's 0.1 waits for neither. An item that comes up is placed in a checkpoint before it is started, and one that waits for a choice of the maintainer is passed over until the choice is made.

---

## Summary

```text
Roadmap
├── To the MVP — what every agent harness does
│   ├── 🟨 CP1: Documents that serve the goal — audiences, a supported command, safety, everyday work, every OS
│   ├── ✅ CP2: Light evaluation — Tier 0–1 on every change: the tasks it moves against its base, everyday tasks, every run kept
│   ├── ✅ CP3: Heavy evaluation — Tier 2 at a checkpoint's end: the current main measured; a judge and variants at their first use
│   ├── ✅ CP4: Models and configuration — every wire against a real model, a first reading across models
│   ├── ✅ CP14: Events and notices — what happens outside the model's view, recorded and told to it
│   ├── 🟨 CP5: Tools — files, commands and images; what view has not been tried on
│   ├── ✅ CP6: Sessions and the Daemon — a closed window and a crash; a title kept, a way back to an earlier message, a search
│   └── ✅ CP12: The headless command — a Client of the Daemon, with its flags and a contract for its output
├── After the MVP — what the agent tools beside it do not do
│   ├── ✅ CP15: Upgrades and idle Sessions — an upgrade in the middle of a Run; an idle Session leaves memory
│   ├── ✅ CP19: Named Workspaces — several folders bound together, with rules, skills and plugins that every conversation in it carries
│   └── ⬜ CP16: PDF and office files — a PDF, a Word document, an Excel workbook, a PowerPoint deck
├── After the MVP — what most of them do
│   ├── ✅ CP17: The web — a search and a page read, with no setup, and a search service of one's own
│   └── 🟨 CP9: MCP servers — a shared pool, each server started on first use
└── Mid and long term
    ├── 🟨 CP7: Platforms — the harness built and run on Linux and Windows
    ├── ⬜ CP18: A way back — the files of a folder as they were before the Agent changed them
    ├── ⬜ CP8: Servers and remote Sessions — the same harness behind HTTPS, a remote Session in the window, a boundary for the shell
    ├── ⬜ CP10: Extensions — the extension host, the contract of a hook, and hot reload
    ├── ⬜ CP11: Many agents — sub-agents, messages between Sessions, the timeline of update_session
    └── ⬜ CP13: Full evaluation — the task set on several models and beside five agent CLIs
```

The window's checkpoints follow some of these: its composer takes images once CP5 reads them, it runs on Linux and Windows once CP7 is met, and its Settings show MCP servers once CP9 is.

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

**Delivers** (5):

- ✅ [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider): `anthropic-messages` and `openai-responses` run against a real model, the second since 2026-12-04.
- ✅ A person signs in with a ChatGPT Plus or Pro plan, through OpenAI's sign-in for open-source apps, and its models run on `openai-responses` at the plan's cost, read at the API's rates: built on 2026-12-04 and signed in with a real plan that day; a refusal on OpenAI's page is named beside the address, since it never comes back to the command.
- ✅ [F4.4: Layers](../features/F4-configuration.md#f44-layers): the layers add up as the feature says, which the registry's tests hold.
- ✅ The suite `smoke` on a model of each of the two wires, read side by side as the first reading of `D1.T7`, how a task carries from one model to another, ahead of the task set on several models in [CP13: Full evaluation](#cp13-full-evaluation): on 2026-12-04 the plan's model took 1.6 to 3.5 times the wall time and 1.25 to 4 times the requests of each task, and read a median of 0% to 18% of its prompts from the cache against 56% to 81%, which is OpenAI's side, as [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider) says.
- ✅ The models file keeps to what it states ([F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)), mended on 2026-12-08: a fact stated for a model while the Daemon runs counts at the next Run, where a model already in use kept what it was built on; a key that names nothing the file states and a model's unknown wire are problems, where both were left out in silence; and the headless command prints the problems. Played with a real model: a provider of the person's own refused a request after a compaction, the fact was stated in the file, and the next prompt was answered.

**Left to its first use** (1):

- [I26: A plan request past about 1 MiB may be refused](ISSUES.md#i26-a-plan-request-past-about-1-mib-may-be-refused), with the first Session on a plan whose request passes 1 MiB.

**Exit criteria** (2):

- The suite `smoke` is played once on a model of `anthropic-messages` and of `openai-responses`, and a task that fails on one and passes on the other is named in [ISSUES.md](ISSUES.md).
- **Objectives**
  - [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run): its part of rules and skills, whose test passes since 2026-12-02; its part of MCP servers is [CP10: Extensions](#cp10-extensions)'s.

**Measure**: `Tier 0`, and the suite `smoke` once on each of the two wires.

---

## CP14: Events and notices

**Status**: ✅ 2026-12-08, opened by the maintainer on 2026-12-04: the inventory holds every kind of Event, and each gap the maintainer chose is told; a change of effort is told to no model, since it has nothing to know of it

A model sees only its Context, so what happens outside it, such as a compaction, a change of model or an interruption, is kept in the Record as an Event and told to the model where it needs it.

**Delivers** (12):

- ✅ An inventory of the Events: for each kind, whether the Record keeps it and what of it reaches the Context, written on 2026-12-07 with the kinds of notice beside them ([specs/events-and-notices.md](../specs/events-and-notices.md)); what it leaves open is in [Which events the model is told of](TODO.md#p2discussion-which-events-the-model-is-told-of).
- ✅ The gaps the maintainer chose from the inventory, each told to the model: a stopped Run, a call and a reply it cut, a change of model, and since 2026-12-08 a changed rule file and a changed skill that the model had loaded, tried with a real model without the notice and with it ([F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)).
- ✅ The part of the harness that writes notices, with its table of notices: what triggers each, an Event or a condition, and its text. The package `harness/postoffice` holds the table and sends the harness's notices, 6 since 2026-12-09, and a test holds the inventory to the table and to the Events of the code. Since 2026-12-08 the notice of a stopped Run that a Daemon did not write before it stopped is written by the next one.
- ✅ A Run the person stopped, told in a notice that the Run's end as canceled triggers, as the maintainer chose on 2026-12-07, with its text; built and tried with a real model that day.
- ✅ A tool call that a stop cut says so in its result, in the sentence the maintainer chose on 2026-12-08, where the model read `context canceled`; built and tried with a real model that day.
- ✅ A reply that was cut off, sent to the model as far as it got with a notice right after it that says why, as the maintainer chose on 2026-12-07. The runtime writes the notice ([F4.4.4: The cut-off notice](../../runtime/FEATURES.md#f444-the-cut-off-notice)); built and tried with a real model that day.
- ✅ A change of model, told in a notice since 2026-12-04 ([F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)).
- ✅ A notice that reaches the model in a tag named for its kind, `<system:kind>`, so the Context holds no word "notice", as the maintainer chose on 2026-12-07 ([F4.4: Notices](../../runtime/FEATURES.md#f44-notices)); built that day, and each of the 5 kinds and one of a service was read by a real model under its tag, in requests that held the word nowhere.
- ✅ The `continue` notice says where the reply stopped, in one of two texts, as the maintainer chose on 2026-12-07 ([F4.4.2: The continue notice](../../runtime/FEATURES.md#f442-the-continue-notice)): told only that its reply was cut off, a real model wrote the reply again from the start. Built that day and played with a real model; it is off by default and the harness does not turn it on.
- ✅ A Session on a Claude model takes prompts after its first notice and after a compaction, where the provider refused each one: the system part of a request stays the same through a Session ([F4.2: Laid out for the cache](../../runtime/FEATURES.md#f42-laid-out-for-the-cache)), and the catalog states which of Anthropic's models bind a reply's reasoning to its request ([F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)); found and mended on 2026-12-07, and played with a real model through the harness.
- ✅ A provider of the person's own that binds reasoning states so in `models.json`, as the maintainer chose on 2026-12-07 ([F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)): it takes no fact from the catalog's model of the same name. One that states none still fails after a compaction, and since that day the Run that fails says so in the provider's words; played with a real model through the harness.
- ✅ A notice sent as a system message to a model that takes one in the middle of a conversation, as the maintainer chose on 2026-12-07 ([F7.2: State a model's facts](../../models/FEATURES.md#f72-state-a-models-facts)): built on 2026-12-08 on the Anthropic wire, with the fact stated for 8 models, and played with a real model through the harness, where the notice of a stopped Run went as one and the 2 prompts after it were answered.

**Exit criteria** (1):

- Every kind of Event is in the inventory, and each gap is closed or left with its reason.

**Measure**: `Tier 0`, and a conversation with a real model for each event told.

---

## CP5: Tools

**Status**: 🟨, a first cut built ahead of its checks

The tools every Session has: read and change a file, run a command, and view an image a person hands over. The documents of everyday work are [CP16: PDF and office files](#cp16-pdf-and-office-files)'s, and a boundary for a command is [CP8: Servers and remote Sessions](#cp8-servers-and-remote-sessions)'s.

**Delivers** (4):

- ✅ [F3.7: View an image](../features/F3-tools.md#f37-view-an-image): `view` is built since 2026-12-04, and since 2026-12-07 it finds the fine detail of an image and sends it in the same call; every wire carries an image in a tool result, and a model that takes none is told that it cannot see; what a run with two real models left open is in [What a change of model does to an image](TODO.md#p2discussion-what-a-change-of-model-does-to-an-image).
- [I29: What view has not been tried on](ISSUES.md#i29-what-view-has-not-been-tried-on).
- ✅ [F2.13: Files handed over with a message](../features/F2-sessions-and-workspaces.md#f213-files-handed-over-with-a-message), since 2026-12-08: the model is given a path, as the maintainer chose that day, and was played with a real model.
- ✅ [F3.4: Shell](../features/F3-tools.md#f34-shell): a command's result names the files of the Workspace it changed, which the window lists beside a `write`'s, since 2026-12-04.

**Left to its first use** (1):

- [What the Scratchpad leaves open](TODO.md#p2discussion-what-the-scratchpad-leaves-open), read in real Sessions once there are some.

**Exit criteria** (1):

- `Tier 0` tests of the 4 environment tools, `view`, the protocol tools and crash recording pass.

**Measure**: the suites `smoke` and `edit` against the base on each change of a tool or its description; the heavy evaluation of `edit` at the end.

---

## CP6: Sessions and the Daemon

**Status**: ✅ 2026-12-08, with the way back to an earlier message and the fork; a closed window and a hard crash pass their tests since 2026-12-01

A conversation survives a closed window and a crash, and a person goes back to an earlier message and goes on from there. An upgrade and the memory of an idle Session are [CP15: Upgrades and idle Sessions](#cp15-upgrades-and-idle-sessions)'s.

**Delivers** (4):

- ✅ A title the Agent reported is kept when the Daemon stops, or is killed, during the Run that reported it ([F2.8: Self-reporting sessions](../features/F2-sessions-and-workspaces.md#f28-self-reporting-sessions)), since 2026-12-07.
- ✅ [F2.10: Go back to an earlier message](../features/F2-sessions-and-workspaces.md#f210-go-back-to-an-earlier-message), since 2026-12-08, in the same Session, as the maintainer chose that day. The maintainer placed it here on 2026-12-07 as a part of the MVP: pi, opencode and the Codex CLI each go back to an earlier message, by their source as read that day. It rests on the runtime's [F2.7: Go back in a Session](../../runtime/FEATURES.md#f27-go-back-in-a-session), and was played past a compaction with a real model.
- ✅ [F2.12: Fork a conversation](../features/F2-sessions-and-workspaces.md#f212-fork-a-conversation), since 2026-12-08: the maintainer named it that day as one of the four actions on a message, with a history that is copied.
- ✅ [F2.16: Search the conversations](../features/F2-sessions-and-workspaces.md#f216-search-the-conversations), since 2026-12-09, for the search of the window, whose reach the maintainer chose that day: the titles, and what the person and the Agent said.

**Exit criteria** (2):

- The tests of the first two items above, each seen to fail first, and those of the fork pass: ✅ 2026-12-08. Those of the search pass: ✅ 2026-12-09, `harness/search_test.go`, written with it.
- **Objectives**
  - [O4: A detached, upgraded, or crashed Session recovers cleanly](GOALS.md#o4-a-detached-upgraded-or-crashed-session-recovers-cleanly): its parts of Detach and Reattach and of a hard crash: ✅ 2026-12-01.

**Measure**: `Tier 0` checks that detach and kill the Daemon.

---

## CP12: The headless command

**Status**: ✅ 2026-12-08: the contract is built, a test holds each part of it, and the command was driven with a real model as a person would drive it

Developers and scripts drive the harness from a command, so the command gets a contract.

**Delivers** (2):

- ✅ [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out): the contract the maintainer chose on 2026-12-07, built on 2026-12-08. The command is a Client of the Daemon, so its conversations are kept and go on; a flag gives one that is not kept; and it has flags for the model and the output, a prompt from standard input, a Control+C that stops the Run, and its exit codes. Driven with `claude-haiku-5-5` that day: a file written from one prompt, the conversation gone on with by `--continue` and by `--session`, a Run stopped with Control+C, which the next prompt's answer knew of, and the exit codes 0, 1, 2 and 130. Two Daemons on one desk are [CP15: Upgrades and idle Sessions](#cp15-upgrades-and-idle-sessions)'s.
- ✅ A Run that does not complete says what its error said, such as a provider's answer to a request it refused, in the event that ends it and in the command's own error ([F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)); built on 2026-12-07 and run against a real provider's refusal.

**Exit criteria** (3):

- The command's flags, the fields it prints and its exit codes are written as a contract, and a test holds each.
- **Objectives**
  - [O2: A headless run finishes a task from one command](GOALS.md#o2-a-headless-run-finishes-a-task-from-one-command)
- **Constraints**
  - [R3: Public API of the runtime only](GOALS.md#r3-public-api-of-the-runtime-only)

**Measure**: `Tier 0`.

---

## CP15: Upgrades and idle Sessions

**Status**: ✅ 2026-12-08, cut from [CP6: Sessions and the Daemon](#cp6-sessions-and-the-daemon) on 2026-12-07, since the agent tools the harness is read beside do neither

A conversation survives an upgrade, and leaves memory when it is idle.

**Delivers** (4):

- ✅ The upgrade beside a running Daemon ([F2.3: Session lifecycle, Detach, and zero-downtime upgrade](../features/F2-sessions-and-workspaces.md#f23-session-lifecycle-detach-and-zero-downtime-upgrade)): the old Daemon finishes its Runs and the new one forwards to it, as the maintainer chose on 2026-12-08; built and played with a real model that day.
- ✅ A Run of the headless command shows in the window as it goes, and is steered and stopped there, where it looked idle: the two have a Daemon each, of their own build.
- ✅ Set Aside follows idle time alone, and a warm Session holds no lease, in the documents as in the code: leaving memory changes nothing of the next request, which a test holds since 2026-12-02.
- ✅ [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory), held by a test since 2026-12-08.

**Exit criteria** (2):

- **Objectives**
  - [O4: A detached, upgraded, or crashed Session recovers cleanly](GOALS.md#o4-a-detached-upgraded-or-crashed-session-recovers-cleanly): its part of the upgrade: ✅ 2026-12-08.
  - [O5: An idle Session leaves memory and comes back whole](GOALS.md#o5-an-idle-session-leaves-memory-and-comes-back-whole): ✅ 2026-12-08.

**Measure**: `Tier 0` checks that upgrade the Daemon and age a Session past its threshold.

---

## CP19: Named Workspaces

**Status**: ✅ 2026-12-09, the day the maintainer moved it up from the mid and long term; its view in the window is part of the window's own roadmap

A person's work is often in more than one folder, and its rules and skills belong to the work.

**Delivers** (1):

- [F2.14: Named Workspaces](../features/F2-sessions-and-workspaces.md#f214-named-workspaces). Its plugins come with [CP10: Extensions](#cp10-extensions).

**Exit criteria** (1):

- `Tier 0` tests, written first and seen to fail, pass: a conversation of a Workspace with two folders works in both and carries its rules and skills, and a conversation outside it does not: ✅ 2026-12-09, `harness/local/workspaces_test.go`, and `TestLiveWorkspace` with a real model.

**Measure**: `Tier 0`.

---

## CP16: PDF and office files

**Status**: ⬜, cut from [CP5: Tools](#cp5-tools) on 2026-12-07; since 2026-12-08 the release of the window's 0.1 does not wait for it, as the maintainer chose

The documents of everyday work: a person hands over a PDF, a Word document, an Excel workbook or a PowerPoint deck, and the Agent reads it and changes it. Each is a feature of its own, designed after `view`.

**Delivers** (4):

- [F3.8: Read and change a PDF](../features/F3-tools.md#f38-read-and-change-a-pdf).
- [F3.9: Read and change a Word document](../features/F3-tools.md#f39-read-and-change-a-word-document).
- [F3.10: Read and change an Excel workbook](../features/F3-tools.md#f310-read-and-change-an-excel-workbook).
- [F3.11: Read and change a PowerPoint deck](../features/F3-tools.md#f311-read-and-change-a-powerpoint-deck).

**Exit criteria** (1):

- `Tier 0` tests of each of the four, written before its tool and seen to fail, pass.

**Measure**: a task of each kind of document added to the light evaluation.

---

## CP17: The web

**Status**: ✅ 2026-12-08

Looking a thing up is among the most common work of the people the harness serves: a developer reads the documentation of a library, and anyone checks a fact that may have changed. A command fetches a page but cannot search. Of the four agent tools the harness is read beside, three have a tool for the web and one has none: opencode and the Codex CLI by their source as read on 2026-12-08, Claude Code by the tools it offers a session, and pi has none by its source.

**Delivers** (1):

- ✅ [F3.12: Search and read the web](../features/F3-tools.md#f312-search-and-read-the-web), whose services and whose way to add one the maintainer chose on 2026-12-08.

**Exit criteria** (1):

- `Tier 0` tests of the tool, written before it and seen to fail, pass against pages and a search that the test serves: ✅ 2026-12-08, `harness/web`.

**Measure**: a task that looks a thing up, added to the light evaluation: ✅ `look-it-up`.

---

## CP9: MCP servers

**Status**: 🟨 since 2026-12-10: the pool, the routes and their `Tier 0` tests are built, and no real model has called a tool of an MCP server yet. Its hot reload is [CP10: Extensions](#cp10-extensions)'s since 2026-12-07, when the maintainer set the two apart; the pool already closes a changed server once its Runs end

The tools a person already has as MCP servers reach every Session through one shared connection each.

**Delivers** (2):

- [F3.5: MCP servers](../features/F3-tools.md#f35-mcp-servers).
- An MCP server started on first use and stopped after its last lease, as [What shape the extension host takes](TODO.md#p2discussion-what-shape-the-extension-host-takes) describes.

**Exit criteria** (2):

- ✅ `Tier 0` tests of the pool, written before the pool and seen to fail, pass, since 2026-12-10.
- ⬜ A real model calls a tool of an MCP server: the live test `TestLiveAnMCPToolAnswers` was refused the key on 2026-12-10 and has not passed.
- ⬜ [I36: What the MCP servers leave open](ISSUES.md#i36-what-the-mcp-servers-leave-open).
- **Constraints**
  - [R4: One more Session starts no process](GOALS.md#r4-one-more-session-starts-no-process): a test holds two Runs to one process of a server; the goal itself is not measured.

**Measure**: a task with an MCP server added to the light evaluation; not added yet.

---

## CP7: Platforms

**Status**: 🟨, moved to the mid and long term by the maintainer on 2026-12-07, as Linux and Windows are not needed at this stage; since 2026-12-03 the harness builds for Windows, passes its checks in a Linux container and plays the suite `smoke` there; CI's first run on Windows failed in 8 packages, which [I19](ISSUES.md#i19-the-harness-does-not-build-for-windows-and-nothing-has-run-on-linux) lists, and the job is out of CI until this checkpoint starts

The front page promises one binary on every OS, and the people the harness serves use Linux and Windows as much as macOS.

**Delivers** (2):

- [I19: The harness does not build for Windows, and nothing has run on Linux](ISSUES.md#i19-the-harness-does-not-build-for-windows-and-nothing-has-run-on-linux), also the first step of [F7.3: The harness on a server](../features/F7-remote-and-extensions.md#f73-the-harness-on-a-server).
- [Which shell the shell tool runs on Windows](TODO.md#p2discussion-which-shell-the-shell-tool-runs-on-windows), which the maintainer chooses.

**Exit criteria** (1):

- CI builds the module `harness` with no cgo and runs its tests on Linux and Windows.

**Measure**: `Tier 0` on each system, and the suite `smoke` once on Linux.

---

## CP18: A way back

**Status**: ⬜, put off by the maintainer on 2026-12-08, so the release of the window's 0.1 does not wait for it

The harness asks nobody before a tool call, so a person who finds a result wrong needs the files as they were. A developer's folder is mostly in Git, and the folder of a person who hands over everyday work is not. Until it is built, nothing takes a change of files back.

**Delivers** (2):

- [How a person undoes what the Agent changed](TODO.md#p2discussion-how-a-person-undoes-what-the-agent-changed), which the maintainer settles before anything is built.
- [F2.11: Undo what the Agent changed](../features/F2-sessions-and-workspaces.md#f211-undo-what-the-agent-changed).

**Exit criteria** (1):

- `Tier 0` tests, written first and seen to fail, pass: a Run that wrote a file, edited one and ran a command is taken back, and the folder holds what it held before.

**Measure**: `Tier 0`, and what keeping the earlier content costs in time and on disk, read on a folder of everyday work.

---

## CP8: Servers and remote Sessions

**Status**: ⬜; a ChatGPT plan signs in on a server only once OpenAI admits the harness through its interest form for apps hosted remotely

The first promise of the front page: the same harness in the cloud and at a desk, for teams that run agents on servers.

**Delivers** (8):

- [F7.3: The harness on a server](../features/F7-remote-and-extensions.md#f73-the-harness-on-a-server).
- [What bounds the shell tool](TODO.md#p2discussion-what-bounds-the-shell-tool), since a Run on a server goes on with nobody watching it; on 2026-12-04 the maintainer judged the harness not yet at the stage of a sandbox.
- [I28: What the changed files of a command leave out](ISSUES.md#i28-what-the-changed-files-of-a-command-leave-out), with the shell's bounds.
- [F7.1: Local and remote Sessions in one window](../features/F7-remote-and-extensions.md#f71-local-and-remote-sessions-in-one-window).
- [When the file store gives way to SQLite](TODO.md#p2discussion-when-the-file-store-gives-way-to-sqlite).
- The ideas [Tasks that run on a schedule or on an event](TODO.md#p2idea-tasks-that-run-on-a-schedule-or-on-an-event) and [Move a conversation between the desk and a server](TODO.md#p2idea-move-a-conversation-between-the-desk-and-a-server).
- The idea [The harness as a public Go SDK](TODO.md#p2idea-the-harness-as-a-public-go-sdk), once the harness's interfaces have settled through the window, the headless command and a server.
- The runtime's idea [Operators see little of an instance](../../runtime/plan/TODO.md#p3idea-operators-see-little-of-an-instance), with the runtime's CP11.

**Exit criteria** (1):

- A server serves the same routes, tools, rules and skills behind HTTPS with authentication, and the window works a Session on it.

**Measure**: `Tier 0` over HTTPS, and the suite `smoke` once against a server.

---

## CP10: Extensions

**Status**: ⬜; it holds hot reload since 2026-12-07, as the maintainer put it that day: hot reload comes with extensions, and is a goal of the mid and long term

The front page promises pluggable extensions and hot reload: a developer adds a tool or a hook without forking the harness, and it loads, stops and reloads without a restart. Rules and skills already count at the next Run; a tool, an extension and an MCP connection do not yet.

**Delivers** (3):

- [F7.2: Extensions in Go and UI boundaries](../features/F7-remote-and-extensions.md#f72-extensions-in-go-and-ui-boundaries), with [What shape the extension host takes](TODO.md#p2discussion-what-shape-the-extension-host-takes).
- The contract of a hook the Loop waits on, such as `PreToolUse`, between processes.
- [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run): retired MCP connections drained.

**Exit criteria** (3):

- An extension built outside the repository starts on first use, stops after its last lease and reloads at the next Run, with no restart of the Daemon.
- `Tier 0` tests of how the pool drains a retired connection, written before the draining and seen to fail, pass.
- **Objectives**
  - [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run): its part of MCP servers, a retired connection drained once its last Run ends.

**Measure**: `Tier 0`, and the memory of one extension beside the readings of 2026-12-03.

---

## CP11: Many agents

**Status**: ⬜

Sub-agents and helper Sessions share one process and its pools, which is where a light harness pays off most.

**Delivers** (8):

- [F2.9: Multi-agent orchestration](../features/F2-sessions-and-workspaces.md#f29-multi-agent-orchestration), whose tests come before the tools.
- The discussion [Which work a sub-agent takes, and how it stays easy to use](TODO.md#p2discussion-which-work-a-sub-agent-takes-and-how-it-stays-easy-to-use), settled before those tests.
- The idea [Read a large file or an image in a fork](TODO.md#p2idea-read-a-large-file-or-an-image-in-a-fork).
- [F3.3: Protocol tools](../features/F3-tools.md#f33-protocol-tools): `spawn_agent`, `send_message` and `read_agent`.
- [F2.8: Self-reporting sessions](../features/F2-sessions-and-workspaces.md#f28-self-reporting-sessions): a lifecycle beyond running and idle, and the timeline of `update_session` once the runtime's [I3](../../runtime/plan/ISSUES.md#i3-support-mid-run-custom-application-events-or-metadata-updates-in-record) persists mid-Run events.
- [F2.6: Many Sessions at once](../features/F2-sessions-and-workspaces.md#f26-many-sessions-at-once), with the pools shared.
- The idea [Agents that watch a conversation in the background](TODO.md#p2idea-agents-that-watch-a-conversation-in-the-background).
- The search across conversations as a tool of the Agent, over [F2.16: Search the conversations](../features/F2-sessions-and-workspaces.md#f216-search-the-conversations), which the maintainer placed after the window's 0.1 on 2026-12-09; the search of a Session's own Segments is the Agent's already.

**Exit criteria** (2):

- `Tier 0` tests of `spawn_agent`, `send_message` and `read_agent`, written before the tools and seen to fail, pass.
- **Do not hold the release**
  - [M4: Memory for one more Session](GOALS.md#m4-memory-for-one-more-session)

**Measure**: a task of several agents added to the light evaluation (`D2.L4`, `D4.B4`–`D4.B6`).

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
