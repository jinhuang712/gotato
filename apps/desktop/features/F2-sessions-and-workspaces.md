# F2: Sessions and Workspaces

```text
F2: Sessions, Client–Daemon, and Multi-Agent
├── F2.1: Workspaces — project scope for configuration; multi-Workspace sidebar trees deferred past v0.1
├── F2.2: Session list — conversation-only sidebar list with live lifecycle & activity indicators
├── F2.3: Session lifecycle, Detach, and zero-downtime upgrade — SSE after_seq resume & Safe-Point Daemon draining
├── F2.4: Local storage and crash recording — durable Record with honest SIGKILL interruption capture
├── F2.5: Automatic Set Aside — 30 min / cold prompt cache eviction & lease-based Daemon exit
├── F2.6: Many Sessions at once — concurrent goroutines sharing Sandbox, MCP Pool, and Orchestration
├── F2.7: A quick Session for a small job — started in one step
├── F2.8: Self-reporting sessions — code objective state plus agent semantic Title/Status/Progress
└── F2.9: Multi-agent orchestration — flat-Session sub-agents, cross-session messaging, and Notice wakeups
```

A Session is one conversation running inside the Harness Daemon. This group covers conversation navigation, Client–Daemon Detach/Reattach and zero-downtime upgrades, automatic memory and lease management, multi-agent coordination over flat Gotato Sessions, and the split between deterministic code state and Agent-reported semantic intent ([UI/UX spec](../specs/UIUX.md), [Architecture](../specs/ARCHITECTURE.md)).

---

## F2.1: Workspaces

A Workspace identifies a project directory scope for configuration layers (`Global`, `Workspace`, `Folder`) and Sandbox execution boundaries. For `CP2`–`CP4` (v0.1), navigation stays strictly **conversation-only** in the left sidebar; multi-Workspace sidebar trees and cross-project workspace switching are deferred until daily use asks for them.

**Stories** (1):

- A conversation carries project rules, skills, and execution directory scope cleanly without cluttering the sidebar with folder trees before they are needed.

---

## F2.2: Session list

The left sidebar presents a flat conversation-only list showing each Session's title (refined by Agent semantic `Title`), relative timestamp (`now`, `12m`, `2h`), and live objective indicator (`●` running). Selecting any conversation attaches the center reading column; if that Session was `Set Aside`, the Daemon loads its Record transparently from disk.

**Stories** (1):

- The person looks over open conversations, switches between concurrent tasks, or returns to a week-old thread with one click.

---

## F2.3: Session lifecycle, Detach, and zero-downtime upgrade

The native window is a pure Client speaking HTTP + JSON + SSE (`after_seq` resumable streams) over a per-PID Unix domain socket (`~/.gotato/run/daemon-<pid>.sock`) spawned automatically by `cmd/gotato-desktop`.

