# Gotato — Monorepo Roadmap

This is the top-level map for any session entering Gotato. It summarizes what each product line owns, where it stands today, and what comes next.

Status marks across the repository: `✅` done/met · `🚧` partial / built with a gap · `🟨` in progress · `⬜` planned/open · `❌` measured and not met.

## Product lines at a glance

| Product line | Modules | Current state | Open issues | Open discussions | Docs |
|---|---|---|---|---|---|
| **The model layer** (`docs/models/`) | `models` | a module of its own since 2026-12-01 ([decision 063](docs/runtime/plan/decisions/063-the-tree-is-cut-by-units-and-the-model-layer-stands-alone.md)), unreleased; its three checks are built since 2026-12-08, and a notice goes as a system message to a model that takes one | 0 | 0 | [Features](docs/models/FEATURES.md) · [Issues](docs/models/plan/ISSUES.md) · [Spec](docs/models/specs/model.md) |
| **Gotato Runtime** (`docs/runtime/`) | `.`, `adapters/http`, `adapters/mcp` (plus `bench/refservice`, `internal/cmd/gotato`) | `v0.3.0` tagged (`CP1`–`CP4` ✅); unreleased since: the tree cut by units with every import path changed, the module `models`, Go 1.27.4 in every module ([decision 063](docs/runtime/plan/decisions/063-the-tree-is-cut-by-units-and-the-model-layer-stands-alone.md)), the soft ceiling, a compaction when a Run ends past the model's price tier ([decision 064](docs/runtime/plan/decisions/064-past-the-soft-ceiling-a-session-compacts-when-its-run-ends.md)), and the Context by part, sized by what the model reads ([decision 065](docs/runtime/plan/decisions/065-the-estimate-sizes-what-the-model-reads-and-the-provider-sizes-the-rest.md)) | 6 ([I1–I10](docs/runtime/plan/ISSUES.md)) | 1 (4 ideas in backlog) | [Roadmap](docs/runtime/plan/ROADMAP.md) · [Features](docs/runtime/FEATURES.md) · [Issues](docs/runtime/plan/ISSUES.md) · [TODO](docs/runtime/plan/TODO.md) · [Goals](docs/runtime/plan/GOALS.md) |
| **The harness** (`docs/harness/`) | `harness` (the harness, `gotato-run`) | a first cut of most feature groups built ahead of its checks, so its checkpoints `CP1`, `CP5`–`CP7`, `CP14` and `CP15` are in progress, and `CP2: Light evaluation`, `CP3: Heavy evaluation`, `CP4: Models and configuration` and `CP12: The headless command` are met; first readings beside other agent tools in [Goals](docs/harness/plan/GOALS.md); architecture in `003`–`017` | 9 ([I5–I32](docs/harness/plan/ISSUES.md)) | 6 near-term (5 deferred, 5 ideas) | [Roadmap](docs/harness/plan/ROADMAP.md) · [Features](docs/harness/FEATURES.md) · [Issues](docs/harness/plan/ISSUES.md) · [TODO](docs/harness/plan/TODO.md) · [Goals](docs/harness/plan/GOALS.md) |
| **Gotato Desktop** (`apps/desktop/`) | `apps/desktop` (`gotato-desktop`) | `✅ CP1`; a first cut of most feature groups built ahead of its checks, so its checkpoints `CP2`, `CP3`, `CP4`, `CP5` and `CP7`–`CP11` are in progress and none of them is met; first readings beside other desktop apps in [Goals](apps/desktop/plan/GOALS.md); the window in `002` and `009` | 12 ([I2–I31](apps/desktop/plan/ISSUES.md)) | 10 on the window's design (1 idea) | [Roadmap](apps/desktop/plan/ROADMAP.md) · [Features](apps/desktop/FEATURES.md) · [Issues](apps/desktop/plan/ISSUES.md) · [TODO](apps/desktop/plan/TODO.md) · [Goals](apps/desktop/plan/GOALS.md) |

