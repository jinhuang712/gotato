# Harness — Proposal

> **A general-purpose agent harness built like a Go service cluster.**
>
> Cheap enough to run by the dozen, the same at a desk and in the cloud, with a native desktop client as its first way in.

## In short

You want an agent to handle an ordinary task: look over a folder, read a long document, edit a report, run a script. The desktop agent app on your machine answers by starting a browser-backed process that holds hundreds of megabytes, so you do the small thing yourself. Later a longer multi-agent job runs on your laptop; you close the window, restart the app, or update it, and the work stops in the middle because the harness was welded to the window and cannot live apart from the server stack.

The harness is a general-purpose agent harness written in Go, the module `harness`, and Gotato Desktop, the module `apps/desktop`, is a native window over it. Instead of embedding agent state inside a window or spawning a separate runtime process for every session, it shapes the harness as a small cluster of decoupled services — shared sandbox execution, shared MCP servers and resources, and shared multi-agent orchestration — running inside one lightweight local daemon on a desk and deployable as separate services in the cloud. An active Session is a goroutine while it works and a compact record on disk while it rests, and the native desktop window is simply one client talking to that harness over HTTP.

> **The harness is a service cluster first, and a native desktop app is only one way into it.**

## Why it should exist

Agent harnesses today are built as desktop or terminal apps. Each session spawns a runtime process of its own and starts fresh copies of its tools and MCP servers, while the conversation's lifetime belongs to the terminal tab or browser window that displays it. That shape makes an agent expensive to start, expensive to leave open, fragile when a window restarts, and awkward to move between a personal computer and a server.

A harness built like a service cluster removes those limits. Concurrent Sessions and helper sub-agents share one execution layer, one pool of MCP servers, and one orchestration service; closing or upgrading the window never interrupts active work; and a client on a desk speaks the exact same HTTP contract as a client reaching a server. Gotato's runtime gives Go that durable record and distributed ownership core, and the harness and its native client are built on top.

One machine shows what the app shape leaves behind. On 2026-11-29 it ran two desktop agent apps and ten sessions of one agent CLI, in whatever state a working day had left them:

| What ran | Processes | Memory held |
|---|---|---|
| Antigravity desktop app | 13 | 2,079 MB |
| Claude desktop app | 9 | 1,692 MB |
| Claude Code sessions | 10 | 461 MB at the median |

### Pain points

When someone works with agents every day, five pains recur.

#### An agent is too heavy for a small job

You have a one-minute chore an agent could handle cleanly. Starting a conversation spawns a heavy runtime alongside duplicated MCP servers and tool processes, and starting MCP servers per session adds a delay to every new conversation (not yet measured). You end up doing small tasks yourself and avoiding parallel helper agents.

#### The window owns the agent's life

A task is halfway through on your laptop when the app crashes, closes, or updates to a new version:

```text
window closes, crashes, or upgrades ──► active runs and tool calls stop
```

Because execution lives inside the UI process, detaching, upgrading in place, or moving long-running work onto a server means running an entirely different product with different tools and session rules.

#### Shared work has no shared layers

When several Sessions or delegated sub-agents work side by side, app-shaped harnesses either run everything sequentially or replicate sandboxes, files, MCP servers, and ad-hoc coordination logic per process. There is no single execution service, shared resource pool, or shared orchestration layer serving all active agents together.

#### Housekeeping falls on the person

To get memory back from finished conversations, desktop apps ask the user to archive threads and search archive folders later to resume them. When someone edits a skill, rule, or MCP configuration on disk, harnesses ask for manual reload commands (such as `/reload-plugins`) or restarts that risk breaking active runs or wiping provider prompt caches mid-flight.

#### Progress is either invisible or guessed

During multi-step and multi-agent work, either there is nothing above raw scrolling tool logs, or the prompt asks the model to track modified files, counters, and lifecycle status that code already observed directly — wasting tokens and drifting from what actually happened.

## Why now

Four changes made this shape both practical and necessary.

**1. From one chat to concurrent multi-agent work.** Useful tasks increasingly fan out across helper agents and background jobs while the user watches, steers, or works in another conversation. Concurrent goroutines inside one harness handle that workload naturally.

