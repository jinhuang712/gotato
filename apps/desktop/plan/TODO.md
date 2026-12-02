# TODO

Open design discussions and ideas for `apps/desktop` and `harness`. A task with a check lives in [ISSUES.md](ISSUES.md). An item says what exists today where that matters, what is open, and the next step.

## Open discussions (near-term)

Ordered by the checkpoint each blocks or informs.

### [P1][DISCUSSION] How Chinese input is checked

- **Open**: which of 3 proposed layers check composed input: editing tested offscreen with English text, composed input simulated offscreen, and a short list the maintainer types by hand with a real input method (metric `D5.S8`).
- **Next**: the maintainer picks the layers, and [I4: Offscreen tests of the conversation window](ISSUES.md#i4-offscreen-tests-of-the-conversation-window) verifies that composed input can be simulated.
- **For**: [CP2.1](ROADMAP.md#cp21-acceptance-for-the-window), and the acceptance of O1 in [GOALS.md](GOALS.md).

### [P2][DISCUSSION] How the conversation window looks

- **Open, the look**: the proportions of `S1` and `S2`, the right-aligned `UserBubble`, how tall `ProgressView` grows before it scrolls, the actions on a `QueueBar` line, the colors of the 3 states and of the 5 parts of the Context bar, and whether a tool call stays a card or becomes one line.
- **Open, the scope**: [specs/UIUX.md](../specs/UIUX.md) specifies 7 screens, 22 menu surfaces and 7 state machines, and a proposal is to lock only `S1` and `S2` and keep the other 5 screens as direction.
- **Open, 13 actions**: on 2026-11-30 its menus named 13 actions that [FEATURES.md](../FEATURES.md) does not list, and each gets a feature or is dropped: Fork Session, Edit & Branch, Export Conversation, Find in Conversation, Check Updates, Rename Title, Delete Session, Save Snippet, Paste as Quoted Context, Insert Workspace File, Attach Folder Reference, Test connection, and enabling or disabling a skill.
- **Open, the queue**: `QueueBar` offers edit, reorder, promote and remove on a queued message, and no public call of Gotato Runtime takes a queued message back.
- **Not yet verified**: that MyGo draws the Composer's soft shadow and half-point hairline.
- **Next**: the maintainer picks the open points one at a time, each on a sheet that varies only that point, and the dimensions of `S1` and `S2` are then locked in the spec.
- **For**: [CP2.2](ROADMAP.md#cp22-conversation-shell).

### [P2][DISCUSSION] What quoting covers

- **Today**: a right click on a reply offers Quote in the composer, which puts the selection, or the whole reply, at the start of the draft.
- **Open**: whether a message of the person, a tool's output and a selection across messages can be quoted, whether a key or a button does it, how a quote looks in the composer and once sent, and whether the Agent is told which message was quoted.
- **Next**: the maintainer says what is missing from the quote that exists.
- **For**: [CP2.2](ROADMAP.md#cp22-conversation-shell), [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy).

### [P2][DISCUSSION] How a person moves through a long conversation

- **Today**: a pill, "Jump to latest", goes back to the end, and nothing jumps upward or maps the conversation.
- **Open, a jump upward**: where one press lands (the start of the reply in view, the person's message before it, or the top), whether a second press goes one stop further, where the button sits beside the pill, and which key does the same.
- **Open, a faint outline on the left**: what an entry is (each message of the person, each Run, each heading of a reply), how faint it is and when it shows, what a click does, and how it sits beside the left sidebar.
- **Next**: settle the stops, which the two share; candidates then come side by side on one sheet.
- **For**: [CP2.2](ROADMAP.md#cp22-conversation-shell), [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations).

### [P2][DISCUSSION] How scrolling and folding move

- **Open**: what is wrong with the scrolling today (its speed, its inertia, a jump when a fold opens above the view, the following of a reply), and how each fold should move.
- **Next**: the maintainer names what feels wrong on a lit screen, where none of it has been seen yet ([I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model)), and each motion is then changed one at a time.
- **For**: [CP2.2](ROADMAP.md#cp22-conversation-shell), [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations), [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls).

### [P2][DISCUSSION] Whether the progress stays unfolded

- **Today**: the progress unfolds while a Run goes and folds to one line once the Run settles, unless the person turned that around.
- **Open**: whether it stays unfolded after the Run settles, as the maintainer's request reads, and what then takes it away once its steps are done.
- **For**: [CP2.2](ROADMAP.md#cp22-conversation-shell), [F1.7: Live progress](../features/F1-conversation.md#f17-live-progress).

### [P2][DISCUSSION] Which tasks the task set holds

- **Open, the tasks**: the first public task set of the root `/eval/` pipeline, across coding, document and research tasks, multi-step context and compaction, and multi-agent coordination.
- **Open, the metrics**: how many of the 40 metrics of [GOALS.md](GOALS.md#complete-40-metric-catalog) the first run must produce; a proposal is to read the catalog as a menu and name about 8, since some need a judge of their own, such as `D4.B2` and `D4.B4`.
- **For**: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness); it blocks [I5: The task set and root /eval/ pipeline](ISSUES.md#i5-the-task-set-and-root-eval-pipeline).

### [P2][DISCUSSION] What bounds the shell tool

- **Today**: `write` and `edit` refuse a path outside the Workspace, `read` reads anywhere, and `bash` starts in the Workspace and is confined by nothing, though its service is named Shared Sandbox.
- **Open**: what confines `bash`, given that no dialog asks for approval and that a detached Run goes on with nobody watching it ([1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)).
- **For**: [CP3.3](ROADMAP.md#cp33-tools--shared-sandbox), [F3.4: Shell](../features/F3-tools.md#f34-shell).

### [P2][DISCUSSION] How two layers that disagree combine

- **Today**: rules add up, Global first and Workspace after; a Workspace skill replaces a Global skill of the same name; and a Folder's `AGENTS.md` is listed in the instruction for the model to read before it works there.
- **Next**: the maintainer confirms the first cut's choice or changes it.
- **For**: [CP3.4](ROADMAP.md#cp34-configuration--rcu-registry), [F4.4: Layers](../features/F4-configuration.md#f44-layers).

### [P2][DISCUSSION] Where Gotato Desktop keeps its files

- **Today**: what the person writes is in `~/.config/gotato` (the key file `env`, the Global `AGENTS.md`, `skills/`, `models.json`), and what the Daemon and the window write is in `~/.gotato` (`sessions/`, `run/`, `tasks/`, `logs/`, `catalog.json`, `window.json`).
- **Next**: the maintainer confirms the split or changes it.
- **For**: [CP3.4](ROADMAP.md#cp34-configuration--rcu-registry), [F4.4: Layers](../features/F4-configuration.md#f44-layers).

### [P2][DISCUSSION] Whether the configuration needs a file watcher

- **Today**: a change is found by comparing the files when a Run is admitted, which meets [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run) with no watcher.
- **Open**: a watcher would add one thing, the banner that says a change is waiting, at the cost of a dependency or a polling loop.
- **For**: [CP3.4](ROADMAP.md#cp34-configuration--rcu-registry), [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run).

### [P2][DISCUSSION] What a changed configuration costs in cache

- **Open**: a changed skill, rule or MCP tool changes the prefix from the next Run, and what that costs in daily work is unmeasured (metrics `D3.C3` and `D3.C4`).
- **Next**: the first `/eval/` runs of Tier 1 or 2 measure it.
- **For**: [CP3.4](ROADMAP.md#cp34-configuration--rcu-registry), [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run).

### [P2][DISCUSSION] What a day of work in Gotato Desktop means

- **Open**: the scenarios that make up a day of work: switching between concurrent conversations, spawning sub-agents, upgrading the binary mid-Run, closing and reattaching the window, and a `Set Aside` reload.
- **For**: [CP4.1](ROADMAP.md#cp41-acceptance-for-daily-use); it blocks the acceptance of O6 in [GOALS.md](GOALS.md) and [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios).

### [P2][DISCUSSION] How a quick Session for a small job starts

- **Open**: whether it launches by shortcut or button alone, what snippet it inherits from the current view, and whether it promotes into a normal conversation; [UIUX.md](../specs/UIUX.md) drafts it as a `⌘K` launcher (`S5`).
- **For**: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent); it blocks [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job).

### [P2][DISCUSSION] Whether Set Aside waits for the prompt cache

- **Today**: Set Aside waits for a cold provider cache and 30 idle minutes, and a warm Session holds a lease that keeps the Daemon alive.
- **Open**: whether one idle timer is enough, since the provider's cache follows the request's prefix, which Gotato builds again from the Record.
- **Next**: a test that reloads a Session from disk and compares its prefix hash; if the hash holds, the warm-Session lease can go.
- **For**: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent), [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory).

### [P2][DISCUSSION] Where the result of an interrupted call lives

- **Today**: two mechanisms answer a call the Daemon stopped in: the runtime works out a result at every load and writes nothing, and the harness writes a result of its own wording into the store, around `host.Runner` ([011](decisions/011-one-door-into-the-daemon-and-one-into-the-runtime.md)).
- **Open**: keep the stored result, so the Record says what happened and an export shows it, or drop the harness's writing and let the runtime's answer serve, which removes the last detour.
- **Next**: the maintainer picks one; if the stored result stays, the runtime needs a public call that stores it.
- **For**: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent), [F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording).

### [P2][DISCUSSION] What a Workspace is, and how the left sidebar shows it

- **Today**: a Workspace is the folder a conversation works in, picked once before the first message, and it scopes the rules, the skills and what the tools may write; the left sidebar is a flat list of conversations, newest first, and shows no Workspace.
- **Open, the Workspace**: whether it is a thing a person names and returns to or only a folder, what belongs to it (conversations, settings, a model of its own), and what it means once a Session runs on a server, where a local path names nothing.
- **Open, the sidebar**: what it takes from the left sidebar of Calm, a terminal app, which by its file names has cards, groups with headers, pinned entries, reordering by drag, ages and a peek; groups would reopen Workspaces as a tree and states a person sets by hand.
- **Next**: settle what a Workspace is first; then study Calm's sidebar (`Calm/Sessions/SidebarView*.swift` and its `specs/UIUX.md`), and the maintainer picks what carries over, one point at a time.
- **For**: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent), [F2.1: Workspaces](../features/F2-sessions-and-workspaces.md#f21-workspaces), [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list).

### [P2][DISCUSSION] What the right sidebar and a status bar show

- **Today**: the right sidebar is the Overview pane (the context with its cache rate and cost, the changed files, the files read, the skills, the background tasks), and the window has no status bar.
- **Open, the pane**: what the rebuilt pane is for, what it holds and how it is laid out.
- **Open, the status bar**: what it shows (candidates are the Daemon's state, the Run in flight, the model and effort, the context and the cost), where it sits, and what it takes over from the composer's foot and the pane.
- **Next**: the maintainer says what the pane is for, since the two share their content; the layouts then come side by side on one sheet.
- **For**: [CP4.4](ROADMAP.md#cp44-inspection), [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress).

### [P2][DISCUSSION] What a global search finds

- **Today**: Command+F finds text in the open conversation, counts the matches, moves between them and unfolds the work that holds one; it is tested offscreen only, and nothing searches across conversations.
- **Open, Command+F**: whether the maintainer's "Command+F in a Session" means the find that exists, to be tried on a lit screen and fixed, or a way to find a Session.
- **Open, the search**: what it searches (titles, the text of every conversation, the files a conversation changed, the app's commands and settings), where it runs, since the Daemon holds the Records and an idle Session is not in memory, and how it opens and shows what it found.
- **Next**: settle what it searches first, since that decides whether the Daemon needs an index.
- **For**: [CP4](ROADMAP.md#cp4-the-daily-tool-01), [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy), [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list).

### [P2][DISCUSSION] How the window zooms, and what Appearance holds

- **Today**: Appearance has 3 controls (the theme, the conversation's text size in 3 steps, whether code wraps), no key zooms the window, and the text size changes the conversation alone.
- **Open**: whether a zoom scales the whole window or its text, in how many steps and by which keys, how it relates to the text size, and what else Appearance holds.
- **Not yet verified**: the light theme on a lit screen ([I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model)).
- **Next**: settle whether zoom scales the window or the text; the rest follows.
- **For**: [CP4](ROADMAP.md#cp4-the-daily-tool-01), [F4.6: Settings view](../features/F4-configuration.md#f46-settings-view).

### [P2][DISCUSSION] What the logo looks like

- **Today**: the repository has one logo, drawn when Gotato was a library alone, and the app's bundle names no icon, so the Dock shows the system's blank one.
- **Open**: a logo that serves the front page and an app icon that reads at 16 pixels.
- **Next**: candidates come side by side on one sheet at both sizes, and the pick goes into the bundle that `scripts/desktop-app.sh` builds.
- **For**: [CP4](ROADMAP.md#cp4-the-daily-tool-01).

### [P2][DISCUSSION] Which parts of the runtime Gotato Desktop exercises

- **Open**: which probes belong in the root `/eval/` and which in the Runtime's benchmarks, since the app exercises real-model economics and, through several Daemons side by side during a local upgrade, the runtime's path for several writers on one machine.
- **Next**: before [I3: Support mid-Run custom application events or metadata updates in Record](../../../docs/runtime/plan/ISSUES.md#i3-support-mid-run-custom-application-events-or-metadata-updates-in-record) designs a new primitive, check how much the stored `MetadataChanged` Event already covers.

## Deferred discussions

Each waits for a measurement, for daily use, or for a concrete need.

### [P2][DISCUSSION] Which limits to set once the first numbers exist

- **Open**: which numbers become limits, and where each one sits; no goal carries a numeric limit yet.
- **Waits for**: the baselines of the 4 desktop apps and the 5 agent CLIs, and the first numbers of Gotato Desktop.

### [P2][DISCUSSION] What shape the extension host takes

- **Open**: whether extensions in Go and declarative UI components compile into Gotato Desktop, run as external MCP or service endpoints, or run as plugins.
- **Waits for**: daily work to show concrete extension shapes; it blocks [F7.2: Extensions in Go and UI boundaries](../features/F7-remote-and-extensions.md#f72-extensions-in-go-and-ui-boundaries).

### [P2][DISCUSSION] When the file store gives way to SQLite

- **Open**: when the Store Service swaps in a SQLite implementation of Gotato's `store` interfaces ([F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording)).
- **Waits for**: conversation search or listing latency to hurt.

## Ideas

### [P2][IDEA] The harness as a public Go SDK

- The harness is a Go module of its own with no promise about its API ([013](decisions/013-the-harness-is-a-module-of-its-own.md)); once its interfaces settle through daily work and a cloud deployment, give it a versioned contract.

### [P2][IDEA] Tasks that run on a schedule or on an event

- The Daemon's lease model leaves a slot for cron and event listeners, once daily work asks for unattended background agents.

### [P2][IDEA] Move a conversation between the desk and a server

- A desk Daemon and a server Daemon share the Record's format and the HTTP and SSE API, so a Session could move between a laptop and a remote node.

### [P2][IDEA] Agents that watch a conversation in the background

- An idle helper Session costs a goroutine and its metadata, so a watcher Agent could audit the Context's growth, check assumptions or summarize a long background task.
