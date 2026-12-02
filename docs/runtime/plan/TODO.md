# Runtime TODO

Open design discussions and future ideas for Gotato Runtime. Concrete tasks, defects, and test gaps live in [ISSUES.md](ISSUES.md).

## Open discussions

### [P2][DISCUSSION] A soft and a hard compaction limit

- description: The maintainer wants two limits on the size of a Context (2026-12-02). Past the soft limit, 400K tokens as an example, a Session compacts once its Run has ended, so that no work is cut short. The hard limit is the ceiling of today, which compacts a Context before any model call, mid-Run included ([F5.4: The ceiling](../FEATURES.md#f54-the-ceiling)). So one thing is new, a compaction by size at the end of a Run; today nothing acts at a size below the ceiling. One point is open, how the soft limit is set: a fixed number of tokens, a share of the window, either of the two, or a value worked out from the cost and the use of the Session. In four other agent tools read on 2026-12-02 the limit is a fixed number of tokens or a share of the window, and none was seen to work it out from cost or use.
- created: 2026-12-01
- status: open
- found: in the review of 2026-12-01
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