**2. From coding-only tools to general-purpose harnesses.** An everyday workbench writes reports, queries external systems over MCP, organizes files, and runs scripts as often as it edits source code, so its built-in surface must stay small, general, and composable.

**3. Gotato Runtime reached 0.3.0 on 2026-11-29.** A small, library-first Go runtime now exists with durable session records, distributed single-writer ownership across instances, graceful draining, and bounded context compaction.

**4. Pure-Go native UI arrived.** MyGo, first released on 2026-09-27, renders native OS windows directly from Go without cgo or an embedded browser engine, including composed text input for Chinese and virtualized lists for long transcripts.

Before both existed in Go, building a service-shaped agent harness with a lightweight native desktop client required gluing two different language runtimes together.

## The idea

The design separates the pure Client from the Harness Daemon and structures the harness as decoupled logical services over Gotato Runtime:

```text
Clients          native window · headless command · remote HTTP clients
                    │  HTTP + JSON + resumable SSE stream
Harness cluster  Shared Orchestration · Registry · Shared MCP & Resources · Shared Sandbox · Store · Model
                    │  Gotato Runtime public Go API only
Gotato Runtime   the Loop, Session, durable Record, Writer Claim, Drain, Compaction
```

On a desk, running the single zero-cgo desktop binary opens the native window and automatically starts or attaches to the local background Daemon. Locally, those services talk through ordinary Go interfaces at function-call speed; remotely, clients reach the same logical cluster over HTTPS. During a local upgrade, the new client launches a new Daemon immediately for new work while the old Daemon drains active runs cleanly to Safe Points before exiting. Once idle sessions have cold provider prompt caches past their idle threshold (default 30 minutes), they leave memory into disk storage (`Set Aside`), and once all client and work leases expire, the Daemon exits cleanly down to zero memory.

## Where the harness fits

Different agent tools make different bets on runtime weight, UI engine, and execution ownership. The harness optimizes for low-cost concurrency and portability between desk and server.

| Option | What it offers | What the harness does instead |
|---|---|---|
| Browser-backed desktop apps (Antigravity, Claude, Codex, OpenCode) | Rich web UI inside Electron/webview shells tied to local app state | One native zero-cgo Go binary as a thin HTTP client over a headless Daemon |
| Terminal agent CLIs (Claude Code, Codex CLI, pi) | Fast terminal loops with one process per active session | One shared Daemon hosting dozens of Sessions as goroutines over shared MCP pools and sandboxes |
| Cloud-only managed agent platforms | Hosted multi-agent orchestration disconnected from your local machine | The exact same Go harness services running locally on your disk and remotely in the cloud |
| Gotato Runtime (the library below the harness) | A minimal, role-free library embedded inside purpose-built cloud Go services | A consumer built strictly on Runtime's public API adding general tools, orchestration, and UI |

## What we want

The goals group into four areas.

### Cheap enough to run by the dozen

- **Effortless small jobs:** Starting a new Session takes a goroutine and a record, never an OS process or a fresh set of MCP subprocesses.
- **Shared cluster layers:** Concurrent Sessions and sub-agents share one execution sandbox, one pooled connection per MCP server, and one orchestration service.
- **Automatic memory release:** Idle Sessions leave memory (`Set Aside`) automatically once their provider prompt cache goes cold past 30 minutes, keeping their full Record on disk, and the Daemon exits cleanly when no leases remain.

### A service underneath, a native app on top

- **Detach, reattach, and upgrade without loss:** Closing, crashing, or upgrading the native window never terminates running Sessions, and active Runs drain cleanly to Safe Points while new work starts on the upgraded Daemon.
- **The same harness at desk and server:** The native window, the headless CLI runner, and remote clients speak one HTTP contract against the same logical harness services.
- **Tools run where you put them:** The tools of a Session run on this machine or in an environment in the cloud, with the same harness above them.
- **One language, one binary, every OS:** Go from the model call to the window, built with no cgo for macOS, Linux, and Windows.
- **An entirely Go-native desktop app:** One zero-cgo executable stays responsive all day with Chinese input-method support and smooth virtualized scrolling through 1,000+ message conversations.

