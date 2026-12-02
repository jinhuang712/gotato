# Designs

A request leaves a **Client**, travels over HTTP to a local or remote **Daemon** hosting the **Harness** service cluster, drives one or more **Sessions** through Gotato Runtime, and settles cleanly on disk. Six terms carry this page. A **Client** is any caller without execution ownership: the native window, the headless command, or a remote caller. A **Daemon** is the background process hosting one local Harness instance and exiting when no lease remains. The **Harness** is the cluster of decoupled Go services providing orchestration, configuration, MCP pooling, shared sandbox execution, storage, and model access. A **Session** is one durable conversation record running one Loop per active **Run**, where a **Safe Point** is any settled turn boundary where active tools have finished and state is durable on disk.

Gotato Desktop (`apps/desktop`) is designed around eight guidelines in three groups. Each guideline is a question asked of every requirement before code is written; reversible engineering choices live in decision records, and internal mechanics live in specs.

**What Gotato Desktop guarantees**

1. **The Client never owns execution:** Closing, crashing, or upgrading a Client never terminates an active Run.
2. **Configuration changes only between Runs:** An in-flight Run never shifts its instruction, skill, or MCP toolset mid-flight.
3. **Failures stop honestly:** Planned stops drain cleanly to Safe Points, and hard crashes leave truth rather than guessed replays.

**How the Harness is shaped**

4. **Everything is a shared service:** Concurrent Sessions and sub-agents share one sandbox, one MCP pool, and one orchestration layer as goroutines.
5. **Code tracks facts, the Agent reports intent:** Code maintains all deterministic observations at zero tokens; the Agent reports only sparse semantic state.
6. **Memory follows caches and leases, not manual cleanup:** Idle Sessions leave memory once prompt caches cool, and empty Daemons exit by themselves.

**How Gotato Desktop is built**

7. **Gotato Runtime through its public API only:** `apps/desktop` imports nothing internal to the runtime and adds no desktop role types to it.
8. **One zero-cgo binary and a native window:** One pure-Go executable serves both the native window Client (no webview, HTML, or JavaScript) and its local Daemon.

## 1. The Client never owns execution

All tools, skills, rules, shared sandboxes, MCP connections, and Session orchestration live inside the module `harness/` and run inside the Daemon, completely free of `window/` and MyGo imports. The native desktop window, the headless runner, and remote clients all observe and control Sessions over one shared HTTP and server-sent-event contract, allowing instant Detach and seamless Reattach across restarts or upgrades.

It costs running and managing a local client–daemon transport even when a single laptop runs both halves.

**Ask:** If the native window crashes, closes, or upgrades right now, do active Runs keep going uninterrupted and reattach cleanly?

