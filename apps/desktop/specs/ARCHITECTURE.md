# Gotato Desktop — Architecture

Gotato Desktop separates a native Go UI Client (the module `apps/desktop`) from a decoupled Harness Daemon (the module `harness`, at the repository root) built on top of [Gotato Runtime](../../../docs/runtime/specs/ARCHITECTURE.md). Everything an Agent needs executes inside the Daemon; the native window, headless command, and remote clients speak HTTP + JSON + SSE to that same logical cluster ([005](../plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md), [006](../plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md)).

## Component map

```text
  clients                 cmd/gotato-desktop (window/)     cmd/gotato-run (JSONL)     Remote HTTPS clients
                                │                                  │                          │
  transport                     └──────────────────────────────────┴──────────────────────────┘
                                HTTP/1.1 + JSON + SSE (after_seq) via adapters/http
                                Local: ~/.gotato/run/daemon-<pid>.sock (0600) · Remote: HTTPS + auth
                                                                   │
  daemon cluster          cmd/gotato-desktop daemon ──► harness/ (in-process logical services locally;
                            ├── Session & Orchestration Service   multi-service ready in cloud)
                            ├── Service Registry (RCU atomic.Pointer + RefCount Connection Draining)
                            ├── MCP Pool Service (Shared MCP Servers & Resources via adapters/mcp)
                            ├── Shared Sandbox / Execution Service (read, write, edit, bash, bg tasks)
                            ├── Store Service (Record persistence, Liveness, Claim/Epoch, snapshots)
                            └── Model Gateway (model bridge)
                                                                   │
  public API boundary                                              ▼  (checked by harness/boundary_test.go)
                          Gotato Runtime (models, core, runtime/{record,store,profile,host}, adapters/http, adapters/mcp)
```

`cmd/gotato-desktop` opens the window as a Client that finds the Daemon or starts it, and `cmd/gotato-desktop daemon` runs the Daemon ([008](../plan/decisions/008-a-client-derives-a-sessions-state-from-its-stream.md)). The table lists the packages of the two modules and what each holds: those under `harness/` are the module `harness`, which carries no window, and `timeline` and `window` are the module `apps/desktop`. `cmd/gotato-run` is built from `harness`, and `cmd/gotato-desktop` from `apps/desktop`.

| Package | Holds |
|---|---|
| `harness/contract` | The names both sides read: tool IDs and arguments, the keys of a tool result's facts, the Agent's semantic state, and the Daemon's routes and JSON |
| `timeline` | The pure fold of a Session's Events into what a Client shows: items, the Run and its Activity, the semantic state, the queue, the ledger and the Context |
| `harness/client` | The Go client of the HTTP and server-sent-event contract: typed calls, a stream that reattaches, and finding or starting the Daemon |
| `window` | The native views, built on `timeline` and one `Backend` interface that `harness/client` fills |
| `harness` | The service: `host.Runner` on the file store, one profile for each model and effort, and the routes that start a Run on the Daemon's side |
| `harness/daemon` | The process around the service: the per-PID socket, the leases and the end with the last one |
| `harness/local` | The assembly of the services a desk runs, shared by the Daemon and the headless command |
| `harness/sandbox` | The 4 environment tools and the background tasks |
| `harness/registry` | Rules and skills compiled into snapshots that a Run pins |
| `harness/protocol` | The protocol tools `update_session` and `load_skill` |
| `harness/accounts` | One person's keys and choices: the key file and the choices file, read and written, which models are shown and which is the default. It gives the harness its models, on the providers of the module `models` |

The MCP Pool, the multi-agent tools of the Orchestration Service and the upgrade beside a running Daemon are not built yet; the sections below describe them as designed.

## Import boundaries

Two constraints from [DESIGNS.md](../DESIGNS.md) and the layers of the repository ([011](../plan/decisions/011-one-door-into-the-daemon-and-one-into-the-runtime.md), [012](../plan/decisions/012-the-providers-are-a-module-and-a-persons-choices-are-the-harnesss.md)) are enforced mechanically on every check run by two tests, each in the module it guards ([013](../plan/decisions/013-the-harness-is-a-module-of-its-own.md)): `harness/boundary_test.go` at the repository root and [boundary_test.go](../boundary_test.go) here.

