# 006. Microservice-cluster harness with RCU registry and shared layers

Decided: 2026-11-29

---

## The problem

A general-purpose agent harness running multiple concurrent Sessions needs shared execution sandboxes, shared MCP servers and resources, multi-agent coordination, zero-disruption configuration updates, clear observability, a minimal reliable built-in toolset, and predictable crash semantics — all without introducing role types or application state machines into Gotato Runtime or breaking provider prompt-cache prefixes mid-Run.

---

## The choice

The harness is organized as a logical cluster of decoupled Go services that run in-process inside the Daemon at nanosecond call cost on a desk and can deploy as independent network services in the cloud over the same contracts:

- **Six decoupled logical services with three shared layers:**
  1. **Session & Orchestration Service (Shared Orchestration Layer):** Manages `host.Runner`, multi-agent delegation, cross-session messaging, asynchronous completion wakeups via Gotato `Notice`, and future scheduled work over flat `gotato.Session` instances whose parent/child lineage and roles live strictly in `Session.Metadata`.
  2. **Service Registry:** Compiles skills, rules, and MCP definitions into immutable catalog snapshots.
  3. **MCP Pool Service (Shared MCP Servers & Resources):** Holds one shared connection per configured MCP server and shared resource handle across all Sessions via `adapter/mcp`.
  4. **Shared Sandbox / Execution Service (Shared Sandbox Layer):** Executes file and shell operations plus long-running background tasks with a shared workspace/sandbox boundary and resource ledger.
  5. **Store Service:** Persists Records, snapshots, and `Liveness` / `Claim` metadata to local files (or SQLite later).
  6. **Model Gateway:** Bridges requests and responses over `model`.
- **RCU Service Registry for zero-disruption hot reload:** Active catalog state lives behind an immutable `CatalogSnapshot` referenced via `atomic.Pointer[CatalogSnapshot]`. Each Run calls `Acquire()` at start to pin its snapshot and `Release()` at Run end. Disk or config edits compute a diff against the active snapshot, reuse unchanged MCP connections, publish the next snapshot atomically for subsequent Runs, and drain retired MCP clients only once the previous snapshot's reference count hits zero. Users never run a reload command, and in-flight prompt prefixes never shift.
- **Objective code state machine vs Agent-reported semantic state:** Anything deterministically observable by code is maintained by code at zero token cost (`Lifecycle`, live `Activity`, `Changed files` / `Files` / `Loaded skills` / `MCP servers` / `Sub-agents` / `Background tasks`, and exact token/cost/latency metrics). Only semantic intent fields — `Title`, `Status`, and `Progress` (`steps: [{label, state: pending|in_progress|done|blocked}]`, with counts and percentages computed by code) — are updated by the Agent through one unified protocol tool (`update_session`), skipped on trivial turns, and shown as the tool accepted them: code rewrites nothing the Agent reported. Semantic state and messages share one timeline via Runtime custom app-event support once available (`docs/runtime/plan/ISSUES.md` `I3`).
- **Minimal built-in tools and protocol tools:** The environment toolset has 4 tools: `read`, `write`, `edit`, and `bash` (covering both foreground commands and background tasks; file/content search such as `rg`, `fd`, and `find` runs directly through `bash`, with no dedicated `search` tool). Harness coordination adds explicit protocol tools: `update_session`, `load_skill`, `spawn_agent`, `send_message`, and `read_agent`.
- **Explicit crash recovery boundary:** A planned shutdown drains active Runs to Safe Points, and a local upgrade leaves them to finish in the old Daemon. An unexpected hard termination (`SIGKILL` or power loss) leaves no implicit replay: the Run is ended as interrupted, no result is stored for a dangling `ToolCallStarted`, and recovery judgment is handed to the model rather than attempting speculative tool replay.

---

## Not chosen

- **Per-session subprocesses or unshared tool sandboxes:** Duplicates MCP servers, files, and orchestration state while scaling poorly under concurrent multi-agent runs.
- **Global locks or user-triggered reload commands:** Disrupts running Sessions or invalidates provider prompt caches mid-Run.
- **Runtime `Subagent` or `Progress` types:** Violates Gotato Runtime's flat-Agent contract; hierarchy and harness state belong in the application layer.
- **Dedicated `search` tool or automatic post-`SIGKILL` tool replay:** Adds a redundant tool surface and fragile idempotency proxies where `bash` and model inspection are simpler and safer.

---

## Consequences

- Concurrent Sessions and multi-agent sub-sessions share sandboxes, MCP connections, and orchestration natively in one Go process locally and scale cleanly across pods in the cloud.
- Every Session view displays reliable real-time state even if the model omits optional `update_session` calls or restarts after a crash.
- Gotato Runtime needs one generic, semantics-free capability to append application custom events or mid-Run metadata updates onto `record.Record` and SSE subscriptions (`I3`), keeping UI timeline streaming unified.
