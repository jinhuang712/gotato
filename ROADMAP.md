# Gotato — Monorepo Roadmap

This is the top-level map for any session entering Gotato. It summarizes what each product line owns, where it stands today, and what comes next.

Status marks across the repository: `✅` done/met · `🚧` partial / built with a gap · `🟨` in progress · `⬜` planned/open · `❌` measured and not met.

## Product lines at a glance

| Product line | Modules | Current state | Open issues | Open discussions | Docs |
|---|---|---|---|---|---|
| **The model layer** (`docs/models/`) | `models` | a module of its own since 2026-12-01 ([decision 063](docs/runtime/plan/decisions/063-the-tree-is-cut-by-units-and-the-model-layer-stands-alone.md)), unreleased; three of its checks do not exist yet | 1 ([I6](docs/models/plan/ISSUES.md)) | 0 | [Features](docs/models/FEATURES.md) · [Issues](docs/models/plan/ISSUES.md) · [Spec](docs/models/specs/model.md) |
| **Gotato Runtime** (`docs/runtime/`) | `.`, `adapters/http`, `adapters/mcp` (plus `bench/refservice`, `internal/cmd/gotato`) | `v0.3.0` tagged (`CP1`–`CP4` ✅); unreleased since: the tree cut by units with every import path changed, the module `models`, Go 1.27.4 in every module ([decision 063](docs/runtime/plan/decisions/063-the-tree-is-cut-by-units-and-the-model-layer-stands-alone.md)), the soft ceiling, a compaction when a Run ends past the model's price tier ([decision 064](docs/runtime/plan/decisions/064-past-the-soft-ceiling-a-session-compacts-when-its-run-ends.md)), and the Context by part, sized by what the model reads ([decision 065](docs/runtime/plan/decisions/065-the-estimate-sizes-what-the-model-reads-and-the-provider-sizes-the-rest.md)) | 7 ([I1–I9](docs/runtime/plan/ISSUES.md)) | 1 (2 ideas in backlog) | [Roadmap](docs/runtime/plan/ROADMAP.md) · [Features](docs/runtime/FEATURES.md) · [Issues](docs/runtime/plan/ISSUES.md) · [TODO](docs/runtime/plan/TODO.md) · [Goals](docs/runtime/plan/GOALS.md) |
| **The harness** (`docs/harness/`) | `harness` (the harness, `gotato-run`) | a first cut of `CP3` and `CP4.2` built ahead of its checks, neither met; first readings beside other agent tools in [Goals](docs/harness/plan/GOALS.md); architecture in `003`–`017` | 6 ([I5–I23](docs/harness/plan/ISSUES.md)) | 2 near-term (3 deferred, 4 ideas) | [Roadmap](docs/harness/plan/ROADMAP.md) · [Features](docs/harness/FEATURES.md) · [Issues](docs/harness/plan/ISSUES.md) · [TODO](docs/harness/plan/TODO.md) · [Goals](docs/harness/plan/GOALS.md) |
| **Gotato Desktop** (`apps/desktop/`) | `apps/desktop` (`gotato-desktop`) | `✅ CP1`; a first cut of `CP2` and `CP4` built ahead of its checks, neither met; first readings beside other desktop apps in [Goals](apps/desktop/plan/GOALS.md); the window in `002` and `009` | 12 ([I2–I22](apps/desktop/plan/ISSUES.md)) | 10 on the window's design | [Roadmap](apps/desktop/plan/ROADMAP.md) · [Features](apps/desktop/FEATURES.md) · [Issues](apps/desktop/plan/ISSUES.md) · [TODO](apps/desktop/plan/TODO.md) · [Goals](apps/desktop/plan/GOALS.md) |