- **Public Runtime API only ([R3](../plan/GOALS.md#r3-public-api-of-the-runtime-only)):** No Go file of `harness` or of `apps/desktop` may import `github.com/jinhuang712/gotato/internal/`, with one exception: a test file may import the test kit, `internal/testkit`. Missing capabilities (such as mid-Run custom application events in `record.Record`, tracked in `docs/runtime/plan/ISSUES.md` `I3`) are added to Gotato Runtime's public API first ([001](../plan/decisions/001-the-desktop-app-and-harness-live-in-the-gotato-monorepo.md)).
- **UI-free harness ([R2](../plan/GOALS.md#r2-the-harness-imports-no-window)):** No Go file of the module `harness` may import anything of `apps/desktop` or `github.com/egoist/mygo`, and neither is among what the module depends on. Both binaries build cleanly and run all harness logic with zero UI dependencies ([003](../plan/decisions/003-a-headless-command-and-no-terminal-ui.md), [004](../plan/decisions/004-one-go-module-until-someone-outside-imports-the-harness.md)).

- **One door into the Daemon:** The handler serves the Daemon's own routes and 6 routes of the runtime's HTTP API, the ones a Client calls (the health check, and the stream, the context, compact, abort and delete of one Session), which `harness/contract` names; every other path answers 404.
- **One door into the runtime:** The harness reaches the runtime through `host.Runner`. A list in the test names the 3 files that may import the runtime's `store`, each with its reason: the one that builds the stores, one that names a type of the Runner's API, and `recover.go`, which ends the Run a stopped Daemon left running.
- **The harness's own package knows no provider:** the package `harness` imports neither `models/catalog`, `models/provider` nor `harness/accounts`; it asks for models through an interface it declares, and `harness/local` gives it `accounts`.
- **The Client's side stays apart:** `harness/contract` imports nothing of the repository; `harness/client` imports, of the harness, only `contract`; `timeline` imports no window and, of the harness, only `contract`; and the window imports, of the harness, only `client` and `contract`. Only `cmd/gotato-desktop` and the tests at the root of `apps/desktop` import the harness's other packages.
- **The harness tier carries no UI:** A test lists everything the module `harness` depends on, `cmd/gotato-run` included, and fails when the window or the UI toolkit is among it.

## Ownership split and logical services

| Layer / Service | Location | Owns | Must not own |
|---|---|---|---|
| **Entry points** | `cmd/gotato-desktop/`, `harness/cmd/gotato-run/` | Client startup, Daemon self-spawn (`os.Executable()` with `Setsid: true` when no Daemon socket answers), `daemon` mode, JSONL output | Business logic, tool loops, state machines |
| **Client Window** | `window/` | Native Go UI views (`mygo/ui`), scroll/selection state, composer draft, SSE reconnect UI, projection of streamed + settled events | Tool execution, MCP connections, Session ownership, config parsing |
| **Session & Orchestration Service** | `harness/` | `host.Runner` admission, multi-agent `spawn_agent`/`send_message`/`read_agent`, parent/child metadata (`Session.Metadata`), `Notice` completion wakeups, Objective State Machine, the Agent's Semantic State as reported, lease manager | `window/` or MyGo imports; UI layout state; Runtime internal shortcuts |
| **Service Registry & MCP Pool** | `harness/` | `atomic.Pointer[CatalogSnapshot]`, file watching/diffing, per-Run `Acquire`/`Release`, shared MCP client pool (`adapters/mcp`), Connection Draining on snapshot retirement | Direct UI updates; rewriting an in-flight Run's prefix |
| **Shared Sandbox / Execution Service** | `harness/` | Shared workspace execution for minimal env tools (`read`, `write`, `edit`, `bash`), background tasks, changed-file & read-file ledger | Dedicated `search` tool; per-tool approval prompts |
| **Store Service & Model Gateway** | `harness/`, `harness/accounts` | File store (later SQLite if needed), `Liveness`, `Claim`/`Epoch`, `adapters/http` SSE transport, a person's keys and choices over the providers of `models` | UI-specific state; custom runtime forks; knowledge of a provider |
| **Gotato Runtime** | the modules `models`, the root and `adapters/*` | Loop, `Session`, `Record`, Context builder, Compaction, `host.Runner` Claim/Drain/`NotWriter`, HTTP/SSE adapter, MCP adapter | `Subagent` / `Progress` types, coding tools, UI views |

## Daemon lifecycle, upgrades, and thermodynamics

1. **Single-binary self-spawn (`005`):** When the user launches `gotato-desktop`, the UI Client scans `~/.gotato/run/daemon-*.sock` for a healthy Daemon matching its binary version (or running active Sessions). If none exists, it spawns `os.Executable() daemon` in a detached process session (`Setsid: true`), waits for socket readiness, and connects over Unix domain socket (`0600`).
2. **Detach and Reattach:** Closing, restarting, or crashing `window/` only closes the Client socket connection. Active Runs and sub-agents keep executing inside the Daemon and persist every event with monotonic sequence numbers. Reattaching opens an SSE subscription (`after_seq`) and restores streamed + settled state seamlessly.
3. **Zero-downtime local upgrade:** Upgrading `gotato-desktop` lets the new UI Client spawn a new-version Daemon immediately on a fresh `daemon-<newpid>.sock` serving all new and idle Sessions from shared disk `Store`. Active Runs still pinned to the old Daemon return `NotWriter` carrying the old Daemon's socket address while the old Daemon drains running Runs to **Safe Points** (active tool call finished, Turn persisted, Claim released) and exits once drained.
4. **Thermodynamic eviction (`Set Aside`) and lease exit:** An idle Session leaves memory (`Set Aside` — 0 goroutines, 0 retained RAM, full Record intact on disk) once its provider prompt cache has gone cold and it has been idle past the threshold (default **30 minutes**). The Daemon itself tracks active leases (connected Client, active Run/sub-agent, running background task, warm Session with live prompt cache, or active listener/scheduler) and exits cleanly to `0 MB` after a short grace window once every lease expires.

## RCU hot reload, state model, and crash recovery

1. **RCU Service Registry (`006`):** Configuration on disk (Global/Workspace/Folder layers) compiles into an immutable `CatalogSnapshot` published through `atomic.Pointer[CatalogSnapshot]`. Each Run calls `Acquire()` on start and `Release()` on settle, keeping its system instructions, skills, and MCP tools identical across every Turn so provider prompt caches hold. Edits on disk diff against the active snapshot, reuse untouched MCP server connections, swap in the updated snapshot atomically for subsequent Runs, and drain/close retired MCP clients once the previous snapshot's reference count drops to zero.
2. **Objective code state vs Agent semantic state (`006`):**
   - **Code State Machine (0 token cost, always authoritative):** `Lifecycle` (`created`, `idle`, `running`, `draining`, `set_aside`, `deleted` + `last_run_outcome`), live `Activity` (`idle`, `compacting`, `waiting_model`, `streaming_reply`, `running_tool`, `waiting_subagents`), `Changed files` / `Files` / `Skills` / `MCP servers` / `Sub-agents` / `Background tasks`, and exact `tokens`/`cost`/`latency` telemetry.
   - **Agent Semantic State (`update_session`):** Optional unified tool reporting `Title`, `Status`, and `Progress` (`steps: [{label, state: pending|in_progress|done|blocked}]` with percentages computed by code). Trivial turns skip it; a report counts once the tool accepted it, and code changes none of it when Runs stop or fail. Both persist on the unified Record/SSE stream once Gotato Runtime adds generic mid-Run app events (Runtime `I3`).
3. **Multi-agent orchestration (`006`):** `spawn_agent`, `send_message`, and `read_agent` create and drive ordinary `core.Session` instances with parent/child lineage stored in `Session.Metadata`. Sub-agents start with fresh isolated context plus an explicit brief/references and notify their parent asynchronously via Gotato `Notice`.
4. **Crash recovery boundary (`006`):** Planned stops or upgrades drain to Safe Points cleanly. Unexpected `SIGKILL` or power loss leaves an uncommitted mid-tool boundary: on recovery, code ends the Run as interrupted and stores no result for a dangling `ToolCallStarted`; the runtime answers it at the next load, noting unknown external side effects, and recovery judgment goes back to the model rather than to a blind automatic tool replay ([015](../plan/decisions/015-an-interrupted-call-is-left-to-the-model.md)).

## Testing architecture

- **Offscreen window tests (`window/*_test.go`):** Driven by `ui.NewTester` against a fake `Backend` and a channel-backed `post` queue so UI tests run deterministically without opening a macOS window. Snapshot tests draw each screen in both appearances and write PNG files when `GOTATO_SNAPSHOT_DIR` is set.
- **End-to-end test (`e2e_test.go`):** One offscreen window on a real Daemon over a Unix socket, with a scripted model and the real tools: a task is typed, a file changes on disk, a second window reattaches, and a second Daemon lists the conversation from disk.
- **Boundary tests (`harness/boundary_test.go`, `boundary_test.go`):** AST-level import checks run under `go test` on every CI run.
- **Daemon, RCU, and harness tests (the module `harness`: `cmd/gotato-run/*_test.go` and its packages):** Tested against temporary workspace directories, fake/fault models, SSE `after_seq` reconnects, multi-daemon `NotWriter`/drain upgrades, and `SIGKILL` record recovery (`Tier 0` checks).
- **Performance probes (`CP2.1`, `I3`):** Frame render timings are collected via `MYGO_FRAME_STATS` during long-conversation streaming (`M5`) and scrolling (`M6`) benchmarks; cross-module benchmarks and competitor CLI runs live in `/eval/` ([GOALS.md](../plan/GOALS.md)).
