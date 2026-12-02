# Glossary

Gotato Desktop uses the runtime's terms as [../../docs/runtime/GLOSSARY.md](../../docs/runtime/GLOSSARY.md) defines them, 10 of them: Agent · Session · Run · Turn · Context · Segment · Record · Steer · Interrupt · warm Session.

`apps/desktop` has 16 terms of its own:

- **Gotato Desktop**: The agent harness and its native desktop client under `apps/desktop`, built on Gotato's runtime.
- **Daemon**: The background process (`cmd/gotato-desktop daemon`) hosting the Harness logical services over a per-PID Unix domain socket (`~/.gotato/run/daemon-<pid>.sock`); self-spawned by the window client and exits automatically when all leases expire.
  - Not: worker process · background service installed in launchd.
- **Harness**: The decoupled logical microservice cluster between Client entry points and Gotato Runtime holding tools, sandbox execution, skills, rules, MCP pools, and orchestration.
  - It has no window.
  - In code: the module `harness/`, at the repository root.
  - Not: backend · core.
- **Window**: The desktop Client's part that renders native UI, subscribes to Daemon HTTP + SSE streams, and sends user input.
  - In code: `window/`.
  - Not: front end · GUI.
- **Headless command**: A CLI Client that runs prompts through the harness with no window, reading events as JSON lines for tests and evaluations.
  - In code: `harness/cmd/gotato-run/`.
  - Not: CLI · TUI.
- **Set Aside**: Automatic release of an idle Session's in-memory state once its provider prompt cache is cold and idle duration exceeds its threshold (default 30 minutes), while keeping its complete Record durable on disk.
  - Reopening reloads transparently; manual Done/Archived UI states are deferred.
  - Not: archive · delete.
- **Safe Point**: A Run boundary (in-flight tool call settled and Turn committed to Record) where a draining Daemon cleanly persists state and hands off Writer ownership.
- **Service Registry**: The RCU snapshot catalog (`atomic.Pointer`) managing active skills, rules, and MCP definitions with per-Run reference counting and Connection Draining.
- **Shared Sandbox**: The harness execution service owning workspace file boundaries, `read`/`write`/`edit`/`bash` execution, background tasks, and resource/changed-file ledgers across Sessions.
- **Shared Orchestration**: The harness service coordinating `host.Runner`, multi-agent spawning, cross-session messaging, and completion wakeups via Gotato `Notice` over flat Runtime Sessions.
- **Sub-agent**: An ordinary `core.Session` spawned for a delegated task with clean isolated Context and lineage stored in `Session.Metadata` (never a Runtime type).
  - Not: ChildAgent · WorkerAgent.
- **Lifecycle**: Code-derived objective Session state (`created` · `idle` · `running` · `draining` · `set_aside` · `deleted`, paired with `last_run_outcome`).
- **Activity**: Code-derived real-time execution state within a running Session (`idle` · `compacting` · `waiting_model` · `streaming_reply` · `running_tool` · `waiting_subagents`).
- **Progress**: Agent-reported semantic step checklist (`pending` · `in_progress` · `done` · `blocked`) submitted via `update_session`, with counts computed by code; a step shows the state the Agent last reported.
- **Workspace / Folder**: Project directory and subdirectory scopes for configuration layers (Global, Workspace, Folder); multi-Workspace sidebar trees are deferred past v0.1 while the left sidebar stays conversation-only.
- **Stop**: End the whole Run.
  - Gotato's runtime name for it is Abort.
  - Not: cancel · kill.
- **Baseline**: A product Gotato Desktop is measured against in `/eval/`, with the number recorded by the evaluation runner.
  - Not: competitor.
