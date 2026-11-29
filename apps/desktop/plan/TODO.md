# TODO

Open design discussions and future ideas for `apps/desktop`. Concrete test, baseline, and acceptance tasks live in [ISSUES.md](ISSUES.md).

---

## Open discussions (near-term)

Ordered by the checkpoint they block or inform.

---

### [P1][DISCUSSION] How Chinese input is checked

- checkpoint: [CP2.1](ROADMAP.md#cp21-acceptance-for-the-window)
- description: Typing English never passes through composed input, which is where Chinese input breaks. The proof of concept showed that composed input can be simulated offscreen. A check in 3 layers is proposed: editing tested offscreen with English text · composed input simulated offscreen · a short list the maintainer types through by hand with a real input method (`Tier 0` UI metric `S8`).
- created: 2026-11-29
- status: OPEN
- found: while the roadmap was set
- blocks: the acceptance of O1 in [GOALS.md](GOALS.md)
- next: The maintainer set this aside on 2026-11-29 and picks the layers later. [I4: Offscreen tests of the conversation window](ISSUES.md#i4-offscreen-tests-of-the-conversation-window) verifies that composed input can be simulated.

---

### [P2][DISCUSSION] How the conversation window looks

- checkpoint: [CP2.2](ROADMAP.md#cp22-conversation-shell)
- description: The baseline 3-pane shell (`conversation-only` left sidebar, minimal header, centered reading column with inline `ProgressView` & collapsible tool cards, floating Composer with inline `ModelSelector` & `ContextRing`, and 7-section `Overview` right sidebar) is specified in [specs/UIUX.md](../specs/UIUX.md), with wireframe SVGs `01`–`04` drafted in [prototype/](../prototype/README.md). Visual polish, typography spacing, and Dark theme variants remain to be locked before building `CP2` and `CP4` natively.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: while the docs were written
- next: Refine light/dark visual candidates in [prototype/](../prototype/README.md) and lock final dimensions in [specs/UIUX.md](../specs/UIUX.md).

---

### [P2][DISCUSSION] Which tasks the task set holds

- checkpoint: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness)
- description: Decision [007](decisions/007-tiered-evaluation-pipeline-at-repo-root.md) and [GOALS.md](GOALS.md) lock the root `/eval/` pipeline structure (6 dimensions, 40 metrics, 4 execution tiers, `pricing.yaml`, `--max-cost`, `--variant` ablations, `--extra-tasks`). What stays open is the concrete initial public task set spanning coding, general document/research tasks, multi-step context/compaction, and multi-agent coordination.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: while the goals were set
- blocks: [I5: The task set and root /eval/ pipeline](ISSUES.md#i5-the-task-set-and-root-eval-pipeline)

---

### [P2][DISCUSSION] How two layers that disagree combine

- checkpoint: [CP3.4](ROADMAP.md#cp34-configuration--rcu-registry)
- description: The configuration has 3 layers (`Global`, `Workspace`, `Folder`). Nothing says yet which overrides when two name the same setting, or whether lists such as skills and rules merge additively before compiling a `CatalogSnapshot`.
- created: 2026-11-29
- status: OPEN
- found: while the docs were written
- related: [F4.4: Layers](../features/F4-configuration.md#f44-layers)

---

### [P2][DISCUSSION] What a changed configuration costs in cache

- checkpoint: [CP3.4](ROADMAP.md#cp34-configuration--rcu-registry)
- description: RCU snapshots prevent mid-Run prefix changes ([F4.5](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)), yet a changed skill, rule, or MCP tool still changes the prefix starting at the next Run (`D3` metrics `C3`/`C4`). The actual token/cache-write cost in daily work is unmeasured until `/eval/` Tier 1/2 runs measure it.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: in the review of the first plan
- related: [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)

---

### [P2][DISCUSSION] What bounds the shell tool

- checkpoint: [CP3.3](ROADMAP.md#cp33-tools--shared-sandbox)
- description: Without approval dialogs, the only boundary standing between `bash` inside Shared Sandbox and host side effects is Workspace scoping plus live user `Steer`/`Interrupt`/`Stop`. Exact working-directory/resource sandbox guards inside Shared Sandbox Service remain to be specified.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: in the review of the first plan
- related: [F3.4: Shell](../features/F3-tools.md#f34-shell)

---

### [P2][DISCUSSION] What a day of work in Gotato Desktop means

- checkpoint: [CP4.1](ROADMAP.md#cp41-acceptance-for-daily-use)
- description: The daily tool ships v0.1 when the maintainer works a full day in it. Concrete daily acceptance scenarios (switching between concurrent conversations, spawning sub-agents, upgrading the binary mid-Run, closing and reattaching the window, `Set Aside` reload) remain to be enumerated for `I8`.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: while the roadmap was set
- blocks: the acceptance of O6 in [GOALS.md](GOALS.md) and [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios)

---

### [P2][DISCUSSION] Where the HTTP client lives

- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- description: Decision [005](decisions/005-client-daemon-separation-with-single-binary-self-spawn.md) moves `window/` and `gotato-run` onto HTTP/1.1 + JSON + SSE (`after_seq`) over per-PID Unix sockets locally and HTTPS remotely via `adapter/http`. Decide whether the reusable Go client package belongs inside `adapter/http/client` (helping both `apps/desktop` and future Go services) or inside `apps/desktop/harness`.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: promoted to near-term by Client–Daemon separation (`005`)
- blocks: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent), [F7.1: Local and remote Sessions in one window](../features/F7-remote-and-extensions.md#f71-local-and-remote-sessions-in-one-window)
- next: Evaluate putting a clean typed HTTP/SSE client in `adapter/http` before implementing `CP4.2` transport in `apps/desktop`.

---

### [P2][DISCUSSION] How a quick Session for a small job starts

- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- description: [UIUX.md](../specs/UIUX.md) drafts a `⌘K` Quick Session launcher (`S5`) keeping the left sidebar conversation-only. Three details stay open: whether it launches strictly via shortcut/button, what optional snippet it inherits from the current view, and whether it promotes easily into a normal sidebar conversation.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: while the proposal was rewritten
- blocks: [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job)

---

### [P2][DISCUSSION] Which parts of the runtime Gotato Desktop exercises

- checkpoint: Cross-module (Runtime × Desktop)
- description: Gotato Desktop exercises both real-model economics (`Turn` latency, post-idle first request, compaction fidelity) and, through per-PID multi-Daemon local upgrades (`Claim`, `Liveness`, `NotWriter`, `Drain`), Gotato Runtime's multi-writer ownership path right on a single workstation — plus reveals runtime gaps such as mid-Run custom app events (`docs/runtime/plan/ISSUES.md` `I3`). Decide which probes belong directly in root `/eval/` vs Runtime benchmarks.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: in the review of the first plan

---

## Deferred discussions

Waiting on measurements, daily-tool feedback, or a concrete need.

---

### [P2][DISCUSSION] Which limits to set once the first numbers exist

- description: No goal carries a numeric limit yet, because nothing exists yet to measure. The maintainer decides which numbers become limits and where each one sits once baseline and `/eval/` Tier 1–3 measurements of Gotato Desktop are recorded.
- created: 2026-11-29
- status: HALT
- found: while the goals were set
- next: Wait for the baselines of the 4 desktop apps and the 5 agent CLIs and for the first numbers of Gotato Desktop.

---

### [P2][DISCUSSION] What shape the extension host takes

- description: Extensions in Go (`F7.2`) and declarative custom UI component boundaries can compile into Gotato Desktop, run as external MCP/service endpoints, or run as plugins. Exact loading model and UI component schema wait until Skills, MCP, and daily use clarify concrete extension needs.
- created: 2026-11-29
- updated: 2026-11-29
- status: HALT
- found: in the first plan
- blocks: [F7.2: Extensions in Go and UI boundaries](../features/F7-remote-and-extensions.md#f72-extensions-in-go-and-ui-boundaries)
- next: Wait for daily work to show concrete extension shapes while keeping Skill and MCP schemas versioned and declarative.

---

### [P2][DISCUSSION] When the file store gives way to SQLite

- description: Gotato Desktop starts on Gotato's file store. Searching history across many conversations or filtering a long Session list may outgrow it, at which point `Store Service` swaps in a SQLite implementation of Gotato's `store` interfaces.
- created: 2026-11-29
- status: HALT
- found: in the first plan
- related: [F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording)
- next: Wait for conversation search or listing latency to hurt.

---

## Ideas

---

### [P2][IDEA] The harness as a public Go SDK

- description: Once `harness/` interfaces (Orchestration, RCU Registry, MCP Pool, Shared Sandbox, Store) stabilize through real daily work and cloud deployment, extract it into a standalone reusable Go module (`004`).
- created: 2026-11-29

---

### [P2][IDEA] Tasks that run on a schedule or on an event

- description: The Daemon lease model already leaves a clean slot for future cron/event listeners inside the Shared Orchestration layer once daily work asks for unattended background agents.
- created: 2026-11-29

---

### [P2][IDEA] Move a conversation between the desk and a server

- description: Because desk and server Daemons share `Record` formats and HTTP + SSE APIs, a Session and its workspace context could migrate smoothly between a laptop Daemon and a remote cluster node.
- created: 2026-11-29

---

### [P2][IDEA] Agents that watch a conversation in the background

- description: Because idle/helper Sessions cost only goroutines and metadata, watcher Agents could audit Context growth, verify assumptions, or summarize long-running background tasks asynchronously.
- created: 2026-11-29