### Honest about state, tools, and failure

- **Code facts separated from model intent:** Deterministic lifecycle, live execution activity, modified files, loaded skills, MCP status, sub-agent trees, and token/cache/cost math belong to code; the model reports only high-level title, intent status, and step progress.
- **Minimal built-in environment tools:** Four general primitives (read, write, edit, and a shell inside the shared sandbox) handle everyday files, commands, and search; `view` shows a model that takes images the ones a person hands over; explicit protocol tools cover skills and multi-agent coordination.
- **Zero-reload hot swap:** Editing a rule, skill, or MCP configuration swaps snapshots cleanly between Runs with connection draining, keeping in-flight prompt prefixes unbroken.
- **Honest crash recording:** Unexpected process termination commits an explicit interruption marker on dangling tool calls and lets the model inspect real state and decide what to do, instead of replaying side effects blindly.

### Measured, not guessed

- **Full visibility in the workbench:** The person sees exact context composition, compaction boundaries, token and cache-write costs, and every active resource without digging through raw JSON logs.
- **Tiered, budget-capped evaluation:** Changes pass fast `$0` durability and UI checks first, bounded smoke checks next, and human-approved ablations and multi-CLI baselines at the repository root before major claims.

## What we don't want

Six things the harness and its desktop app refuse to become:

- **A web app in a window:** Any webview brings back the browser runtime whose memory and startup weight Gotato Desktop exists to eliminate.
- **An IDE:** Language servers and interactive debuggers are separate products, and dedicated editors already serve them well.
- **An approval dialog system:** Clicking approve thirty times an hour trains people to stop reading; live execution cards and instant Steer, Interrupt, and Stop keep control real.
- **A hosted web control plane:** A web dashboard that runs fleets and shows evaluations is a product of its own; a server runs the same harness behind the same routes, and evaluation runs from a command.
- **A terminal UI:** Maintaining a full-screen TUI creates a second interactive surface alongside the native window and the headless JSON-line command.
- **A layer inside Gotato Runtime:** Core library users must never pay for desktop UI, shell sandboxes, or harness roles; boundary tests forbid importing runtime internals.

## Who it is for

| Who | What they get |
|---|---|
| People who hand everyday work to an agent | A light native agent that sorts a folder, reads a document, writes a report or runs a script, on macOS, Windows or Linux, with the model they choose |
| Go developers | A harness they embed, extend and script: its routes, extensions in Go, and a headless command with a contract |
| Teams running agents on servers | The same harness that runs at a desk, deployed as a service |
| Gotato Runtime | Real-world API pressure, multi-instance exercise, and live prompt-cache measurements |

## Risks

Seven honest risks remain:

- **MyGo is young:** With 83 releases in its first 51 days, widget behavior is pinned carefully and fixed natively when checks fail, holding the window checkpoint until they pass.
- **No webview fallback:** Refusing HTML escape hatches makes text selection, code highlighting, and Chinese IME ownership strictly our problem to solve in Go.
- **Service abstractions built ahead of cloud deployment:** The cluster layers must stay thin, idiomatic Go interfaces locally rather than speculative RPC boilerplate before remote deployment demands it.
- **Multi-instance upgrade edge cases:** Per-process daemon handoffs, ownership forwarding, and lease-based daemon exits are subtle concurrency paths requiring strict `$0` simulated failure tests.
- **Cache invalidation on configuration changes:** Hot-swapping snapshots between Runs spares in-flight turns, yet any altered rule, skill, or MCP schema still breaks subsequent cached prefixes until measured.
- **Direct shell power without approval modals:** With no prompt per call and no tool confined yet, Stop and Interrupt protect only a person who watches and can judge a command; a person who cannot, and a Run on a server that nobody watches, still need a boundary, and what it is remains open.
- **Evaluation cost drift:** Comparing models and baseline CLIs across real tasks can burn API budget rapidly if smoke caps and approval tiers are ignored.