> Cross-product evaluation module: **`/eval/`** at the repository root, whose first part is built since 2026-12-03, the run of one agent on a task (6 dimensions, 40 metrics, 4 gated execution tiers; tracked in [I5](docs/harness/plan/ISSUES.md#i5-the-task-set-and-root-eval-pipeline) and [decision 007](docs/harness/plan/decisions/007-tiered-evaluation-pipeline-at-repo-root.md)).

## Now & Next

Gotato aims to be the benchmark open-source Go-native harness, for people who hand their everyday work to a general-purpose agent and for the developers and teams who embed, extend or deploy it. Each product orders its own checkpoints, one feature group, area or module each, so the work moves in small steps that land on their own. Every product begins with documents that say so and with measurement: light checks on every change, heavy ones at a checkpoint's end with the maintainer's approval, and the full comparison at a release. An item that comes up is placed in a checkpoint of its product before it is started.

The first line to reach is the MVP, which the maintainer set on 2026-12-07: a harness that does what the agent tools it is read beside all do. Its headless command has a contract since 2026-12-08, and it is met with the way back to an earlier message in the harness's CP6: Sessions and the Daemon. Until then the window proves itself as it is, and its areas follow; a tool for the web, a way back from what the Agent changed, MCP servers, Linux and Windows, extensions with their hot reload, and many agents come after it.

```text
Now & Next
├── The harness (docs/harness/plan/ROADMAP.md)
│   ├── now: CP14: Events and notices, taken up after the image work of CP5: Tools; CP1: Documents that serve the goal waits for the maintainer's reading
│   └── next: the rest of CP5: Tools and CP6: Sessions and the Daemon, with which the MVP is met; CP12: The headless command is met since 2026-12-08
├── Gotato Desktop (apps/desktop/plan/ROADMAP.md)
│   ├── now: CP2: Documents that serve the goal
│   └── next: CP3: Checks and measures of the window and CP4: The window on a lit screen; its areas, from CP5: Conversation on, follow the harness's MVP
└── Gotato Runtime and the model layer (docs/runtime/plan/ROADMAP.md)
    ├── now: CP5: Documents that serve the goal
    └── next: CP6: Light measures, CP7: Live measures, then CP8: Tools and their results
```

## Checkpoints overview

```text
Gotato Monorepo
├── Gotato Runtime and the model layer (docs/runtime/)
│   ├── ✅ CP1–CP4: 0.2.0 and 0.3.0, tagged 2026-10-29 and 2026-11-29
│   ├── 🟨 CP5: Documents · ⬜ CP6: Light measures · 🟨 CP7: Live measures
│   ├── 🟨 CP8: Tools and their results · ⬜ CP9: The Record · CP10: Compaction and the Context
│   └── 🟨 CP11: Examples and a first agent · ⬜ CP12: The 0.4.0 release · CP13: What an operator sees
├── The harness (docs/harness/)
│   ├── to the MVP: 🟨 CP1: Documents · ✅ CP2: Light evaluation · ✅ CP3: Heavy evaluation · ✅ CP4: Models and configuration
│   ├── to the MVP: 🟨 CP14: Events and notices · CP5: Tools · CP6: Sessions and the Daemon · ✅ CP12: The headless command
│   ├── after it: 🟨 CP15: Upgrades and idle Sessions · ⬜ CP16: PDF and office files · CP18: A way back · CP17: The web · CP9: MCP servers
│   └── mid and long term: 🟨 CP7: Platforms · ⬜ CP8: Servers and remote Sessions · CP10: Extensions · CP11: Many agents · CP13: Full evaluation
└── Gotato Desktop (apps/desktop/)
    ├── ✅ CP1: A proof of concept, 2026-11-30
    ├── before the harness's MVP: 🟨 CP2: Documents · CP3: Checks and measures of the window · CP4: The window on a lit screen
    ├── after it: 🟨 CP5: Conversation · ⬜ CP6: Install and first run · 🟨 CP7: Composer · 🟨 CP8: Tool calls
    ├── after it: 🟨 CP9: Sessions and folders · CP10: Inspection · CP11: Settings · ⬜ CP12: The look · CP13: Release of 0.1
    └── mid and long term: ⬜ CP14: Install on Windows and Linux
```

## How a session finds what to do

1. Read [AGENTS.md](AGENTS.md) for repo-wide rules, doc conventions, evaluation trigger policy, and test commands.
2. Read this file to pick the product line and current focus.
3. Open that product line's `plan/ROADMAP.md`, `plan/ISSUES.md`, and `plan/TODO.md` (and `apps/desktop/AGENTS.md` when touching `apps/desktop` or `harness`). Consult `PROPOSAL.md`, `FEATURES.md`, `specs/`, and `plan/decisions/` in full on demand before editing what they own.
