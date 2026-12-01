# Runtime TODO

Open design discussions and future ideas for Gotato Runtime. Concrete tasks, defects, and test gaps live in [ISSUES.md](ISSUES.md).

## Open discussions

### [P2][DISCUSSION] A soft and a hard compaction, beside the compaction of today

- description: Today a Session compacts in one way: it closes old Messages into a Segment behind a Checkpoint, for one of six reasons (past its budget, past its ceiling, on an overflow, before the provider's cache expires, before it leaves memory, or on demand). The maintainer wants this looked at again as a soft compaction and a hard compaction beside that one. What each of the two means, and what it would change in the request the model receives, is the first point to settle.
- created: 2026-12-01
- status: open
- found: in the review of 2026-12-01
- related: [F5: Compaction](../FEATURES.md#f5-compaction)

### [P2][DISCUSSION] Whether one agent runs without the live Session

- description: The maintainer's rule is that the smallest unit is one agent, in memory, and that the Session rises above it. In code the Loop and the live Session are one package, `gotato`, which runs in memory with options alone, and `core` below it holds the values an agent and a model exchange and the reading of one reply. A trial on 2026-12-01 drew the seam a Loop in `core` would call: 20 methods, or 12 with 13 Event types that carry no Session, because the Loop commits each step, numbers each Event and takes a steer between Turns ([061](decisions/061-gotato-is-cut-by-who-deploys-it.md)). Open: accept the two packages as they are and settle what each is called in the documents, where "the core" still means `gotato`; or build the larger seam so that `core` alone runs an agent.
- created: 2026-12-01
- status: open
- found: in the trial of 2026-12-01
- related: [F14: Library](../FEATURES.md#f14-library)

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
