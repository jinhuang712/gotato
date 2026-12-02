# Philosophy

Agents on desktops are weighed down by habits borrowed from browser apps and terminal scripts: one heavy process per session, UI tied directly to execution, manual archive cleanup to reclaim RAM, and reload commands whenever config changes. When a harness runs as a lean Go service cluster behind a pure client window, every one of those habits disappears. This document answers seven first-principles questions about how Gotato Desktop should be built.

## 1. Is a harness an app or a service cluster?

**A harness is a decoupled cluster of services, and the native window is only one client into it.**

Traditional agent tools merge execution and interface into one process and spawn fresh MCP servers per conversation. That decision silently dictates everything else: slow startup, reluctance to run small one-off tasks, lost work whenever a window crashes or updates, and one harness for a laptop beside a completely different one on servers.

We separate client from daemon and divide the harness into clear logical services: orchestration over flat Sessions, configuration registry, shared MCP pool, shared execution sandbox, durable store, and model gateway. On a workstation, all six run in one background daemon over plain Go interfaces at function-call speed; in a server cluster, those same boundaries scale across machines over HTTP.

| Aspect | App-shaped harness | Service-cluster harness |
|---|---|---|
| One more Session | New process and duplicated MCP tools | One goroutine and metadata over shared pools |
| Window crash or upgrade | Running tasks cut short mid-flight | Client detaches and reattaches; old daemon drains to a Safe Point |
| Multi-agent work | Ad-hoc subprocesses or blocking waits | Flat Sessions sharing sandbox, MCP connections, and orchestration wakeups |
| Desk vs cloud | Separate tools with diverging behavior | Identical HTTP contract and harness semantics everywhere |

**The other side.** A monolithic single process is simpler at first: no socket discovery, no daemon leases, no upgrade draining, and no cross-process stream recovery. Meanwhile, naming six logical services risks inviting distributed machinery long before a second node exists.

**What it costs.** We accept the engineering discipline of a real client–daemon protocol from v0.1, while refusing premature distributed plumbing: locally everything stays in one Go daemon over ordinary interfaces until real server workloads demand network splits.

## 2. Who manages memory, configuration, and lifecycle?

**Machine resources follow caches, leases, and atomic swaps — never manual cleanup or reload commands.**

Asking users to mark threads archived to save memory confuses two unrelated things: whether a task is finished for the human, and whether live structs should stay in RAM. Asking users to run reload commands after editing a skill or MCP server treats an internal synchronization bug as user interface.

Memory reclamation follows cold prompt caches and active leases. Once an idle Session's provider prompt cache has cooled and its idle threshold passes (default 30 minutes), the daemon releases it from memory while keeping its complete Record durable on disk (`Set Aside`). Opening that conversation again reloads it invisibly. When no connected window client, active run, sub-agent, background task, or warm cached Session holds a lease, the daemon itself exits cleanly to zero memory.

Configuration updates follow the same non-disruptive rule. Every active Run pins an immutable snapshot of skills, rules, and MCP tools from start to finish so provider prompt caches never break mid-flight and running tools keep their connections. Disk edits diff cleanly against the current snapshot, reuse unchanged MCP servers, publish the next snapshot for future Runs, and close retired connections only after active readers drain.

**The other side.** Explicit manual controls ("Unload now", `/reload`) are predictable, trivial to debug, and never surprise someone watching an idle timer or a background socket.

**What it costs.** Automatic eviction and snapshot draining have no human escape hatch, so clock thresholds, reference counting, and idle leases must be proven watertight by deterministic failure tests.

## 3. What belongs to code, and what belongs to the model?

**Code owns every deterministic fact, minimal environment execution, and honest failure records; the model owns only semantic intent and recovery judgment.**

Asking a language model to maintain file diffs, elapsed timers, active subprocess counts, token totals, or strict lifecycle states wastes prompt tokens and invites drift. At the same time, over-engineering clever heuristic workflows in code — speculative tool replay after a hard crash, or bloated wrapper tools duplicating basic shell utilities — creates fragile abstractions that age poorly as models improve.

| Responsibility | Owned by code | Owned by the model |
|---|---|---|
| Execution & resources | Lifecycle, live activity, changed/read files, loaded skills, MCP status, sub-agents, background tasks | Semantic conversation title, high-level status, optional step checklist |
| Tool surface | Four minimal environment primitives (`read`, `write`, `edit`, `bash`) plus crisp protocol tools | Composing shell commands (`rg`, `fd`, scripts) and choosing when to delegate |
| Hard crash recovery | Ending the Run as interrupted, with no result made up for a dangling tool call | Inspecting real filesystem state on resume and deciding what comes next |