- **Stance:** [1. Is a harness an app or a service cluster?](PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Decisions:** [003](plan/decisions/003-a-headless-command-and-no-terminal-ui.md) headless runner and no TUI; [004](plan/decisions/004-one-go-module-until-someone-outside-imports-the-harness.md) one Go module; [005](plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md) client–daemon separation and self-spawn.
- **How it works:** [ARCHITECTURE.md](specs/ARCHITECTURE.md).

## 2. Configuration changes only between Runs

A Session pins an immutable snapshot of its active rules, skills, and MCP servers when a Run starts and releases that pin only when the Run settles. Disk edits compute a diff, reuse unchanged MCP connections, swap the active snapshot atomically for subsequent Runs, and drain retired MCP clients once no active Run references the old snapshot. Users never invoke a reload command, and in-flight provider prompt caches stay intact from the first Turn to the last.

It costs one Turn of latency when edits occur mid-Run, and changing prefixes between Runs still incurs cache rewrites on the next Run.

**Ask:** Can editing a file on disk alter an active Run's prefix or pull an MCP connection out from under a running tool call?

- **Stance:** [2. Who manages memory, configuration, and lifecycle?](PHILOSOPHY.md#2-who-manages-memory-configuration-and-lifecycle)
- **Decisions:** [006](plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md) RCU registry and snapshot draining.
- **How it works:** [ARCHITECTURE.md](specs/ARCHITECTURE.md#rcu-hot-reload-state-model-and-crash-recovery).

## 3. Failures stop honestly

During a local binary upgrade or planned shutdown, a fresh Daemon starts immediately on a dedicated per-process endpoint for new and idle work while the old Daemon drains running work cleanly to Safe Points and routes finishing requests to its writer endpoint until it exits. When an unexpected hard kill strikes mid-tool-call, recovery ends the Run as interrupted and makes up no result for a dangling call, rather than replaying side effects blindly, leaving judgment to the model on resume.

It costs handing post-crash inspection back to the model instead of hiding interruptions behind automatic replay proxies.

**Ask:** On upgrade or unexpected kill, is every active Session either drained to a Safe Point or recorded with an explicit honest interruption?

- **Stance:** [3. What belongs to code, and what belongs to the model?](PHILOSOPHY.md#3-what-belongs-to-code-and-what-belongs-to-the-model)
- **Decisions:** [005](plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md) zero-downtime upgrade; [006](plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md) crash recovery boundary.
- **How it works:** [ARCHITECTURE.md](specs/ARCHITECTURE.md#daemon-lifecycle-upgrades-and-thermodynamics).

## 4. Everything is a shared service

Rather than giving each Session an isolated process and private tool copies, the Harness composes six decoupled logical Go services: Session and Orchestration, Service Registry, MCP Pool, Shared Sandbox and Execution, Store, and Model Gateway. Concurrent Sessions and delegated sub-agents run on goroutines in one local Daemon over shared MCP connections and one shared sandbox, coordinating asynchronously across flat Sessions via metadata and completion notices while preserving clean boundaries for multi-node cloud deployment.

It costs shared fate inside one Daemon process and strict discipline to avoid polluting shared services with session-specific mutable state.

**Ask:** Does starting another Session or sub-agent reuse the shared sandbox, shared MCP pool, and shared orchestration layer without spawning processes?

- **Stance:** [1. Is a harness an app or a service cluster?](PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Decisions:** [006](plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md) microservice-cluster harness and shared layers.
- **How it works:** [ARCHITECTURE.md](specs/ARCHITECTURE.md#ownership-split-and-logical-services).

## 5. Code tracks facts, the Agent reports intent

Every deterministically observable state — Session lifecycle, live execution activity, modified file diffs, read files, loaded skills, MCP server status, sub-agent trees, background tasks, and exact token and cost accounting — belongs to code at zero token cost. The Agent reports only sparse semantic state (conversation title, intent status, and structured step progress) via a single optional tool, skipping trivial turns; a report counts once the tool accepted it, and code changes none of it when a Run finishes or stops. Built-in environment tools stay minimal: read, write, edit, and shell execution (which also handles search), paired with crisp protocol tools and zero blocking approval modals.

It costs semantic steps sparser than fixed code templates when an Agent emits no progress on a trivial exchange, and a step that stays in progress after its Run when the Agent did not close it.

**Ask:** Are we asking the model to track a fact or call a wrapper that code or a shell command can already observe directly?

- **Stance:** [3. What belongs to code, and what belongs to the model?](PHILOSOPHY.md#3-what-belongs-to-code-and-what-belongs-to-the-model); [4. Who stands between the Agent and a tool?](PHILOSOPHY.md#4-who-stands-between-the-agent-and-a-tool)
- **Decisions:** [006](plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md) state split and minimal built-in tools.
- **How it works:** [ARCHITECTURE.md](specs/ARCHITECTURE.md#rcu-hot-reload-state-model-and-crash-recovery).

## 6. Memory follows caches and leases, not manual cleanup

Navigation stays conversation-only in the desktop UI for v0.1, deferring manual archive states and workspace trees until daily work calls for them. Memory leaves automatically once an idle Session's provider prompt cache cools past its idle threshold (default 30 minutes), dropping live goroutines and structs while leaving the complete Record whole on disk (`Set Aside`) for instant reload when opened. At the process level, active clients, runs, background tasks, and warm cached Sessions hold leases; once all leases clear, the Daemon exits cleanly down to zero memory.

It costs manual memory-flush buttons, trusting timeout thresholds and lease accounting to reclaim RAM accurately.

**Ask:** Can idle Sessions evict completely from memory and an idle Daemon exit without asking the user to archive anything?

- **Stance:** [2. Who manages memory, configuration, and lifecycle?](PHILOSOPHY.md#2-who-manages-memory-configuration-and-lifecycle)
- **Decisions:** [005](plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md) cache eviction and lease-based daemon exit.
- **How it works:** [ARCHITECTURE.md](specs/ARCHITECTURE.md#daemon-lifecycle-upgrades-and-thermodynamics).

## 7. Gotato Runtime through its public API only

`apps/desktop` lives in its own Go module using only Gotato Runtime's public packages, verified on every test run by import boundary tests barring internal runtime packages. Orchestration hierarchies (`Sub-agents`), semantic session state (`Title`, `Status`, `Progress`), and shared sandboxes stay in application composition over flat `core.Session` metadata rather than leaking application role types into the core library. Missing runtime primitives are designed cleanly into the root module first under runtime rules.

It costs keeping cross-cutting abstractions honest instead of taking shortcuts across internal packages in the same checkout.

**Ask:** Does this belong strictly to `apps/desktop` over Runtime's public API, without adding application roles or desktop assumptions to Runtime?

- **Stance:** [6. Why stay outside the runtime library?](PHILOSOPHY.md#6-why-stay-outside-the-runtime-library)
- **Decisions:** [001](plan/decisions/001-the-desktop-app-and-harness-live-in-the-gotato-monorepo.md) monorepo module boundary; [007](plan/decisions/007-tiered-evaluation-pipeline-at-repo-root.md) standalone root evaluation module.
- **How it works:** [ARCHITECTURE.md](specs/ARCHITECTURE.md#import-boundaries).

## 8. One zero-cgo binary and a native window

Gotato Desktop builds as a single zero-cgo executable whose default mode launches the native MyGo window Client (with no webview, HTML, or JavaScript) and spawns itself as the background Daemon when no local Daemon answers. Headless runner entry points share the exact same Go module without linking UI dependencies, keeping one codebase and one toolchain across platforms while fixing any failing text, selection, or IME behavior natively in Go.

It costs owning every rich-text layout, code block, selection range, and Chinese input-method quirk directly in Go rather than delegating to a browser engine.

**Ask:** Does this compile in one zero-cgo Go binary and draw every screen element natively without embedded web views?

- **Stance:** [5. How native must the desktop client be?](PHILOSOPHY.md#5-how-native-must-the-desktop-client-be)
- **Decisions:** [002](plan/decisions/002-the-window-is-native-ui-with-no-webview-to-fall-back-on.md) native UI with no webview fallback; [004](plan/decisions/004-one-go-module-until-someone-outside-imports-the-harness.md) one Go module; [005](plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md) single-binary self-spawn.
- **How it works:** [UIUX.md](specs/UIUX.md).