- **Detach and Reattach:** Closing, restarting, or crashing the window drops only the socket stream; active Runs and sub-agents continue inside the Daemon, and reopening reattaches via `after_seq` without duplicate or lost Events.
- **Zero-downtime local upgrade:** Upgrading `cmd/gotato-desktop` immediately launches a fresh Daemon on a new per-PID socket for new or idle Sessions while the previous Daemon refuses new claims and drains running Runs cleanly to **Safe Points**. Runtime `NotWriter` routes client requests for still-finishing Runs to the old Daemon's socket until they settle.
- **Manual Done / Archived deferred:** Conversations are never hidden behind manual archive lists in v0.1; memory release is handled automatically by [F2.5](#f25-idle-sessions-leave-memory).

- **Stance**: [1. Is a harness an app or a service cluster?](../PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Design**:
  - [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)
  - [3. Failures stop honestly](../DESIGNS.md#3-failures-stop-honestly)
- **Why**:
  - [005: Client–Daemon separation with single-binary self-spawn](../plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md)

**Stories** (2):

- The person restarts or upgrades the desktop app mid-Run without losing in-progress agent work.
- The person closes the laptop app window while long-running background commands settle cleanly in the Daemon.

---

## F2.4: Local storage and crash recording

Every Turn and Event persists to Gotato's disk file store as it happens (`store.Records`). Planned stops or upgrades drain cleanly to Safe Points ([F2.3](#f23-session-lifecycle-detach-and-zero-downtime-upgrade)). If the Daemon suffers an unexpected `SIGKILL` or power loss mid-tool-call, the call stays interrupted: at the next load the runtime answers any dangling `ToolCallStarted` with a result stating that side effects are unknown, and recovery judgment is handed back to the model rather than performing speculative automatic tool replays ([decision 015](../plan/decisions/015-an-interrupted-call-is-left-to-the-model.md)).

- **Stance**: [3. What belongs to code, and what belongs to the model?](../PHILOSOPHY.md#3-what-belongs-to-code-and-what-belongs-to-the-model)
- **Design**:
  - [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)
  - [3. Failures stop honestly](../DESIGNS.md#3-failures-stop-honestly)

**Stories** (1):

- After a sudden crash during a shell edit, the Session resumes transparently with an accurate record of the interruption so the Agent inspects actual disk state before acting again.

---

## F2.5: Idle Sessions leave memory

Idle memory reclamation is automatic (`Set Aside`): once an idle Session's provider prompt cache has cooled and it has sat idle past its threshold (default **30 minutes**), the Daemon drops all in-memory state (`0` goroutines, `0` retained RAM) while keeping its full Record whole on disk. Reopening it loads seamlessly from disk.

At the process level, the Daemon tracks active leases (connected UI Clients, running Runs or sub-agents, active background tasks, warm Sessions with live caches, active remote listeners/schedulers) and exits cleanly down to `0 MB` after a short grace period once all leases expire.

- **Stance**: [2. Who manages memory, configuration, and lifecycle?](../PHILOSOPHY.md#2-who-manages-memory-configuration-and-lifecycle)
- **Design**:
  - [6. Memory follows caches and leases, not manual cleanup](../DESIGNS.md#6-memory-follows-caches-and-leases-not-manual-cleanup)
- **Why**:
  - [005: Client–Daemon separation with single-binary self-spawn](../plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md)

**Stories** (2):

- The person leaves twenty conversations untouched after a workday; thirty minutes later caches cool, Sessions `Set Aside` onto disk, and once the window closes the Daemon exits to `0 MB`.
- Opening a week-old conversation reloads it invisibly from disk without searching archive bins.

---

## F2.6: Many Sessions at once

Concurrent Sessions and sub-agents run in parallel inside the Daemon's logical service cluster, sharing the Shared Sandbox execution layer, Shared MCP Pool, and Shared Orchestration layer. One more Session costs a goroutine and metadata rather than an OS process or duplicate MCP servers.

- **Stance**: [1. Is a harness an app or a service cluster?](../PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)

**Stories** (1):

- Three Agents run concurrently across independent subtasks in one project without spawning three MCP server trees.

---

## F2.7: A quick Session for a small job

The person opens a lightweight launcher (`⌘K`, `S5` in `UIUX.md`) to start an isolated small-context Session in one step for a quick check or question, leaving the active conversation untouched. Exact launcher surface and result-return options stay open in [TODO.md](../plan/TODO.md#p2discussion-how-a-quick-session-for-a-small-job-starts).

- **Stance**: [1. Is a harness an app or a service cluster?](../PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)

**Stories** (1):

- The person hands a side question to a fresh Agent without polluting their main conversation's Context.

---

## F2.8: Self-reporting sessions

Every Session combines an authoritative **Code State Machine** with sparse **Agent-reported Semantic State**:

- **Objective state (code-maintained, zero tokens):** `Lifecycle` (`created`, `idle`, `running`, `draining`, `set_aside`, `deleted` + `last_run_outcome`), live `Activity` (`idle`, `compacting`, `waiting_model`, `streaming_reply`, `running_tool`, `waiting_subagents`), resource ledger (`Changed files`, `Files`, loaded `Skills`, attached `MCP servers`, `Sub-agents`, `Background tasks`), and exact token/cache/cost/latency metrics.
- **Semantic state (agent-reported via `update_session`):** `Title` (concise task topic), `Status` (current intent), and `Progress` (`steps: [{label, state: pending|in_progress|done|blocked}]`, with counts/percentages computed by code). Simple Q&A turns skip calling `update_session`. A report counts once the tool accepted it, code changes none of it when a Run fails or finishes, and the Agent is told when the person's own title is shown in place of the one it reported.

- **Stance**: [3. What belongs to code, and what belongs to the model?](../PHILOSOPHY.md#3-what-belongs-to-code-and-what-belongs-to-the-model)
- **Design**:
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)
- **Why**:
  - [006: Microservice-cluster harness with RCU registry and shared layers](../plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md)

**Stories** (1):

- The UI shows accurate live file changes, elapsed timers, and semantic multi-step progress without wasting prompt tokens on deterministic bookkeeping.

---

## F2.9: Multi-agent orchestration

Parent Agents delegate parallel or isolated subtasks to sub-agents (`spawn_agent`, `send_message`, `read_agent`) managed by the Daemon's Shared Orchestration Layer:

- **Flat Runtime identity:** Main and Sub Sessions are identical `core.Session` instances; parent/child lineage, roles, and aggregation state live strictly in `Session.Metadata` ([DESIGNS.md → 7](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)).
- **Clean Context & asynchronous Notice wakeup:** Sub-agents launch with a clean isolated Context seeded by an explicit `brief` and references, share the Sandbox and MCP Pool, accept standard `Steer`/`Interrupt`/`Abort` controls, and wake their parent cleanly upon completion via Gotato `Notice`.

- **Design**:
  - [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
- **Why**:
  - [006: Microservice-cluster harness with RCU registry and shared layers](../plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md)

**Stories** (1):

- A coordinator Session spawns three worker sub-agents with isolated contexts, gets notified asynchronously as each completes, and shows all sub-agent statuses in the Overview sidebar.
