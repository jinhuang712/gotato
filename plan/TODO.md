# TODO

## ongoing

### [P2][TASK] Play the live goals that no driver plays yet

- description: [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-)'s cost per Turn, [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction)'s time and cost, and [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-) are not measured, because their method is not built. `long_session` runs on a scripted fake model, so a live run cannot play it, and no task pauses past a provider's cache retention. The numbers of [B1: Cache hit rate](GOALS.md#b1-cache-hit-rate-) to [B4: Error rate, split by cause](GOALS.md#b4-error-rate-split-by-cause) are from 2026-10-16 and the live run needs a model endpoint and its price.
- created: 2026-11-03
- status: open
- found: re-reading the methods of [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-), [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-) and [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction).
- next: build a live form of the long session, and a task with a pause, in `internal/reftasks`, so `gotato-workload -live` can play them.
- related: [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-), [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-), [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction)

### [P3][ISSUE] The smallest tasks take about 0.01 ms a Turn more than in 0.2.0

- description: Gotato's time per Turn on the reference tasks, with a fake model and a memory store, is back to 0.2.0's for the history tasks since two passes over the whole history were removed from every Turn on 2026-11-27 (an estimate per Message for `context_built`, and the sizing of the Context with no ceiling): `history_1000` is 1.02 times 0.2.0 by the fastest of nine samples of `BenchmarkReferenceTasks`, with the same allocations within 1%. The smallest tasks keep a fixed cost that does not grow with the history: 1.12 to 1.22 times by the benchmark's fastest samples (`lookup` 59.7 µs against 50.9), 1.02 to 1.15 times by 30 plays of `gotato-workload`, and 3 to 6% more allocations. The machine had other work running (load average 6 to 8).
- created: 2026-11-03
- status: open
- found: `gotato-workload -plays 30` and `BenchmarkReferenceTasks` built from `v0.2.0` (`git archive`) and from the current code, run alternately three times each, on 2026-11-03 and again on 2026-11-27.
- next: profile `lookup` against 0.2.0 on a quiet machine; the candidates the profile of 2026-11-27 left are the Record's load, the numbering of Events and the tool registry, each a fixed cost of a Run.
- related: [B5: Gotato's time per Turn](GOALS.md#b5-gotatos-time-per-turn), [B9: CPU per Turn, at 10, 100 and 1,000 messages](GOALS.md#b9-cpu-per-turn-at-10-100-and-1000-messages)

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