Code does not decide for the model. It gives the model true information, keeps the state machine, and records and delivers Events; it starts no retry after a failure, resumes nothing after an interruption, and shows what the model reported as the model reported it.

**The other side.** A model given explicit search tools (`grep`, `glob`) and automatic retry-on-crash proxies can feel slightly more guided on weak models, and mandatory structured progress reporting on every turn would make UI checklists uniformly populated even on simple chats.

**What it costs.** We give up specialized tool wrappers that duplicate shell power, skip progress updates on trivial replies, and accept that after an unexpected kill the resumed model takes one inspection turn to verify side effects rather than trusting automatic replay. A step the model left in progress stays so until the model reports otherwise.

## 4. Who stands between the Agent and a tool?

**Nobody does. The person watches live execution and steers or stops a Run whenever they choose.**

Asking confirmation before every read or shell command looks safe and works the other way: approved dozens of times an hour, humans start clicking without reading. Real oversight happens when live tool activity and step progress remain transparent in the stream and the person can queue a `Steer`, trigger an `Interrupt`, or `Stop` execution immediately without waiting for a turn to finish.

**The other side.** A single errant shell command executes immediately without a guardrail prompt in front of it, and regulated environments often require policy gates for external side effects.

**What it costs.** Removing tool-approval modals leaves workspace/sandbox boundaries and attentive human supervision as the primary defense against destructive commands.

## 5. How native must the desktop client be?

**Native all the way: one zero-cgo Go binary draws its own window, with no browser engine to fall back on.**

Every desktop agent app that keeps an embedded webview ends up putting complex rendering — rich Markdown, code blocks, cross-paragraph selection, smooth virtualized lists — back inside Chromium or WebKit. That restores the gigabyte memory footprint and multi-process sprawl we built Gotato Desktop to leave behind.

**The other side.** The UI toolkit (MyGo) is young, and native text selection, syntax highlighting, and Chinese input-method composition are genuinely hard to build without a DOM. Keeping a webview fallback inside hard views would ship a polished screen months sooner.

**What it costs.** When a native widget, scroll path, or input-method case fails its check, there is no browser escape hatch; we fix it in `window/` or upstream in MyGo until it passes, even if a window checkpoint waits.

## 6. Why stay outside the runtime library?

**Gotato Desktop is a strict consumer of Gotato Runtime's public API, never one of its internal packages.**

Gotato Runtime exists to embed lightweight, role-free loops inside Go cloud services. Pulling desktop tools, UI dependencies, workspace conventions, sub-agent types, or progress schemas into the root runtime module would tax every server adopter with complexity they never asked for. Enforcing a clean public-API boundary guarantees that whenever the harness genuinely lacks a primitive — such as persisting generic mid-Run application events on a unified timeline — that capability is distilled down to its smallest role-free form and added to Runtime by Runtime's own rules.

**The other side.** Reaching across internal helpers or baking `Subagent` and `Progress` types directly into Runtime is much faster to implement inside one monorepo.

**What it costs.** Maintaining separate Go modules and writing small application composition adapters over generic Runtime metadata and extension points takes extra design discipline on every cross-cutting feature.

## 7. How do we know a change made the harness better?

**Measure behavior deterministically first, gate live spending by tier, and test ablations against baselines.**

Prompt tuning, context layouts, compaction rules, and multi-agent tools change subtle behaviors: a tweak that cuts prompt tokens can double failed retries, break provider prefix caching, or make weaker models lose track. Intuition alone cannot separate gains from regressions, yet running every benchmark against live models on every edit wastes money and time.

So evaluation lives outside both Runtime and the desktop app as a shared, budget-guarded discipline with explicit tiers: instant `$0` correctness and durability checks in CI, strictly capped smoke runs after harness edits, and maintainer-approved ablations and multi-CLI baselines at checkpoint gates.

**The other side.** Running curated real-model tasks by intuition as issues appear avoids building and maintaining benchmark fixtures, pricing tables, and competitor adapters.

**What it costs.** Maintaining an honest multi-tier benchmark suite alongside feature work slows early experimentation slightly so later changes stay grounded in measured numbers rather than guesswork.