> Cross-product evaluation module: **`/eval/`** at the repository root, whose first part is built since 2026-12-03, the run of one agent on a task (6 dimensions, 40 metrics, 4 gated execution tiers; tracked in [I5](docs/harness/plan/ISSUES.md#i5-the-task-set-and-root-eval-pipeline) and [decision 007](docs/harness/plan/decisions/007-tiered-evaluation-pipeline-at-repo-root.md)).

## Now & Next

Daily use leads the order since 2026-12-03: what stops the maintainer's daily work in Gotato Desktop decides what is built next, and real Sessions feed the checks and the open discussions, most of which wait for daily use. The work goes in nine stages, one focus each, and a stage starts once the one before it meets its exit. Stages 1 and 2 are one loop: use it, log what stops it, fix the top item with a test that fails first, land, use it again; the maintainer ranks the log again as it grows. An item that comes up is placed in a stage before it is started, and one that waits for a choice of the maintainer is passed over until the choice is made. The tree places every open issue, discussion and idea of the four product lines, each named by its product; the product roadmaps link them stage by stage.

```text
Now & Next
├── 🟨 1. Use it every day: the maintainer works in Gotato Desktop, and each block becomes an issue
│   ├── desktop I11: A first run on screen with a real model, which the first day on a lit screen closes
│   └── exit: the log ranks what stops daily work
├── ⬜ 2. Clear what stops daily work: the known frictions of a full day, then the log's, the most frequent first
│   ├── harness I23: A message sent between two Runs starts a Run of its own
│   ├── desktop I22: The window folds the progress when a Run settles
│   ├── runtime I7: A call that is canceled or past its deadline loses what its tool printed
│   ├── desktop I18: A link or a path in the conversation cannot be clicked
│   ├── desktop I14: An idle window builds its whole view at each blink of the caret
│   ├── desktop I15: The window keeps every conversation it opened
│   ├── harness F2.3: the upgrade beside a running Daemon, since Gotato is rebuilt daily while it is developed
│   └── exit: a working day leaves no blocker open in the log
├── ⬜ 3. Check against real days: the acceptance checks the first cut owes, written from what the days showed
│   ├── desktop CP4.1: I8 Scripts of daily scenarios, I9 A set of daily failures, I10 A measurement of a long stay
│   ├── desktop CP2.1: I2 A baseline of the four desktop apps, I3 A frame-time probe, I4 Offscreen tests of the conversation window
│   ├── harness CP3.1: I5 The task set and root /eval/ pipeline, with tasks from real Sessions, a judge, and the suites smoke and context against the kept baseline
│   ├── harness CP3.2, CP3.3, CP3.4: the gaps their features name
│   ├── models I6: Three checks of the model layer do not exist yet
│   └── exit: every check of CP2.1, CP3.1 to CP3.4 and CP4.1 runs, and those of features not built yet fail
├── ⬜ 4. Finish what 0.1 owes: each feature after its tests
│   ├── harness CP3.5: Shared MCP Pool
│   ├── runtime I3: Support mid-Run custom application events or metadata updates in Record, then harness CP4.2: the timeline of update_session
│   ├── harness F2.9: Multi-agent orchestration
│   ├── harness I20: Set Aside may need no warm-Session lease
│   ├── harness I17: A file a shell command changed is not shown as changed, once the maintainer chooses how the sandbox learns it
│   ├── desktop CP4.3: Tool calls, progress, and control of a Run
│   ├── desktop CP4.4: Inspection, reading the Context's parts
│   └── exit: the checks of stage 3 pass
├── ⬜ 5. Make the Context lean: the readings of real Sessions settle the discussions of the Context and of memory
│   ├── harness: How the Context grows more slowly, read part by part
│   ├── runtime I9: The budgets of the Segments count 4 bytes a token, which reads a Claude model's Segments small
│   ├── runtime: A soft ceiling for a model priced alike at every size, with its measurement on a real model
│   ├── harness: What the Scratchpad leaves open
│   ├── runtime ideas: A warm Session holds about 550 bytes a Message; A Tool Result Message holds its text twice
│   └── exit: each is settled, or has the reading it waits for
├── ⬜ 6. Design the window: one discussion at a time, then the conversation shell and the composer
│   ├── desktop: How the conversation window looks
│   ├── desktop: What quoting covers
│   ├── desktop: How a person moves through a long conversation
│   ├── desktop: How scrolling and folding move
│   ├── desktop: How a quick Session for a small job starts
│   ├── desktop: What a Workspace is, and how the left sidebar shows it
│   ├── desktop: What the right sidebar and a status bar show
│   ├── desktop: What a global search finds
│   ├── desktop: How the window zooms, and what Appearance holds
│   ├── desktop: What the logo looks like
│   ├── desktop idea: A tool that prints a text into the conversation as it is
│   ├── desktop I13: The prototype pages are behind the window
│   ├── desktop CP2.2: Conversation shell, then CP2.3: Composer
│   └── exit: CP2.2 and CP2.3 are met
├── ⬜ 7. Judge and release Gotato Desktop 0.1
│   ├── harness I6: A baseline of the five agent CLIs, the last part of CP3.1
│   ├── harness CP3.6: Judgement of the harness
│   ├── desktop CP2.4: Judgement of the window
│   ├── desktop CP4.5: Judgement of daily use, which a working day closes
│   └── exit: Gotato Desktop 0.1
├── ⬜ 8. Release 0.4.0: the five libraries on one train, the harness among them, once the maintainer finds the harness sufficient
│   ├── runtime I4: The guides and the goals still describe 0.3.0
│   ├── runtime I1: Play the live goals that no driver plays yet
│   ├── runtime I5: No scenario runs several Instances on a real cluster any more
│   ├── runtime I2: The smallest tasks take about 0.01 ms a Turn more than in 0.2.0
│   └── exit: models, the root, both adapters and harness are tagged v0.4.0 on one commit
└── ⬜ 9. Beyond the desk: the long-term track, with no exit
    ├── harness I19: The harness does not build for Windows, and nothing has run on Linux
    ├── harness CP5: F7.3 The harness on a server, F7.1 Local and remote Sessions in one window, F7.2 Extensions in Go and UI boundaries
    ├── harness: What shape the extension host takes, with F7.2
    ├── harness: What bounds the shell tool, sooner if Runs go unwatched as a habit
    ├── runtime idea: Operators see little of an instance, with F7.3
    ├── harness: When the file store gives way to SQLite, once listing or search is slow
    └── harness ideas: The harness as a public Go SDK; Tasks that run on a schedule or on an event; Move a conversation between the desk and a server; Agents that watch a conversation in the background
```

## Checkpoints overview

```text
Gotato Monorepo
├── Gotato Runtime (docs/runtime/)
│   ├── ✅ CP1: The first release, 0.2.0 — distributed Sessions across instances (2026-10-29)
│   ├── ✅ CP2: What a compaction takes out stays readable — refs & spilled results (2026-11-02)
│   ├── ✅ CP3: Layers a team can replace — profiles, model layers, store/host seams (2026-11-03)
│   └── ✅ CP4: The 0.3.0 release — goals re-verified, root + adapters tagged v0.3.0 (2026-11-29)
└── Gotato Desktop and its harness (apps/desktop/, docs/harness/)
    ├── ✅ CP1: A proof of concept — one window on one Session + headless gotato-run (2026-11-30)
    ├── 🟨 CP2: The native window holds a conversation — CP2.1 checks -> CP2.2 shell -> CP2.3 composer -> CP2.4 judge
    ├── 🟨 CP3: The harness works with no window — /eval/ + 4 env tools & Shared Sandbox + RCU Registry + Shared MCP Pool -> CP3.6 judge
    ├── 🟨 CP4: The daily tool, 0.1 — Client–Daemon self-spawn (Unix socket SSE), NotWriter/Drain upgrade, 30m Set Aside, Multi-Agent, Overview sidebar
    └── ⬜ CP5: Remote and extensions — multi-node cloud deployment & declarative UI extension boundaries
```

## How a session finds what to do

1. Read [AGENTS.md](AGENTS.md) for repo-wide rules, doc conventions, evaluation trigger policy, and test commands.
2. Read this file to pick the product line and current focus.
3. Open that product line's `plan/ROADMAP.md`, `plan/ISSUES.md`, and `plan/TODO.md` (and `apps/desktop/AGENTS.md` when touching `apps/desktop` or `harness`). Consult `PROPOSAL.md`, `FEATURES.md`, `specs/`, and `plan/decisions/` in full on demand before editing what they own.
