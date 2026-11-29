# TODO

---

## ongoing

---

### [P1][DISCUSSION] How Chinese input is checked

- description: Typing English never passes through composed input, which is where Chinese input breaks. The proof of concept showed that composed input can be simulated offscreen. A check in 3 layers is proposed: editing tested offscreen with English text · composed input simulated offscreen · a short list the maintainer types through by hand with a real input method.
- created: 2026-11-29
- status: OPEN
- found: while the roadmap was set
- blocks: the acceptance of O1 in [GOALS.md](GOALS.md)
- next: The maintainer set this aside on 2026-11-29 and picks the layers later. [I4: Offscreen tests of the conversation window](ISSUES.md#i4-offscreen-tests-of-the-conversation-window) verifies that composed input can be simulated.

---

### [P2][DISCUSSION] How the conversation window looks

- description: No screen of Gotato Desktop is designed yet. The maintainer chose to keep the window plain and to build a proof of concept first, and that proof of concept now exists with a plain window.
- created: 2026-11-29
- updated: 2026-11-29
- status: OPEN
- found: while the docs were written
- next: Draw the options side by side as pages in `prototype/` and write `specs/UIUX.md`.

---

### [P2][DISCUSSION] Which limits to set once the first numbers exist

- description: No goal carries a numeric limit, because nothing exists yet to measure. The maintainer decides which numbers become limits and where each one sits once the baselines and the first measurements of Gotato Desktop are recorded.
- created: 2026-11-29
- status: HALT
- found: while the goals were set
- next: Wait for the baselines of the 4 desktop apps and the 5 agent CLIs and for the first numbers of Gotato Desktop.

---

### [P2][DISCUSSION] What a day of work in Gotato Desktop means

- description: The daily tool is done when the maintainer works a day in it, and nothing says yet which scenarios that day holds or how it is judged.
- created: 2026-11-29
- status: OPEN
- found: while the roadmap was set
- blocks: the acceptance of O6 in [GOALS.md](GOALS.md) and [I8: Scripts of daily scenarios](ISSUES.md#i8-scripts-of-daily-scenarios)

---

### [P2][DISCUSSION] Which tasks the task set holds

- description: The benchmark needs a fixed set of tasks with checks. How many tasks, of which kinds and from where is open. A public set of coding tasks and a private set from real work were both named in the first plan.
- created: 2026-11-29
- status: OPEN
- found: while the goals were set
- blocks: [I5: The task set](ISSUES.md#i5-the-task-set)

---

### [P2][DISCUSSION] What a changed configuration costs in cache

- description: A changed skill, rule or MCP server rewrites the front of the next request. That request may then read nothing from the provider's cache. With changes picked up by themselves this can happen often. The cost is not measured. Gotato's runtime lists a way to keep the cache through such a change as something it may build later.
- created: 2026-11-29
- status: OPEN
- found: in the review of the first plan
- related: [F4.5: Changes at the next Run](../features/F4-configuration.md#f45-changes-at-the-next-run)

---

### [P2][DISCUSSION] What bounds the shell tool

- description: Gotato's runtime bounds an Agent by the highest Effect its tools may have. A shell tool sits at the top, so a cap that allows it bounds nothing. The only boundary left is the person who stops a Run.
- created: 2026-11-29
- status: OPEN
- found: in the review of the first plan
- related: [F3.4: Shell](../features/F3-tools.md#f34-shell)

---

### [P2][DISCUSSION] Which parts of the runtime Gotato Desktop exercises

- description: One person on one machine runs one instance. Gotato Desktop can give the runtime real numbers for 4 things: the cost of a Turn · the first request after an idle time · the cost of a compaction · whether a Recap keeps the facts. It cannot check two instances that compete for a Session.
- created: 2026-11-29
- status: OPEN
- found: in the review of the first plan

---

### [P2][DISCUSSION] Where the HTTP client lives

- description: `adapter/http` has a server and no Go client. A remote Session needs a client, which can live in `apps/desktop/harness` or go to `adapter/http`.
- created: 2026-11-29
- status: HALT
- found: in the first plan
- blocks: [F7.1: Local and remote Sessions in one window](../features/F7-remote-and-extensions.md#f71-local-and-remote-sessions-in-one-window)
- next: Remote Sessions are long-term, so wait until a need calls for them.

---

### [P2][DISCUSSION] What shape the extension host takes

- description: An extension in Go can be compiled into Gotato Desktop or run as a process of its own. Which one is open, and so is which parts of the window an extension may reach.
- created: 2026-11-29
- status: HALT
- found: in the first plan
- blocks: [F7.2: Extensions in Go](../features/F7-remote-and-extensions.md#f72-extensions-in-go)
- next: Wait for the daily tool to show what an extension is needed for.

---

### [P2][DISCUSSION] When the file store gives way to SQLite

- description: Gotato Desktop starts on Gotato's file store. Searching the text of many conversations or filtering a long list may outgrow it. A SQLite store would implement the `store` contract inside `apps/desktop` (or as a package of its own).
- created: 2026-11-29
- status: HALT
- found: in the first plan
- related: [F2.4: Local storage](../features/F2-sessions-and-workspaces.md#f24-local-storage)
- next: Wait for a search or a list that is too slow.

---

### [P2][DISCUSSION] What Archived adds to Done

- description: The first plan names 3 states for a conversation. Done is defined as set aside. Nothing says what Archived does that Done does not.
- created: 2026-11-29
- status: OPEN
- found: while the docs were written
- related: [F2.3: Open, Done and Archived](../features/F2-sessions-and-workspaces.md#f23-open-done-and-archived)

---

### [P2][DISCUSSION] How two layers that disagree combine

- description: The configuration has 3 layers. Nothing says which wins when two name the same thing, or whether lists such as skills add up.
- created: 2026-11-29
- status: OPEN
- found: while the docs were written
- related: [F4.4: Layers](../features/F4-configuration.md#f44-layers)

---

### [P2][DISCUSSION] How a quick Session for a small job starts

- description: The person wants to start an Agent for a small job in one step with a small Context of its own. 3 things are open: where they start it · what it takes from the conversation they were in · where its result goes.
- created: 2026-11-29
- status: OPEN
- found: while the proposal was rewritten
- blocks: [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job)

---

### [P2][IDEA] The harness as a public Go SDK

- description: Other Go developers could build on the harness without the window, once it has carried real work and stopped changing. It would become a Go module of its own then.
- created: 2026-11-29

---

### [P2][IDEA] A daemon that runs the harness with no window

- description: The same harness could stay running on a server or a home machine behind Gotato's HTTP adapter.
- created: 2026-11-29

---

### [P2][IDEA] Tasks that run on a schedule or on an event

- description: An Agent could start by itself at a set time or when something happens, and report when it ends.
- created: 2026-11-29

---

### [P2][IDEA] Move a conversation between the desk and a server

- description: A conversation and its Workspace could move from the laptop to a server and back. It needs a way to bring code, credentials and local tools along safely.
- created: 2026-11-29

---

### [P2][IDEA] Agents that watch a conversation in the background

- description: Because an idle Agent costs little, small Agents could watch how the Context of a conversation grows and suggest what to trim.
- created: 2026-11-29
