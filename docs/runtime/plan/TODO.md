# Runtime TODO

Open design discussions and future ideas for Gotato Runtime. Concrete tasks, defects, and test gaps live in [ISSUES.md](ISSUES.md).

## Open discussions

### [P2][DISCUSSION] How compaction improves in the long term

- description: On 2026-12-01 the maintainer asked to discuss the compaction of today again, beside its two limits: it closes old Messages into Segments behind a Checkpoint ([F5.1: Close a Segment](../FEATURES.md#f51-close-a-segment)). The limits were taken up, and on 2026-12-08 the maintainer chose compaction by code and the model together, which is built: the conversation word for word, a reference for the work, and the model's Recap. Open are the Recap a long Run waits for in its middle, about 9 seconds, and what makes the Context grow, in the harness's [TODO.md](../../harness/plan/TODO.md). How much a Context grows back after a compaction would measure any change to it. On 2026-12-09 the maintainer asked how far the model can decide a compaction, since some of its sizes are guesses. The answer taken: a compaction bets on what later work needs, a ref makes a wrong bet cost one more read, and what must stay in the Context is what the model would not know to look for. Four small steps follow, in this order, each measured by the first: a talk that compacts and merges in the light evaluation, with its compactions, its merges, the cost of its Recaps and how often the Agent reads the Record back, which is built; a line for what a Segment leaves out that says what is there; fewer sizes; and the model's say in which of the oldest Segments merge, which the frame allows as a `Picker`. The model does not choose when to compact, and code keeps the sizes and the ceiling. The maintainer then chose how the model takes part: of the 31 sizes compaction fixes, 5 judge content (how much history stays, which of the user's older messages stay word for word, how a long message is folded), and for those the model chooses in the call that writes the Recap, by what it writes, while code keeps a default and the limits. The first was tried that day and not taken: telling the model the room of its Segment in the ask left the Recaps as they were over 3 trials a side under a line of 24K tokens, 1.5 to 2.9 KB each without it and 1.3 to 2.3 KB with it, the spread of every reading overlapping, since a Recap fits its room there either way. It is not measured where the room binds, nor at the default line. One trial of the 13 played answered 8 of 15, calling 6 numbers unknown that its Context held: the task's sentence "Its case number is" could be read as another object's. The task was reworded that day: it names the exhibit with its number, asks 7 questions on the chatter beside its 15 on the facts, gives a score, and runs under a line of 16K tokens, where it merges 2 to 4 times. What the Agent knows to look for, it finds: 5 trials of 6 answered 22 of 22 by searching the Record, and one answered 15, since a hit of the search does not say where its message stands in the talk. The task does not ask yet for what the model would not know to look for, such as a rule the person set early, which the choice of the messages that stay word for word would serve. Later that day the maintainer set the form to reach in the harness, the closed Messages as files in a Session's Scratchpad, which a first trial supports: the harness's [TODO.md](../../harness/plan/TODO.md) holds it. On 2026-12-10 the maintainer paused the model's choices, the second of which had been designed and not built: the model naming, in the call that writes the Recap, the user's messages that stay word for word. No measurement has shown a fixed size to cause a loss, and that choice binds only once the user's own words pass a quarter of the Segments' budget, 1,000 tokens under a line of 16K or 32K and 10,875 under one of 400K. It is taken up again when a real Session shows a rule or a fact lost, and the task `long-talk` then gets a question on a rule set early. Asked that day whether compaction is over-designed, the reading was: four of its five parts have one implementation each and nothing outside the package sets one, and 5 of its 31 sizes judge content. A pass that only removes, after the window's 0.1, is proposed and not decided; compaction left the package `record` for a layer of its own that day, which such a pass starts from.
- created: 2026-12-08
- status: open
- found: in the maintainer's reading of the open work on 2026-12-08
- related: [F5: Compaction](../FEATURES.md#f5-compaction)

### [P2][DISCUSSION] Three layers from the top down: a Session, many Sessions and the window

- description: On 2026-12-09 the maintainer stated the architecture from the top down: the runtime is the smallest unit, one Session; the harness is the platform that composes N Sessions; the desktop app carries the UI; and no layer depends on one above it. Today [063: The tree is cut by units](decisions/063-the-tree-is-cut-by-units-and-the-model-layer-stands-alone.md) cuts six units, each usable without those above it, and four tests hold the imports (`models/boundary_test.go`, `core/layering_test.go`, `harness/boundary_test.go`, `apps/desktop/boundary_test.go`). Two points are open. First, the runtime is more than one Session today: `runtime/host` hosts many Sessions on many instances, with their admission, drain and fork, while the composition of Sessions (sub-agents, messages between Sessions) is planned for the harness ([F2.9: Multi-agent orchestration](../../harness/features/F2-sessions-and-workspaces.md#f29-multi-agent-orchestration)); open is whether hosting N independent Sessions stays in the runtime and only their composition goes to the harness, or the line moves. Second, the tests see imports and not concepts: a field, an Event or a call added to a lower layer for the window alone passes them, and `harness/boundary_test.go` still lists 3 files that reach past `host.Runner` into the store. Open is how such a reverse dependency of concepts is caught, and whether the principle becomes a decision and a line of AGENTS.md.
- created: 2026-12-09
- status: open
- found: in the maintainer's statement of the architecture on 2026-12-09
- related: [063: The tree is cut by units](decisions/063-the-tree-is-cut-by-units-and-the-model-layer-stands-alone.md), [050: Each package is one layer](decisions/050-each-package-is-one-layer-named-for-its-job.md)

## Ideas & deferred

### [P3][IDEA] Operators see little of an instance

- description: Instance Events are readable only from Go, there is no hook for metrics, and `/readyz` reports four fields.
- created: 2026-11-03
- status: open
- found: rewriting RUNBOOK.md on 2026-11-03.
- related: [F10.4: Watch an instance](../FEATURES.md#f104-watch-an-instance)

### [P3][IDEA] A warm Session holds about 550 bytes a Message

- description: a warm Session holds 7 KB with 10 Messages, 43 KB with 100 and 551 KB with 1,000 (2026-11-27), nearly three times the Messages' own size. What the Record keeps beyond the Messages is the first place to look if this needs to come down.
- created: 2026-11-03
- status: open
- related: [B8: Memory per task](GOALS.md#b8-memory-per-task)

### [P3][IDEA] A Tool Result Message holds its text twice

- description: A Tool Result Message keeps the result's content in its Parts and again in its Tool Result, so the Record and a warm Session hold that text twice; the wire sends it once, and since 2026-12-03 the estimate counts it once. Open: whether one of the two copies can go, and what then reads the other. An image is held twice the same way, in base64: the images of one result take about 1.5 MB together inside the 4 MiB of a Message, a Record takes twice the bytes of every image, and the harness's `view` leaves what takes too many bytes to calls of their own, which costs the model a request (found with `view` on 2026-12-04).
- created: 2026-12-03
- status: open
- found: closing I8, the Context estimate that counted the text twice, on 2026-12-03.
- related: [F4.7: The Context by part](../FEATURES.md#f47-the-context-by-part), [B8: Memory per task](GOALS.md#b8-memory-per-task)

### [P3][IDEA] A first Runner takes ten lines that say nothing of the agent

- description: Writing the runnable examples showed where a developer new to Gotato stumbles. No public Model or stream of a fixed script exists, so every example writes about 20 lines of one. A store that is both Records and Liveness is named twice in `store.Store{Records: f, Liveness: f}`. A Runner with one Agent needs `profile.NewRegistry(nil)` and a registration before `host.New`. And a fork answers its Session's ID as `ID` where a Run answers `SessionID`. Open: which of them earns a call of its own under *Keeping it small*, since each adds a name to learn; the timed sessions of [M4: Time to a first agent](GOALS.md#m4-time-to-a-first-agent) would say.
- created: 2026-12-08
- status: open
- found: writing the examples of `runtime/host` and `core` on 2026-12-08.
- related: [F14: Library](../FEATURES.md#f14-library), [M4: Time to a first agent](GOALS.md#m4-time-to-a-first-agent)
