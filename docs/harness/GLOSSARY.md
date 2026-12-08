# Glossary

The harness uses the runtime's terms as [../runtime/GLOSSARY.md](../runtime/GLOSSARY.md) defines them, 11 of them: Agent · Session · Run · Turn · Context · Segment · Record · Notice · Steer · Interrupt · warm Session.

The harness has 18 terms of its own:

- **Daemon**: The process that hosts the Harness's logical services and serves its routes. On a desk it is one background process (`cmd/gotato-desktop daemon`, or `gotato-run daemon` for the headless command) on a per-PID Unix domain socket (`~/.gotato/run/daemon-<pid>.sock`), started by a Client and ended when all leases expire. Two run side by side after an upgrade, or when the window and the headless command are both used.
  - Not: worker process · background service installed in launchd.
- **Harness**: The decoupled logical microservice cluster between Client entry points and Gotato Runtime holding tools, sandbox execution, skills, rules, MCP pools, and orchestration.
  - It has no window.
  - In code: the module `harness/`, at the repository root.
  - Not: backend · core.
- **Headless command**: A CLI Client that runs prompts through the harness with no window and prints the final answer, or its events as JSON lines, for scripts, servers, tests and evaluations.
  - In code: `harness/cmd/gotato-run/`.
  - Not: CLI · TUI.
- **Attachment**: A file, an image or a folder that a person hands over with a message. Its mark in the text, such as `[Image #1]`, names it, and the model opens it by its path.
  - In code: `contract.Attachment`, `contract.AttachmentMark`.
  - Not: upload.
- **Set Aside**: Automatic release of an idle Session's in-memory state once it has been idle as long as its provider keeps the prompt cache, while keeping its complete Record durable on disk.
  - Reopening reloads transparently; manual Done/Archived UI states are deferred.
  - Not: archive · delete.
- **Post office**: The part of the harness that writes Notices. It holds the table of every kind of Notice with what triggers it, an Event or a condition, and hands each one to the runtime as written: it does not weigh a Notice, merge two, word one or choose when one arrives.
  - In code: `harness/postoffice`.
  - Not: the signals to a Client on the Daemon's events route, which the code names notices too (`contract.Notice`).
- **Safe Point**: A Run boundary (in-flight tool call settled and Turn committed to Record) where a draining Daemon cleanly persists state and hands off Writer ownership.
- **Scratchpad**: The folder of one Session on the machine its tools run on, removed when the Session is deleted. It holds the log of a background task, the whole of an output the shell cut, and the temporary files the Agent keeps there. The Agent names it `$GOTATO_SCRATCHPAD`.
  - In code: `sandbox.Config.ScratchDir`, `Sandbox.Forget`, `contract.ScratchpadEnv`; on a desk `~/.gotato/scratch/<Session ID>`.
  - Not: temp folder · task directory.
- **Service Registry**: The RCU snapshot catalog (`atomic.Pointer`) managing active skills, rules, and MCP definitions with per-Run reference counting and Connection Draining.
- **Shared Sandbox**: The harness execution service owning workspace file boundaries, `read`/`write`/`edit`/`bash` execution, background tasks, and resource/changed-file ledgers across Sessions.
- **Shared Orchestration**: The harness service coordinating `host.Runner`, multi-agent spawning, cross-session messaging, and completion wakeups via Gotato `Notice` over flat Runtime Sessions.
- **Sub-agent**: An ordinary `core.Session` spawned for a delegated task with clean isolated Context and lineage stored in `Session.Metadata` (never a Runtime type).
  - Not: ChildAgent · WorkerAgent.
- **Lifecycle**: Code-derived objective Session state (`created` · `idle` · `running` · `draining` · `set_aside` · `deleted`, paired with `last_run_outcome`).
- **Activity**: Code-derived real-time execution state within a running Session (`idle` · `compacting` · `waiting_model` · `streaming_reply` · `running_tool` · `waiting_subagents`). In code it is `timeline.Activity`, in `harness/timeline`.
- **Progress**: Agent-reported semantic step checklist (`pending` · `in_progress` · `done` · `blocked`) submitted via `update_session`, with counts computed by code; a step shows the state the Agent last reported.
- **Workspace / Folder**: A Workspace is where a conversation works: one plain folder, such as a project or a folder of documents, or a **named Workspace**, which binds several. A Folder is one within it, or one that a named Workspace binds. Each is a scope of the configuration layers (Global, Workspace, Folder). On a desk the folders are local.
- **Stop**: End the whole Run.
  - Gotato's runtime name for it is Abort.
  - Not: cancel · kill.
- **Baseline**: A product the harness or the app is measured against in `/eval/`, with the number recorded by the evaluation runner.
  - Not: competitor.
