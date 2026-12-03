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

1. **Prove Desktop on a lit screen ([I11](apps/desktop/plan/ISSUES.md#i11-a-first-run-on-screen-with-a-real-model)):**
   - `CP1` is met. With the screen unlocked, watch a reply stream, and try the menus, an input method and the two dialogs.
2. **Close what the first cut of Desktop `CP2`–`CP4` owes:**
   - The features ran ahead of the checkpoint rule. Build each checkpoint's checks (`CP2.1` → `I2`, `I3`, `I4`; `CP3.1` → `I5` root `/eval/`, `I6` CLI baselines), then judge the first cut by them.
   - The backend comes first (2026-12-02): settle the near-term discussions in [docs/harness/plan/TODO.md](docs/harness/plan/TODO.md#open-discussions-near-term), above all how the Context grows more slowly, whose first step, [F4.7: The Context by part](docs/runtime/FEATURES.md#f47-the-context-by-part), is built (2026-12-03), so its curves are read next; every item that designs a part of the window waits behind them. The order of the harness's work is in [docs/harness/plan/ROADMAP.md](docs/harness/plan/ROADMAP.md#now--next).
3. **Keep Gotato Runtime lean and clean ([docs/runtime/plan/ROADMAP.md](docs/runtime/plan/ROADMAP.md)):**
   - Implement [I3](docs/runtime/plan/ISSUES.md#i3-support-mid-run-custom-application-events-or-metadata-updates-in-record) (semantics-free mid-Run custom application event / metadata commit in `Record` & SSE) to unblock unified timeline persistence in `CP4.2` without adding role types to Runtime.
   - Address remaining runtime backlog when prioritized: [I1](docs/runtime/plan/ISSUES.md#i1-play-the-live-goals-that-no-driver-plays-yet) (live goal drivers) and [I2](docs/runtime/plan/ISSUES.md#i2-the-smallest-tasks-take-about-001-ms-a-turn-more-than-in-020) (`lookup` 0.01 ms per-Turn overhead).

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
