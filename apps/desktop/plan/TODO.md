# TODO

Open design discussions and future ideas for `apps/desktop`. Concrete test, baseline, and acceptance tasks live in [ISSUES.md](ISSUES.md).

---

## Open discussions (near-term)

Ordered by the checkpoint they block or inform.

---

### [P1][DISCUSSION] How Chinese input is checked

- checkpoint: [CP2.1](ROADMAP.md#cp21-acceptance-for-the-window)
- description: Typing English never passes through composed input, which is where Chinese input breaks. The proof of concept showed that composed input can be simulated offscreen. A check in 3 layers is proposed: editing tested offscreen with English text · composed input simulated offscreen · a short list the maintainer types through by hand with a real input method (`Tier 0` UI metric `D5.S8`).
- created: 2026-11-29
- status: OPEN
- found: while the roadmap was set
- blocks: the acceptance of O1 in [GOALS.md](GOALS.md)
- next: The maintainer set this aside on 2026-11-29 and picks the layers later. [I4: Offscreen tests of the conversation window](ISSUES.md#i4-offscreen-tests-of-the-conversation-window) verifies that composed input can be simulated.

---

### [P2][DISCUSSION] How the conversation window looks

- checkpoint: [CP2.2](ROADMAP.md#cp22-conversation-shell)
- description: [specs/UIUX.md](../specs/UIUX.md) now holds the complete handoff specification covering the conversation-only 3-pane workbench, `Steer`/`FollowUp`/`Interrupt`/`Stop` queues, 6 Config pages (`S6`), full `Context Profile` (`S7`), OS menu bar + 6 popovers + 9 right-click context menus, and 7 state machines; [prototype/README.md](../prototype/README.md) indexes 27 HTML pages in 4 folders, one subject per page, each with a theme switch, and each screen with a window-size switch. The maintainer picked 4 things on 2026-11-30, and the pages and the spec hold them: the fill style in Light and Dark (a block is filled and has no border, every gray is one ink at an opacity, and no accent hue), `ContextRing` beside `ModelSelector`, `ProgressView` as a checklist above `QueueBar` and expanded by default, and `QueueBar` as one block on the Composer. Not picked yet: the proportions of `screens/s1-empty-session.html` and `screens/s2-conversation.html`, the right-aligned `UserBubble`, how tall `ProgressView` may grow before it scrolls, the actions on a `QueueBar` line, the colors of the 3 states and of the 5 parts of the Context bar, and whether a tool call stays a card or becomes one line. Not yet verified: that MyGo draws the Composer's soft shadow and half-point hairline.
- created: 2026-11-29
- updated: 2026-11-30
- status: OPEN
- found: while the docs were written
- next: The maintainer picks the open points one at a time, each on a sheet that varies only that point; the dimensions of `S1` and `S2` are then locked in [specs/UIUX.md](../specs/UIUX.md).

---

### [P2][DISCUSSION] Which screens the UI spec locks for the first release

- checkpoint: [CP2.2](ROADMAP.md#cp22-conversation-shell)
- description: [specs/UIUX.md](../specs/UIUX.md) specifies 7 screens, 22 menu surfaces and 7 state machines, and the window has not opened on screen yet. Its menus name 13 actions that [FEATURES.md](../FEATURES.md) does not list: Fork Session · Edit & Branch · Export Conversation · Find in Conversation · Check Updates · Rename Title · Delete Session · Save Snippet · Paste as Quoted Context · Insert Workspace File · Attach Folder Reference · Test connection · enabling or disabling a skill. `QueueBar` also offers edit, reorder, promote and remove on a queued message, and we found no call in Gotato Runtime that takes a queued message back. A proposal: lock only the screens CP2 builds (`S1`, `S2`), keep the other 5 as direction, and give each unlisted action a feature or drop it.
- created: 2026-11-30
- status: OPEN
- found: in the review of 2026-11-30
- blocks: the lock in [How the conversation window looks](#p2discussion-how-the-conversation-window-looks)

---

### [P2][DISCUSSION] Which tasks the task set holds

- checkpoint: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness)
- description: Decision [007](decisions/007-tiered-evaluation-pipeline-at-repo-root.md) and [GOALS.md](GOALS.md) lock the root `/eval/` pipeline structure (6 dimensions, 40 metrics, 4 execution tiers, `pricing.yaml`, `--max-cost`, `--variant` ablations, `--extra-tasks`). What stays open is the concrete initial public task set spanning coding, general document/research tasks, multi-step context/compaction, and multi-agent coordination.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: while the goals were set
- blocks: [I5: The task set and root /eval/ pipeline](ISSUES.md#i5-the-task-set-and-root-eval-pipeline)

---

### [P2][DISCUSSION] How many metrics the first evaluation commits to

- checkpoint: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness)
- description: [GOALS.md](GOALS.md#complete-40-metric-catalog) lists 40 metrics in 6 dimensions before a task, a tool or a first number exists, and some need a judge of their own, such as `D4.B2` and `D4.B4`. A proposal: keep the 4 tiers and who may trigger each, read the catalog as a menu, and name about 8 metrics the first `/eval/` run must produce.
- created: 2026-11-30
- status: OPEN
- found: in the review of 2026-11-30
- related: [I5: The task set and root /eval/ pipeline](ISSUES.md#i5-the-task-set-and-root-eval-pipeline)

---

### [P2][DISCUSSION] How two layers that disagree combine

- checkpoint: [CP3.4](ROADMAP.md#cp34-configuration--rcu-registry)
- description: The configuration has 3 layers (`Global`, `Workspace`, `Folder`). The first cut makes one choice and the maintainer has not confirmed it: rules add up, Global first and Workspace after; a Workspace skill replaces a Global skill of the same name; a Folder's `AGENTS.md` is listed in the instruction for the model to read before it works there.
- created: 2026-11-29
- status: OPEN
- found: while the docs were written
- related: [F4.4: Layers](../features/F4-configuration.md#f44-layers)

---

### [P2][DISCUSSION] What a changed configuration costs in cache

- checkpoint: [CP3.4](ROADMAP.md#cp34-configuration--rcu-registry)
- description: RCU snapshots prevent mid-Run prefix changes ([F4.5](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)), yet a changed skill, rule, or MCP tool still changes the prefix starting at the next Run (metrics `D3.C3` and `D3.C4`). The actual token/cache-write cost in daily work is unmeasured until `/eval/` Tier 1/2 runs measure it.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: in the review of the first plan
- related: [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)

---

### [P2][DISCUSSION] Whether the configuration needs a file watcher

- checkpoint: [CP3.4](ROADMAP.md#cp34-configuration--rcu-registry)
- description: [O3: A changed configuration counts at the next Run](GOALS.md#o3-a-changed-configuration-counts-at-the-next-run) asks only that a change counts at the next Run, and comparing the files when a Run is admitted meets it with no watcher. The first cut does exactly that. A watcher adds one thing, the banner that says a change is waiting, and Go's standard library has none, so it costs a dependency or a polling loop.
- created: 2026-11-30
- status: OPEN
- found: in the review of 2026-11-30
- related: [F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)

---

### [P2][DISCUSSION] Where Gotato Desktop keeps its files

- checkpoint: [CP3.4](ROADMAP.md#cp34-configuration--rcu-registry)
- description: Two roots are in use, and the maintainer has not confirmed the split. What the person writes is in `~/.config/gotato`: the key file `env`, the Global `AGENTS.md` and `skills/`. The window keeps the person's preferences (theme, text size, code wrap) in `~/.gotato/window.json`. The person's model choices are in `~/.config/gotato/models.json`, and the Daemon keeps a refreshed copy of the model catalog in `~/.gotato/catalog.json`. What the Daemon writes is in `~/.gotato`: `sessions/`, `run/` for the sockets ([005](decisions/005-client-daemon-separation-with-single-binary-self-spawn.md)), `tasks/` for the output of background tasks, and `logs/`.
- created: 2026-11-30
- status: OPEN
- found: in the review of 2026-11-30
- related: [F4.4: Layers](../features/F4-configuration.md#f44-layers)

---

### [P2][DISCUSSION] What bounds the shell tool

- checkpoint: [CP3.3](ROADMAP.md#cp33-tools--shared-sandbox)
- description: Without approval dialogs, the only boundary standing between `bash` inside Shared Sandbox and host side effects is Workspace scoping plus live user `Steer`/`Interrupt`/`Stop`. The first cut scopes this much: `write` and `edit` refuse a path outside the Workspace, `read` reads anywhere, and `bash` starts in the Workspace and is confined by nothing. Exact working-directory/resource sandbox guards inside Shared Sandbox Service remain to be specified. The review of 2026-11-30 added two points: the service is named Shared Sandbox while nothing confines `bash` yet, and control rests on the person watching a Run ([F1.6: Control a Run in flight](../features/F1-conversation.md#f16-control-a-run-in-flight)) while a Run goes on with no window open ([1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)), so a detached Run has nobody watching it.
- created: 2026-11-29
- updated: 2026-11-30
- status: OPEN
- found: in the review of the first plan
- related: [F3.4: Shell](../features/F3-tools.md#f34-shell)

---

### [P2][DISCUSSION] What a day of work in Gotato Desktop means

- checkpoint: [CP4.1](ROADMAP.md#cp41-acceptance-for-daily-use)
- description: The daily tool ships v0.1 when the maintainer works a full day in it. Concrete daily acceptance scenarios (switching between concurrent conversations, spawning sub-agents, upgrading the binary mid-Run, closing and reattaching the window, `Set Aside` reload) remain to be enumerated for `I8`.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: while the roadmap was set
- blocks: the acceptance of O6 in [GOALS.md](GOALS.md) and [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios)

---

### [P2][DISCUSSION] How a quick Session for a small job starts

- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- description: [UIUX.md](../specs/UIUX.md) drafts a `⌘K` Quick Session launcher (`S5`) keeping the left sidebar conversation-only. Three details stay open: whether it launches strictly via shortcut/button, what optional snippet it inherits from the current view, and whether it promotes easily into a normal sidebar conversation.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: while the proposal was rewritten
- blocks: [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job)

---

### [P2][DISCUSSION] Whether Set Aside waits for the prompt cache

- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- description: Set Aside waits for two things, a cold provider prompt cache and 30 idle minutes, and a warm Session holds a lease that keeps the Daemon alive. The provider's cache lives at the provider and follows the request's prefix, which Gotato builds again from the Record, so a Session held in memory may keep nothing warm. Not yet verified: a test that reloads a Session from disk and compares its prefix hash. If the hash holds, one idle timer is enough and the warm-Session lease can go.
- created: 2026-11-30
- status: OPEN
- found: in the review of 2026-11-30
- related: [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)

---

### [P2][DISCUSSION] Which parts of the runtime Gotato Desktop exercises

- checkpoint: Cross-module (Runtime × Desktop)
- description: Gotato Desktop exercises both real-model economics (`Turn` latency, post-idle first request, compaction fidelity) and, through per-PID multi-Daemon local upgrades (`Claim`, `Liveness`, `NotWriter`, `Drain`), Gotato Runtime's multi-writer ownership path right on a single workstation — plus reveals runtime gaps such as mid-Run custom app events (`docs/runtime/plan/ISSUES.md` `I3`). Decide which probes belong directly in root `/eval/` vs Runtime benchmarks.
- created: 2026-11-29
- updated: 2026-11-30
- status: OPEN
- found: in the review of the first plan
- next: Before Runtime `I3` designs a new primitive, check how much the stored `MetadataChanged` Event already covers: `record.Record.Set` writes one metadata value and publishes it.

---

### [P2][DISCUSSION] How the right sidebar is rebuilt

- checkpoint: [CP4.4](ROADMAP.md#cp44-inspection)
- description: The right sidebar is the Overview pane: the context with its cache rate and cost, the changed files, the files read, the skills and the background tasks. The maintainer wants it rebuilt, and what it holds and how it is laid out are both open.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress)
- next: The maintainer says what the rebuilt pane is for; the layouts then come side by side on one sheet, one open point at a time.

---

### [P2][DISCUSSION] What a status bar shows

- checkpoint: [CP4](ROADMAP.md#cp4-the-daily-tool-01)
- description: The window has no status bar. The maintainer wants one designed: what it shows (candidates are the Daemon's state, the Run in flight, the model and effort, the context and the cost), where it sits, and what it takes over from the composer's foot and the Overview pane.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- next: Settle what it shows first, together with [How the right sidebar is rebuilt](#p2discussion-how-the-right-sidebar-is-rebuilt), since the two share their content; the layouts then come side by side on one sheet.

---

### [P2][DISCUSSION] What the logo looks like

- checkpoint: [CP4](ROADMAP.md#cp4-the-daily-tool-01)
- description: The repository has one logo, the image at the head of its front page, drawn when Gotato was a library alone. The app has no icon of its own: its bundle names none, so the Dock and the window switcher show the system's blank one. The maintainer wants a logo designed, and it has to serve both places: the front page and an app icon that reads at 16 pixels.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- next: Candidates come side by side on one sheet, each shown at the front page's size and as an app icon; the pick then goes into the bundle that `scripts/desktop-app.sh` builds.

---

### [P2][DISCUSSION] What a global search finds

- checkpoint: [CP4](ROADMAP.md#cp4-the-daily-tool-01)
- description: Command+F finds text in the conversation that is open, and nothing searches across conversations. The maintainer wants a global search. Open: what it searches (titles, the text of every conversation, files a conversation changed, the app's own commands and settings), where the search runs (the Daemon holds the Records, and an idle Session is not in memory), and how it opens and shows what it found.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy), [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list)
- next: Settle what it searches first, since that decides whether the Daemon needs an index.

---

### [P2][DISCUSSION] How the left sidebar is designed again

- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- description: The left sidebar is a flat list of conversations, newest first, with a mark on a running one. The maintainer wants it designed again after the left sidebar of Calm, a terminal app (its `Calm/Sessions/SidebarView*.swift` and its `specs/UIUX.md`), which by its file names has cards, groups with headers, pinned entries, reordering by drag, ages and a peek; it has not been studied yet. A sidebar with groups would reopen two things this app left out of its first release: Workspaces as a tree, and states a person sets by hand.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F2.1: Workspaces](../features/F2-sessions-and-workspaces.md#f21-workspaces), [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list)
- next: Study Calm's sidebar and write down what it does; the maintainer then picks what carries over, on one sheet, one open point at a time.

---

### [P2][DISCUSSION] How the window zooms, and what Appearance holds

- checkpoint: [CP4](ROADMAP.md#cp4-the-daily-tool-01)
- description: The Appearance page has 3 controls: the theme (the system's, light or dark), the text size of the conversation in 3 steps, and whether code wraps. No key makes the window larger or smaller, and the text size changes the conversation alone, not the sidebar, the composer or the panes. The maintainer wants zooming in and out, and Appearance looked at again. Open: whether a zoom scales the whole window or its text, in how many steps and by which keys, how it relates to the text size that exists, and what else Appearance should hold. The light theme has not been seen on a lit screen ([I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model)).
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F4.6: Settings view](../features/F4-configuration.md#f46-settings-view)
- next: Settle whether zoom scales the window or the text; the rest follows from that.

---

### [P2][DISCUSSION] What a Workspace is, and how a person works with one

- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- description: A Workspace is the folder a conversation works in: it is picked once, before the first message, and it scopes the rules, the skills and what the tools may write. The window shows it nowhere else: no list of Workspaces, no way to see the conversations of one, none to move a conversation or give it a second folder. The maintainer wants the Workspace designed. Open: whether it is a thing a person names and returns to or only a folder, what belongs to it (conversations, settings, a model of its own), how it shows in the window, and what it means once a Session runs on a server, where a path on this machine names nothing.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F2.1: Workspaces](../features/F2-sessions-and-workspaces.md#f21-workspaces)
- next: Settle what a Workspace is before how it looks; [How the left sidebar is designed again](#p2discussion-how-the-left-sidebar-is-designed-again) waits for that answer where it shows groups.

---

### [P2][DISCUSSION] Where the result of an interrupted call lives

- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- description: A Daemon that stops in the middle of a tool call leaves that call with no result. Two mechanisms answer it. The runtime works out a result at every load, in memory, and writes nothing: a call that started "stopped, and whether it took effect is unknown", one that never started "was not run". The harness, when a new Daemon first touches the Session, writes a result of its own wording into the store, under an Instance of its own, and so goes around `host.Runner` ([011](decisions/011-one-door-into-the-daemon-and-one-into-the-runtime.md)). Since 2026-12-01 the window shows a call of an ended Run as failed whether a result is stored or not. Open: keep the stored result (the Record then says what happened, and exports and the Context view show it), or drop the harness's writing and let the runtime's answer serve (one mechanism, and the last detour goes; the stored Record keeps the call with no result, and the wording is the runtime's).
- created: 2026-12-01
- status: OPEN
- found: while the harness's detours around the Runner were returned to the runtime
- related: [F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording)
- next: The maintainer picks one; if the stored result stays, the runtime needs a public call that stores it.

---

### [P2][DISCUSSION] What quoting covers

- checkpoint: [CP2.2](ROADMAP.md#cp22-conversation-shell)
- description: One way to quote exists: a right click on a reply offers Quote in the composer, which puts the selected part, or the whole reply, as a quote at the start of the draft. The maintainer listed quoting as work to do. Open: whether a message of the person, a tool's output and a selection across messages can be quoted too, whether a key or a button does it beside the menu, how a quote looks in the composer and in the sent message, and whether the Agent is told which message was quoted.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy)
- next: The maintainer says what is missing from the quote that exists.

---

### [P2][DISCUSSION] What Command+F does in a Session

- checkpoint: [CP2.2](ROADMAP.md#cp22-conversation-shell)
- description: Command+F opens a field that finds text in the open conversation, counts the matches, moves between them and unfolds the work that holds one. It is tested offscreen and has not been tried on a lit screen. The maintainer listed "Command+F in a Session" as work to do, and what it should do beyond this is open: it may be the find that exists, which then has to be tried and fixed, or a way to find a Session, which belongs with [What a global search finds](#p2discussion-what-a-global-search-finds).
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy)
- next: The maintainer says which of the two is meant.

---

### [P2][DISCUSSION] How a person jumps upward in a conversation

- checkpoint: [CP2.2](ROADMAP.md#cp22-conversation-shell)
- description: A pill, "Jump to latest", shows once the person scrolled up, and one click goes back to the end. Nothing goes the other way: to reach an earlier message the person scrolls. The maintainer wants a button that jumps upward. Open: where one press lands (the start of the reply in view, the person's message before it, or the top of the conversation), whether a second press goes one stop further, where the button sits beside the pill that exists, and which key does the same.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- next: Settle where one press lands; [What a faint outline beside the conversation shows](#p2discussion-what-a-faint-outline-beside-the-conversation-shows) moves by the same stops.

---

### [P2][DISCUSSION] How scrolling and folding move

- checkpoint: [CP2.2](ROADMAP.md#cp22-conversation-shell)
- description: The conversation follows a reply until the person scrolls up, and scrolls as the toolkit's list does. Work that is over folds to one line, "Worked for" and how long: its chevron turns, and its lines grow into view and shrink away. The maintainer wants the scrolling made better, and the motion of that fold and of the others like it worked on. Open: what is wrong with the scrolling today (its speed, its inertia, a jump when a fold opens above the view, the following of a reply), and how each fold should move. None of it has been seen on a lit screen ([I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model)); the frame times are measured offscreen only.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations), [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)
- next: The maintainer names what feels wrong on the screen; each motion is then changed one at a time.

---

### [P2][DISCUSSION] Whether the progress stays unfolded

- checkpoint: [CP2.2](ROADMAP.md#cp22-conversation-shell)
- description: The progress is the checklist above the composer. On 2026-11-30 the maintainer picked it as expanded by default. The window unfolds it while a Run goes and folds it to one line once the Run settles, unless the person turned that around. The maintainer wants it not folded by default. Open: whether it stays unfolded after the Run settles too, which the request reads as, and what then takes it away once its steps are all done.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F1.7: Live progress](../features/F1-conversation.md#f17-live-progress)
- next: The maintainer confirms that a settled Run keeps its progress unfolded; the window then follows.

---

### [P2][DISCUSSION] What a faint outline beside the conversation shows

- checkpoint: [CP2.2](ROADMAP.md#cp22-conversation-shell)
- description: A long conversation has no map: the person scrolls, or finds a word with Command+F. The maintainer wants a faint outline on the left of the conversation, to move through it. Open: what an entry is (each message of the person, each Run, each heading of a reply), how faint it is and when it shows (always, on hover, or only past some length), what a click does, and how it sits beside the left sidebar, which lists the conversations.
- created: 2026-12-01
- status: OPEN
- found: in the review of 2026-12-01
- related: [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- next: Settle what an entry is; candidates then come side by side on one sheet.

---

## Deferred discussions

Waiting on measurements, daily-tool feedback, or a concrete need.

---

### [P2][DISCUSSION] Which limits to set once the first numbers exist

- description: No goal carries a numeric limit yet, because nothing exists yet to measure. The maintainer decides which numbers become limits and where each one sits once baseline and `/eval/` Tier 1–3 measurements of Gotato Desktop are recorded.
- created: 2026-11-29
- status: HALT
- found: while the goals were set
- next: Wait for the baselines of the 4 desktop apps and the 5 agent CLIs and for the first numbers of Gotato Desktop.

---

### [P2][DISCUSSION] What shape the extension host takes

- description: Extensions in Go (`F7.2`) and declarative custom UI component boundaries can compile into Gotato Desktop, run as external MCP/service endpoints, or run as plugins. Exact loading model and UI component schema wait until Skills, MCP, and daily use clarify concrete extension needs.
- created: 2026-11-29
- updated: 2026-11-29
- status: HALT
- found: in the first plan
- blocks: [F7.2: Extensions in Go and UI boundaries](../features/F7-remote-and-extensions.md#f72-extensions-in-go-and-ui-boundaries)
- next: Wait for daily work to show concrete extension shapes while keeping Skill and MCP schemas versioned and declarative.

---

### [P2][DISCUSSION] When the file store gives way to SQLite

- description: Gotato Desktop starts on Gotato's file store. Searching history across many conversations or filtering a long Session list may outgrow it, at which point `Store Service` swaps in a SQLite implementation of Gotato's `store` interfaces.
- created: 2026-11-29
- status: HALT
- found: in the first plan
- related: [F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording)
- next: Wait for conversation search or listing latency to hurt.

---

## Ideas

---

### [P2][IDEA] The harness as a public Go SDK

- description: The harness is a Go module of its own since 2026-12-01 ([013](decisions/013-the-harness-is-a-module-of-its-own.md)), with no promise about its API yet. Once its interfaces (Orchestration, RCU Registry, MCP Pool, Shared Sandbox, Store) stabilize through real daily work and cloud deployment, give it a versioned contract as a public SDK.
- created: 2026-11-29

---

### [P2][IDEA] Tasks that run on a schedule or on an event

- description: The Daemon lease model already leaves a clean slot for future cron/event listeners inside the Shared Orchestration layer once daily work asks for unattended background agents.
- created: 2026-11-29

---

### [P2][IDEA] Move a conversation between the desk and a server

- description: Because desk and server Daemons share `Record` formats and HTTP + SSE APIs, a Session and its workspace context could migrate smoothly between a laptop Daemon and a remote cluster node.
- created: 2026-11-29

---

### [P2][IDEA] Agents that watch a conversation in the background

- description: Because idle/helper Sessions cost only goroutines and metadata, watcher Agents could audit Context growth, verify assumptions, or summarize long-running background tasks asynchronously.
- created: 2026-11-29
