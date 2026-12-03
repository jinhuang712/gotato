# Runtime TODO

Open design discussions and future ideas for Gotato Runtime. Concrete tasks, defects, and test gaps live in [ISSUES.md](ISSUES.md).

## Open discussions

### [P2][DISCUSSION] A soft ceiling for a model priced alike at every size

- description: Since 2026-12-03 a Session compacts at the start of a Run past the soft ceiling, which is the model's price tier ([F5.5.6: Past the soft ceiling](../FEATURES.md#f556-past-the-soft-ceiling)). A model priced alike at every size has none, so only the ceiling, near its window, compacts it ([F5.4: The ceiling](../FEATURES.md#f54-the-ceiling)). Open: whether such a model gets a soft ceiling too, as a fixed number of tokens or a share of the window, and by what measure, since a longer Context costs more on every request and a compaction costs a Recap and the cache of what it closes. In four other agent tools read on 2026-12-02 the limit is a fixed number of tokens or a share of the window.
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
