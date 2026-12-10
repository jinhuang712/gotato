# Harness — Architecture

The harness is a decoupled Daemon (the module `harness`, at the repository root), apart from every Client such as the native window (the module `apps/desktop`), and built on top of [Gotato Runtime](../../runtime/specs/ARCHITECTURE.md). Everything an Agent needs executes inside the Daemon; the native window, headless command, and remote clients speak HTTP + JSON + SSE to that same logical cluster ([005](../plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md), [006](../plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md)).

## Where the harness runs

The table shows the harness as a service and the two places it is meant to run, with the code that holds each.

| Where | What it is | In code | State |
|---|---|---|---|
| The service | Sessions and their Runs, the registry, the sandbox, the tools and the routes, with no window | `harness`, `harness/contract`, `harness/protocol`, `harness/postoffice`, `harness/registry`, `harness/workspaces`, `harness/sandbox`, `harness/web`, `harness/softceiling` | a first cut is built |
| On a desk | One Daemon for one person: a per-PID Unix socket, a Client that finds or starts it, leases and the end with the last one, and the person's keys and choices in files | `harness/local`, `harness/daemon`, `harness/accounts` | a first cut is built |
| On a server | The same service behind HTTPS | none yet | planned, [F7.3: The harness on a server](../features/F7-remote-and-extensions.md#f73-the-harness-on-a-server) |

## Component map

```text
  clients                 cmd/gotato-desktop (window/)     cmd/gotato-run (text, JSONL)  Remote HTTPS clients
                                │                                  │                          │
  transport                     └──────────────────────────────────┴──────────────────────────┘
                                HTTP/1.1 + JSON + SSE (after_seq) via adapters/http
                                Local: ~/.gotato/run/daemon-<pid>.sock (0600) · Remote: HTTPS + auth
                                                                   │
  daemon cluster          cmd/gotato-desktop daemon ──► harness/ (in-process logical services locally;
                            ├── Session & Orchestration Service   multi-service ready in cloud)
                            ├── Service Registry (RCU atomic.Pointer + RefCount Connection Draining)
                            ├── MCP Pool Service (Shared MCP Servers & Resources via adapters/mcp)
                            ├── Shared Sandbox / Execution Service (read, write, edit, bash, view, bg tasks)
                            ├── Store Service (Record persistence, Liveness, Claim/Epoch, snapshots)
                            └── Model Gateway (model bridge)
                                                                   │
  public API boundary                                              ▼  (checked by harness/boundary_test.go)
                          Gotato Runtime (models, core, runtime/{record,store,profile,host}, adapters/http, adapters/mcp)
```

`cmd/gotato-desktop` opens the window as a Client that finds the Daemon or starts it, and `cmd/gotato-desktop daemon` runs the Daemon ([008](../plan/decisions/008-a-client-derives-a-sessions-state-from-its-stream.md)). `cmd/gotato-run` is a Client the same way, with `gotato-run daemon` as its Daemon, and with `--temporary` it runs the service in its own process instead. The table lists the packages of the module `harness`, which carries no window, and what each holds; the packages of the window are in [the app's architecture](../../../apps/desktop/specs/ARCHITECTURE.md). `cmd/gotato-run` is built from `harness`, and `cmd/gotato-desktop` from `apps/desktop`.

| Package | Holds |
|---|---|
| `harness/contract` | The names both sides read: tool IDs and arguments, the keys of a tool result's facts, the Agent's semantic state, and the Daemon's routes and JSON |
| `harness/client` | The Go client of the HTTP and server-sent-event contract: typed calls, a stream that reattaches, and finding or starting the Daemon |
| `harness/timeline` | The pure fold of a Session's Events into the state a Client shows: the conversation as items, with what each text of a reply is, the Run and its Activity, the semantic state, the queue, the ledger and the Context. It gives facts; how they look, and any guess, is the Client's |
| `harness` | The service: `host.Runner` on the file store, one profile for each model and effort, the routes that start a Run on the Daemon's side, and `peers.go`, which forwards a request to the other Daemon of the desk that runs its Session |
| `harness/daemon` | The process around the service: the per-PID socket, the leases and the end with the last one |
| `harness/local` | The assembly of the services a desk runs, shared by the Daemon and the headless command |
| `harness/sandbox` | The 4 environment tools, `view` and the background tasks |
| `harness/web` | `web_search` with the search services that ship and the person's own, and `web_fetch` with the turning of a page into Markdown |
| `harness/registry` | Rules and skills compiled into snapshots that a Run pins |
| `harness/mcppool` | The MCP servers of the person's `mcp.json`, one ToolSet each through `adapters/mcp`, shared by every Session: read when a Run is admitted, held by the Run, started on first use and stopped when idle |
| `harness/workspaces` | The files of the named Workspaces: their names, folders and rules, read and changed |
| `harness/protocol` | The protocol tools `update_session` and `load_skill` |
| `harness/postoffice` | The notices a model is sent: the table of every kind with what triggers it, the text of each kind the harness writes, and the Office that hands one to the runtime as written |
| `harness/accounts` | One person's keys and choices: the key file and the choices file, read and written, which models are shown and which is the default. It gives the harness its models, on the providers of the module `models` |
| `harness/softceiling` | The size to compact at that best balances cost and compactions for the person's own work, worked out from the Events of their Sessions: what a compaction makes the model read again, and a replay of the requests at each size ([F4.7](../features/F4-configuration.md#f47-a-suggested-size-to-compact-at)) |

The multi-agent tools of the Orchestration Service are not built yet; the sections below describe them as designed. The MCP Pool is `harness/mcppool`, apart from the Service Registry and with no file watching.

## Import boundaries

Two constraints from [DESIGNS.md](../DESIGNS.md) and the layers of the repository ([011](../plan/decisions/011-one-door-into-the-daemon-and-one-into-the-runtime.md), [012](../plan/decisions/012-the-providers-are-a-module-and-a-persons-choices-are-the-harnesss.md)) are enforced mechanically on every check run by two tests, each in the module it guards ([013](../plan/decisions/013-the-harness-is-a-module-of-its-own.md)): `harness/boundary_test.go` and [apps/desktop/boundary_test.go](../../../apps/desktop/boundary_test.go).

- **Public Runtime API only ([R3](../plan/GOALS.md#r3-public-api-of-the-runtime-only)):** No Go file of `harness` or of `apps/desktop` may import `github.com/jinhuang712/gotato/internal/`, with one exception: a test file may import the test kit, `internal/testkit`. Missing capabilities (such as mid-Run custom application events in `record.Record`, tracked in `docs/runtime/plan/ISSUES.md` `I3`) are added to Gotato Runtime's public API first ([001](../plan/decisions/001-the-desktop-app-and-harness-live-in-the-gotato-monorepo.md)).
- **UI-free harness ([R2](../plan/GOALS.md#r2-the-harness-imports-no-window)):** No Go file of the module `harness` may import anything of `apps/desktop` or `github.com/egoist/mygo`, and neither is among what the module depends on. Both binaries build cleanly and run all harness logic with zero UI dependencies ([003](../plan/decisions/003-a-headless-command-and-no-terminal-ui.md), [004](../plan/decisions/004-one-go-module-until-someone-outside-imports-the-harness.md)).

- **One door into the Daemon:** The handler serves the Daemon's own routes and 6 routes of the runtime's HTTP API, the ones a Client calls (the health check, and the stream, the context, compact, abort and delete of one Session), which `harness/contract` names; every other path answers 404.
- **One door into the runtime:** The harness reaches the runtime through `host.Runner`. A list in the test names the 3 files that may import the runtime's `store`, each with its reason: the one that builds the stores, one that names a type of the Runner's API, and `recover.go`, which ends the Run a stopped Daemon left running.
- **The harness's own package knows no provider:** the package `harness` imports neither `models/catalog`, `models/provider` nor `harness/accounts`; it asks for models through an interface it declares, and `harness/local` gives it `accounts`.
- **The Client's side stays apart:** `harness/contract` imports nothing of the repository; `harness/client` and `harness/timeline` import, of the harness, only `contract`; and the window imports, of the harness, only `client`, `contract` and `timeline`. Only `cmd/gotato-desktop` and the tests at the root of `apps/desktop` import the harness's other packages.
- **The harness tier carries no UI:** A test lists everything the module `harness` depends on, `cmd/gotato-run` included, and fails when the window or the UI toolkit is among it.

## Ownership split and logical services

| Layer / Service | Location | Owns | Must not own |
|---|---|---|---|
| **Entry points** | `cmd/gotato-desktop/`, `harness/cmd/gotato-run/` | Client startup, Daemon self-spawn (`os.Executable()` with `Setsid: true` when no Daemon socket answers), `daemon` mode, the command's flags, text and JSONL output | Business logic, tool loops, state machines |
| **Session & Orchestration Service** | `harness/` | `host.Runner` admission, multi-agent `spawn_agent`/`send_message`/`read_agent`, parent/child metadata (`Session.Metadata`), `Notice` completion wakeups, Objective State Machine, the Agent's Semantic State as reported, lease manager | `window/` or MyGo imports; UI layout state; Runtime internal shortcuts |
| **Service Registry & MCP Pool** | `harness/` | `atomic.Pointer[CatalogSnapshot]`, file watching/diffing, per-Run `Acquire`/`Release`, shared MCP client pool (`adapters/mcp`), Connection Draining on snapshot retirement | Direct UI updates; rewriting an in-flight Run's prefix |
| **Shared Sandbox / Execution Service** | `harness/` | Shared workspace execution for minimal env tools (`read`, `write`, `edit`, `bash`) and `view`, background tasks, changed-file & read-file ledger | Dedicated `search` tool; per-tool approval prompts |
| **Store Service & Model Gateway** | `harness/`, `harness/accounts` | File store (later SQLite if needed), `Liveness`, `Claim`/`Epoch`, `adapters/http` SSE transport, a person's keys and choices over the providers of `models` | UI-specific state; custom runtime forks; knowledge of a provider |
| **Gotato Runtime** | the modules `models`, the root and `adapters/*` | Loop, `Session`, `Record`, Context builder, Compaction, `host.Runner` Claim/Drain/`NotWriter`, HTTP/SSE adapter, MCP adapter | `Subagent` / `Progress` types, coding tools, UI views |

## Daemon lifecycle, upgrades, and thermodynamics

The steps describe the Daemon on a desk, the one deployment built so far.

1. **Single-binary self-spawn (`005`):** When the user launches `gotato-desktop`, the UI Client scans `~/.gotato/run/daemon-*.sock` for a healthy Daemon matching its binary version. If none exists, it spawns `os.Executable() daemon` in a detached process session (`Setsid: true`), waits for socket readiness, and connects over Unix domain socket (`0600`).
2. **Detach and Reattach:** Closing, restarting, or crashing a Client only closes its connection. Active Runs and sub-agents keep executing inside the Daemon and persist every event with monotonic sequence numbers. Reattaching opens an SSE subscription (`after_seq`) and restores streamed + settled state seamlessly.
3. **Zero-downtime local upgrade:** Upgrading `gotato-desktop` lets the new UI Client spawn a new-version Daemon immediately on a fresh `daemon-<newpid>.sock` serving all new and idle Sessions from shared disk `Store`. The old Daemon is asked nothing: it finishes its Runs and ends with its last lease. The same two Daemons stand side by side when the window and the headless command are both used, and `harness/peers.go` makes them one to a Client:
   - Each Daemon lists the Sessions it runs in its status, with the title each shows, and asks the others for theirs once a second and before a request that names a Session. That request holds no lease, so two Daemons never keep each other alive.
   - A request for a Session that runs in another Daemon is forwarded to its socket with the header `Gotato-Forwarded`, and one that carries the header is served where it arrives.
   - A Session's stream is read where the Session runs. When that changes, the stream ends with a `reconnect` frame whose `why` is `moved`, and the Client opens it again at once after its last stored Event.
   - A Run reads its Session's model, rules and title from the store as it starts, since another Daemon may have changed them.
   - A Session that another Daemon stopped running is settled again when it is next read, so a Run that a killed Daemon left is ended as interrupted.
4. **Thermodynamic eviction (`Set Aside`) and lease exit:** An idle Session leaves memory (`Set Aside` — 0 goroutines, 0 retained RAM, full Record intact on disk) once it has been idle as long as its provider keeps the prompt cache, 60 or 30 minutes ([F2.5](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)). The Daemon itself tracks active leases (connected Client, active Run/sub-agent, running background task, or active listener/scheduler) and exits cleanly to `0 MB` after a short grace window once every lease expires.

## RCU hot reload, state model, and crash recovery

1. **RCU Service Registry (`006`):** Configuration on disk (Global/Workspace/Folder layers) compiles into an immutable `CatalogSnapshot` published through `atomic.Pointer[CatalogSnapshot]`. Each Run calls `Acquire()` on start and `Release()` on settle, keeping its system instructions, skills, and MCP tools identical across every Turn so provider prompt caches hold. Edits on disk diff against the active snapshot, reuse untouched MCP server connections, swap in the updated snapshot atomically for subsequent Runs, and drain/close retired MCP clients once the previous snapshot's reference count drops to zero.
2. **Objective code state vs Agent semantic state (`006`):**
   - **Code State Machine (0 token cost, always authoritative):** `Lifecycle` (`created`, `idle`, `running`, `draining`, `set_aside`, `deleted` + `last_run_outcome`), live `Activity` (`idle`, `compacting`, `waiting_model`, `streaming_reply`, `running_tool`, `waiting_subagents`), `Changed files` / `Files` / `Skills` / `MCP servers` / `Sub-agents` / `Background tasks`, and exact `tokens`/`cost`/`latency` telemetry.
   - **Agent Semantic State (`update_session`):** Optional unified tool reporting `Title`, `Status`, and `Progress` (`steps: [{label, state: pending|in_progress|done|blocked}]` with percentages computed by code). Trivial turns skip it; a report counts once the tool accepted it, and code changes none of it when Runs stop or fail. Both persist on the unified Record/SSE stream once Gotato Runtime adds generic mid-Run app events (Runtime `I3`).
3. **Multi-agent orchestration (`006`):** `spawn_agent`, `send_message`, and `read_agent` create and drive ordinary `core.Session` instances with parent/child lineage stored in `Session.Metadata`. Sub-agents start with fresh isolated context plus an explicit brief/references and notify their parent asynchronously via Gotato `Notice`.
4. **Crash recovery boundary (`006`):** A planned stop drains to Safe Points, and an upgrade leaves a Run to finish. Unexpected `SIGKILL` or power loss leaves an uncommitted mid-tool boundary: on recovery, code ends the Run as interrupted and stores no result for a dangling `ToolCallStarted`; the runtime answers it at the next load, noting unknown external side effects, and recovery judgment goes back to the model rather than to a blind automatic tool replay ([015](../plan/decisions/015-an-interrupted-call-is-left-to-the-model.md)).

## Testing architecture

- **Boundary tests (`harness/boundary_test.go`, `boundary_test.go`):** AST-level import checks run under `go test` on every CI run.
- **Daemon, RCU, and harness tests (the module `harness`: `cmd/gotato-run/*_test.go` and its packages):** Tested against temporary workspace directories, fake/fault models, SSE `after_seq` reconnects, two Daemons side by side, and `SIGKILL` record recovery (`Tier 0` checks).
