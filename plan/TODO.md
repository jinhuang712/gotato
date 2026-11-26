# TODO

## ongoing

### [P1][ISSUE] Gotato's time per Turn looks 10 to 35% above 0.2.0

- description: the current code takes more time per Turn than `v0.2.0` at 10, 100 and 1,000 messages, with a fake model and a memory store. `history_10`: 0.12 to 0.13 ms against 0.10. `history_100`: 0.40 to 0.46 ms against 0.31 to 0.39. `history_1000`: 2.9 to 3.0 ms against 2.2 to 2.7. The shipped benchmark, `BenchmarkReferenceTasks`, agrees on the current code (0.13, 0.46 and 3.4 ms). The machine had other work running (load average about 5), so every time is noisy and about twice the values of 2026-10-17. The cause is not known; the layers of decisions 044 to 051 touched the Record, the Header and the Session.
- created: 2026-11-03
- status: open
- found: `gotato-workload -plays 30` built from `v0.2.0` (`git archive`) and from the current code, run alternately three times each on 2026-11-03.
- next: repeat the alternation on a quiet machine, and if the gap holds, profile `history_100` and `history_1000` and find what the layers added.
- blocks: [CP4.2: The scripted benchmarks](ROADMAP.md#cp42-the-scripted-benchmarks), [B5: Gotato's time per Turn](GOALS.md#b5-gotatos-time-per-turn), [B9: CPU per Turn, at 10, 100 and 1,000 messages](GOALS.md#b9-cpu-per-turn-at-10-100-and-1000-messages)

### [P2][TASK] Script the resident memory of the reference service

- description: [B8: Memory per task](GOALS.md#b8-memory-per-task) cites the resident memory of `bench/refservice`, but no script or benchmark measures it; `footprint.sh` and `BenchmarkStartup` are the only ones. The two values on record, 12 and 16 MB on 2026-10-16 and 12.1 and 19.7 MB on 2026-11-03, were taken by hand with `ps`, the second after 200 health checks and 200 `POST /v1/sessions`, so they may not be the same procedure.
- created: 2026-11-03
- status: open
- found: running every scripted check of GOALS on 2026-11-03.
- next: add the procedure to `bench/refservice` beside `footprint.sh`, print one JSON object, and name it in its README and in [B8: Memory per task](GOALS.md#b8-memory-per-task).
- blocks: [CP4.2: The scripted benchmarks](ROADMAP.md#cp42-the-scripted-benchmarks), [B8: Memory per task](GOALS.md#b8-memory-per-task)

### [P2][TASK] Play the live goals that no driver plays yet

- description: [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-)'s cost per Turn, [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction)'s time and cost, and [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-) are not measured, because their method is not built. `long_session` runs on a scripted fake model, so a live run cannot play it, and no task pauses past a provider's cache retention. The numbers of [B1: Cache hit rate](GOALS.md#b1-cache-hit-rate-) to [B4: Error rate, split by cause](GOALS.md#b4-error-rate-split-by-cause) are from 2026-10-16 and the live run needs a model endpoint and its price.
- created: 2026-11-03
- status: open
- found: re-reading the methods of [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-), [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-) and [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction).
- next: build a live form of the long session, and a task with a pause, in `internal/reftasks`, so `gotato-workload -live` can play them.
- related: [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-), [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-), [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction)

### [P2][TASK] CI should run `scripts/check.sh` for each module

- description: `.github/workflows/ci.yml` spells out gofmt, vet and test for each module, and `scripts/check.sh` does the same, so the checks have two definitions that can drift.
- created: 2026-11-03
- status: open
- next: make each CI job call `scripts/check.sh <module>`.

### [P2][TASK] Check the Go code of the wiki

- description: the wiki holds 67 blocks of Go code. A few pages say which test runs them, such as `Example` in `gotato/example_test.go`, and the rest are not known to compile. The wiki's own rule says a block is run by a test the page names, or the page says it has not been run.
- created: 2026-11-03
- status: open
- found: splitting the wiki into pages on 2026-11-03.
- next: write a script in `scripts/` that extracts the blocks of each page, compiles them against the root module, and lists the pages whose blocks are not run; then name the test or mark the block.

### [P3][DISCUSSION] Exported names a user sees that may go after 0.3.0

- description: before 0.3.0 the names only another layer calls went behind internal links and the names nothing called went (decision 057). These are visible to a user, so removing one changes what a user's code does and needs its own decision:
  - The 38 `MarshalJSON` methods of the core's Event types repeat `gotato.MarshalEvent`, which writes the kind of any Event. Without them `json.Marshal(event)` loses `kind`, and `record.Document` would need its own encoding.
  - profile's typed errors `UnknownNameError` and `WidenError`, their methods and the `Kind…` constants (11 names) beside the sentinels `ErrUnknownName` and `ErrWidens`; they carry the name and the kind a caller may want.
  - profile's stored-document types (`AgentProfileDoc`, `TaskSpecDoc`, `CompactDoc`, `ToolSetRef`) appear in no exported signature, and `TaskSpec.Narrow`, `TaskSpec.Apply`, `Catalog.Model`, `Catalog.Tool`, `Catalog.ToolSet` and `ToolSetMode.Valid` are called only inside `profile`.
  - storetest's `CheckRecords`, `CheckLister` and `CheckLiveness` are the `Run…` suites without `testing.T`.
  - adapter/mcp's `WithClientInfo` and `WithoutNotifications` are settings with no stated reason, each set by one test.
  - record's `Cutter`, `Picker` and `Trigger` have one implementation each, while the Compactor's doc promises that a user can replace a part.
  - `ContextTransformer` and `MessageConverter` shape the model's view beside `ContextBuilder`, with no implementation outside the core's tests.
  - The store's options for hosts (`WithGuard`, `WithHolderCheck`, `WithWaited`, `Writer.SetPublisher`, `Writer.Resume`, `WriteTimeout`) are used only by `host`; they stay exported for a team that writes its own host, which is not a use anyone has asked for yet.
- created: 2026-11-27
- status: open
- found: the review of the exported names before 0.3.0, with the questions of *Keeping it small* in AGENTS.md.
- next: decide each with the questions of *Keeping it small*; a removal is a break with its CHANGELOG entry.
- related: [B13: What a user learns](GOALS.md#b13-what-a-user-learns)

### [P3][IDEA] Operators see little of an instance

- description: Instance Events are readable only from Go, there is no hook for metrics, and `/readyz` reports four fields.
- created: 2026-11-03
- status: open
- found: rewriting RUNBOOK.md on 2026-11-03.
- related: [F10.4: Watch an instance](../FEATURES.md#f104-watch-an-instance)

### [P3][TASK] Two READMEs hold command blocks longer than two lines

- description: `bench/refservice/README.md` and `internal/cmd/gotato/README.md` hold multi-line commands, which the doc rules put in a script the doc names.
- created: 2026-11-03
- status: open
- next: move each block to a script beside the README and name it there.

### [P3][IDEA] A warm Session holds about 570 bytes a Message

- description: a warm Session holds 8 to 15 KB with 10 Messages, 49 to 73 KB with 100 and 575 to 586 KB with 1,000, nearly three times the Messages' own size. What the Record keeps beyond the Messages is the first place to look if this needs to come down.
- created: 2026-11-03
- status: open
- related: [B8: Memory per task](GOALS.md#b8-memory-per-task)

### [P3][TASK] About fifteen settings in FEATURES give no reason

- description: the numbers have no reason beside them: 8 waiting Steers, 4 Follow ups, 20K tokens of idle compaction, a kept tail of 20K tokens or a quarter of the window, 10,000 warm Sessions, 30 minutes before the time-away notice, 5 s of waiting for a release, 10 s for a dead instance's row, a page of 100 Sessions, a 15 s SSE comment, a 10 s MCP connect and a 2K-token cut. The guide says a setting needs a reason. The same defaults are also written in RUNBOOK.md, in specs/session.md, specs/compaction.md and specs/host.md, and in GLOSSARY.md, so a change of one number has to be made in up to four docs.
- created: 2026-11-03
- status: open
- found: reading [FEATURES.md](../FEATURES.md) against its guide on 2026-11-03.
- next: find each reason in the specs and decisions, and add it in one clause, or write down that there is none. RUNBOOK.md already holds the defaults of the host's settings, so FEATURES could say "a bound the host sets" and leave the number to RUNBOOK.md, which solves the missing reason and the second copy of the number together.

### [P3][DISCUSSION] The layer order is written in four documents

- description: the order `host`, `profile`, `store`, `record`, `gotato`, `ref` and the import rules are stated in AGENTS.md (*Hard architectural rules*), in specs/ARCHITECTURE.md, in wiki/reference/packages.md and in [R1: Each package imports only the layers below it](GOALS.md#r1-each-package-imports-only-the-layers-below-it). `gotato/layering_test.go` holds the truth. A change to the order has to be made in all four.
- created: 2026-11-03
- status: open
- found: reading AGENTS.md against the skill's rules on 2026-11-03.
- next: decide which document owns the rule, likely specs/ARCHITECTURE.md, and let the others point to it.
