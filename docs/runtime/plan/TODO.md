# Runtime TODO

Open design discussions and future ideas for Gotato Runtime. Concrete tasks, defects, and test gaps live in [ISSUES.md](ISSUES.md).

## Open discussions

### [P2][DISCUSSION] A soft ceiling worked out from cost and use

- description: A model priced alike at every size has a soft ceiling of 400K tokens since 2026-12-08 ([F5.5.6: Past the soft ceiling](../FEATURES.md#f556-past-the-soft-ceiling)). The maintainer chose that day what follows it, a feature of the harness and the window, proposed for after the release of 0.1 and not built:
  - It finds the soft ceiling at which the person's own work would have cost least, by playing their recorded requests again at each size, with the model's prices and with what a compaction makes the model read again. No coefficient is asked of anyone.
  - Once the 95% range of that size is within 25% of it, a small hint suggests it, rounded up to a multiple of 50K, with what it saves and how many more compactions it brings. The person takes it, and it is written as `soft_ceiling_tokens` in `models.json`, or leaves it.
  - A switch in Settings turns it off; it is on by default.

  What is missing is Gotato's own measure of what is read again: the tokens of tool results whose files the model had seen before, in the 20 requests after a compaction, beyond the usual. In another agent tool's 87 compactions on this repository it was 21K, known to within 13K, since half of them came from one Session; that puts the least cost on Claude Opus 5.5 at 190K, from 135K to 255K. About 20 compactions from different Sessions would bring it within 25%. Missing the size by 25% costs at most 3.5%. The closed formula was tried and does not do, since what a compaction leaves depends on the limit itself.
- created: 2026-12-01
- status: open
- found: in the review of 2026-12-01
- related: [F5: Compaction](../FEATURES.md#f5-compaction)

### [P2][DISCUSSION] How compaction improves in the long term

- description: On 2026-12-01 the maintainer asked to discuss the compaction of today again, beside its two limits: it closes old Messages into Segments behind a Checkpoint ([F5.1: Close a Segment](../FEATURES.md#f51-close-a-segment)). The limits were taken up and this part was not. Three open items bear on it: whether a model writes the Recap, and what makes the Context grow, both in the harness's [TODO.md](../../harness/plan/TODO.md), and the budgets of the Segments ([I9](ISSUES.md#i9-the-budgets-of-the-segments-count-4-bytes-a-token-which-reads-a-claude-models-segments-small)). How much a Context grows back after a compaction would measure any change to it. Next: the maintainer says what is to improve.
- created: 2026-12-08
- status: open
- found: in the maintainer's reading of the open work on 2026-12-08
- related: [F5: Compaction](../FEATURES.md#f5-compaction)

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
