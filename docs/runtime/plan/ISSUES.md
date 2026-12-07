# Runtime Issues

Concrete defects, performance tasks, and test/driver gaps against the Gotato Runtime (`core`, `runtime/record`, `runtime/store`, `runtime/profile`, `runtime/host`, `adapters/http`, `adapters/mcp`). Open discussions and speculative ideas live in [TODO.md](TODO.md). The issues of the model layer are in [../../models/plan/ISSUES.md](../../models/plan/ISSUES.md).

## Summary

```text
Issues
├── ⬜ I1: Play the live goals that no driver plays yet [P2 · test]
├── ⬜ I2: The smallest tasks take about 0.01 ms a Turn more than in 0.2.0 [P3 · perf]
├── ⬜ I3: Support mid-Run custom application events or metadata updates in Record [P2 · feature-gap]
├── ⬜ I4: The guides and the goals still describe 0.3.0 [P2 · docs]
├── ⬜ I5: No scenario runs several Instances on a real cluster any more [P2 · test]
├── ⬜ I7: A call that is canceled or past its deadline loses what its tool printed [P2 · bug]
├── ⬜ I9: The budgets of the Segments count 4 bytes a token, which reads a Claude model's Segments small [P2 · bug]
├── ⬜ I10: A fork starts from the whole history, never from an earlier Message [P2 · feature-gap]
└── ⬜ I11: After the continue notice, a real model writes its reply again from the start [P2 · bug]
```

## I1: Play the live goals that no driver plays yet

- status: ⬜ open
- priority: P2
- type: test
- created: 2026-11-03
- description: [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-)'s cost per Turn, [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction)'s time and cost, and [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-) are not measured, because their method is not built. `long_session` runs on a scripted fake model, so a live run cannot play it, and no task pauses past a provider's cache retention. The numbers of [B1: Cache hit rate](GOALS.md#b1-cache-hit-rate-) to [B4: Error rate, split by cause](GOALS.md#b4-error-rate-split-by-cause) are from 2026-10-16 and the live run needs a model endpoint and its price.
- found: re-reading the methods of [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-), [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-) and [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction).
- next: build a live form of the long session, and a task with a pause, in `internal/reftasks`, so `gotato-workload -live` can play them.
- related: [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-), [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-), [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction), [B1](GOALS.md#b1-cache-hit-rate-)–[B4](GOALS.md#b4-error-rate-split-by-cause)

## I2: The smallest tasks take about 0.01 ms a Turn more than in 0.2.0

- status: ⬜ open
- priority: P3
- type: perf
- created: 2026-11-03
- description: Gotato's time per Turn on the reference tasks, with a fake model and a memory store, is back to 0.2.0's for the history tasks since two passes over the whole history were removed from every Turn on 2026-11-27 (an estimate per Message for `context_built`, and the sizing of the Context with no ceiling): `history_1000` is 1.02 times 0.2.0 by the fastest of nine samples of `BenchmarkReferenceTasks`, with the same allocations within 1%. The smallest tasks keep a fixed cost that does not grow with the history: 1.12 to 1.22 times by the benchmark's fastest samples (`lookup` 59.7 µs against 50.9), 1.02 to 1.15 times by 30 plays of `gotato-workload`, and 3 to 6% more allocations. The machine had other work running (load average 6 to 8).
- found: `gotato-workload -plays 30` and `BenchmarkReferenceTasks` built from `v0.2.0` (`git archive`) and from the current code, run alternately three times each, on 2026-11-03 and again on 2026-11-27.
- next: profile `lookup` against 0.2.0 on a quiet machine; the candidates the profile of 2026-11-27 left are the Record's load, the numbering of Events and the tool registry, each a fixed cost of a Run.
- related: [B5: Gotato's time per Turn](GOALS.md#b5-gotatos-time-per-turn), [B9: CPU per Turn, at 10, 100 and 1,000 messages](GOALS.md#b9-cpu-per-turn-at-10-100-and-1000-messages)

## I3: Support mid-Run custom application events or metadata updates in Record

- status: ⬜ open
- priority: P2
- type: feature-gap
- created: 2026-11-29
- description: Applications built over Gotato Runtime (such as `apps/desktop` or cloud multi-agent services) maintain semantic state (`Title`, `Status`, `Progress`) and application-level observations that update mid-Run while tools execute. Without a generic runtime primitive, an application must run a second store/stream beside `record.Record` and `adapters/http` SSE, splitting resumable timeline replay (`after_seq`). Gotato Runtime needs a thin, semantics-free primitive to commit a generic application custom Event (or mid-Run `Session.Metadata` delta) into `record.Record` and publish it over existing `Subscription` / SSE streams — keeping `core` free of any `Subagent`, `Progress`, or UI types (`F2.4`, `AGENTS.md`).
- found: while designing Client–Daemon state persistence and `update_session` for `apps/desktop` (`decision 006`).
- next: first check how much the stored `MetadataChanged` Event already covers, since `Runner.SetMetadata` writes one outside a Run; then design the minimal public-API shape (`Extension` or method on `Session` / `host.Runner`) under `AGENTS.md` *Keeping it small*, add store/SSE serialization and `storetest` coverage, and verify `Record` replay / compaction safety (`O1`, `O3`).
- related: [F2.4: Your own metadata](../FEATURES.md#f24-your-own-metadata), [F10: Events](../FEATURES.md#f10-events)

## I4: The guides and the goals still describe 0.3.0

- status: ⬜ open
- priority: P2
- type: docs
- created: 2026-12-01
- description: Since 0.3.0 every import path of the runtime changed and every module needs Go 1.27.4 ([decision 063](decisions/063-the-tree-is-cut-by-units-and-the-model-layer-stands-alone.md), [decision 062](decisions/062-the-libraries-release-as-one-train-on-the-newest-go.md)). Three kinds of text were left as 0.3.0 has them, on purpose or for want of a measurement. The install guide ([../README.md](../README.md)) and the coding-agent skill tell a reader to pin `v0.3.0`, so their examples import `github.com/jinhuang712/gotato/gotato`, name the test kit and the example application, and ask for Go 1.24, which is right for that tag and wrong for `main`. The goals carry numbers measured on 0.3.0: [B13: What a user learns](GOALS.md#b13-what-a-user-learns) counts 987 exported names, where `gotato-weight` counts 1,312 on `main` with the model layer's providers in and the test kit out; and [C1: Footprint](GOALS.md#c1-footprint) sets a minimum Go of 1.24 below the compared toolkit's 1.26.6, which no longer holds. And the texts of some errors still name packages by their old names (`model: ...`, `use model.ChatCompletions{}`).
- found: while the layers were cut on 2026-12-01.
- next: at the 0.4.0 release, move the install guide and the skill to the new paths and Go 1.27.4, and measure B13 and C1 again; decide with the maintainer whether the error texts change.
- related: [B13: What a user learns](GOALS.md#b13-what-a-user-learns), [C1: Footprint](GOALS.md#c1-footprint)

## I5: No scenario runs several Instances on a real cluster any more

- status: ⬜ open
- priority: P2
- type: test
- created: 2026-12-01
- description: The example application was removed on 2026-12-01, and with it the scenarios that ran it on a local cluster: a Session that moves to another node, a rolling release, and an Instance killed in the middle of a Run. The guarantees themselves are still held without a cluster: one writer per Session by the Store suite and the host's tests, and the fault injection of [F14.6: Test kit](../FEATURES.md#f146-test-kit) kills an Instance after each write and runs three Instances behind a hashing proxy in one process. What is lost is the proof on separate processes and a real load balancer, and the only program in the repository that used the MCP adapter. The tag `v0.3.0` keeps the example and its scenarios.
- found: while the example was removed.
- next: rebuild the scenarios on the reference service (`bench/refservice`), which is already the smallest service around Gotato, when the goals they played are next measured.
- related: [F14.6: Test kit](../FEATURES.md#f146-test-kit)

## I7: A call that is canceled or past its deadline loses what its tool printed

- status: ⬜ open
- priority: P2
- type: bug
- created: 2026-12-02
- description: When a Run is stopped while a tool runs, or a call passes `ToolCallDeadline` and the Run goes on, the core writes the call's result itself and drops what the tool returns. The model reads `context canceled`, or that the tool did not finish and its outcome is unknown, and nothing the tool had produced by then. A shell command that printed for two minutes is the common case, and the model then picks its next step without that output. The tool's progress texts reach subscribers during the call and are never stored.
- found: by a probe of the harness's shell tool on 2026-12-02, then read in `awaitTool` and `toolCallResult` of `core/toolworker.go`; a one-off probe with a tool that returns its content the moment its context ends kept it in 0 of 200 canceled calls.
- next: choose between attaching the progress texts the core already receives to the canceled or late result, which asks nothing of the tool, and a short bounded wait for the tool's own result; then let the harness's shell tool return what was printed.
- related: [F1.7: Limits](../FEATURES.md#f17-limits), [F13.5: Results and progress](../FEATURES.md#f135-results-and-progress)

## I9: The budgets of the Segments count 4 bytes a token, which reads a Claude model's Segments small

- status: ⬜ open
- priority: P2
- type: bug
- created: 2026-12-03
- description: The Segments' budget, the cut of a compaction, a merge and the size of a Context with no count from the provider count 4 bytes a token. On 414 texts of the harness's recorded runs, Claude Haiku 5.5 counted 1 token for 2.25 bytes, so a Claude model's Segments hold about 1.8 times what the budget reads, and the first request after a compaction is sized at about 0.56 of its count; a GPT tokenizer counted 1 for 3.47 bytes, close to the rule. The size against the ceiling takes the provider's rate for what came after the last reply since 2026-12-03 ([decision 065](decisions/065-the-estimate-sizes-what-the-model-reads-and-the-provider-sizes-the-rest.md)), so a Run is guarded, and the Segments merge late.
- found: by counting the texts of the 12 baseline runs of the harness with the provider's free token counter and with `o200k_base`, 2026-12-03.
- next: carry the provider's rate to where a Session keeps none, such as the rate of the last count before a compaction, and measure whether a rate taken between two counts, which leaves out the tokens a provider adds of its own, holds on the first requests of a Session.
- related: [F4.7: The Context by part](../FEATURES.md#f47-the-context-by-part), [F5: Compaction](../FEATURES.md#f5-compaction)

## I10: A fork starts from the whole history, never from an earlier Message

- status: ⬜ open
- priority: P2
- type: feature-gap
- created: 2026-12-07
- description: `Runner.Fork` copies its parent's whole history, so an application cannot let a person go back to an earlier Message, change it and go on from there, which the harness plans as a part of its MVP ([F2.10: Go back to an earlier message](../../harness/features/F2-sessions-and-workspaces.md#f210-go-back-to-an-earlier-message)). A Record only grows at its end, so the way back is a fork that ends before a Message the caller names, and the parent stays whole.
- found: when the maintainer asked on 2026-12-07 whether the harness lets a person go back to a message they sent; `Runner.Fork` takes a Session and a new ID alone.
- next: let a fork name the Message it ends before; decide what it gives when that Message lies inside a Segment, or in a Run whose tool calls it would leave open; then hold with the Store suite that the child reads its parent's Segments and large results up to that point and keeps its parent's cache key.
- related: [F2.2: Fork a Session](../FEATURES.md#f22-fork-a-session)

## I11: After the continue notice, a real model writes its reply again from the start

- status: ⬜ open
- priority: P2
- type: bug
- created: 2026-12-07
- description: A Run that allows it goes on after a reply cut at the output limit: the notice `continue` follows the cut reply, and the model is called again ([F4.4.2: The continue notice](../FEATURES.md#f442-the-continue-notice)). With `claude-haiku-5-5`, an output limit of 150 tokens and 4 continuations allowed, an answer of about 220 words of prose was begun again from its first sentence after the notice in 3 of 3 runs, so the Run ended with four beginnings and no whole answer. The reply right after the first notice held reasoning and no text in 3 of 3. The 3 runs before the notice's tag became `<system:continue>` did the same, so the tag is not the cause. The notice's text speaks of a reply cut "before you acted" and offers "give your final answer", which fits a reply cut while the model reasons and not one cut in the middle of its text. The notice is off by default, and neither the harness nor the test CLI turns it on.
- found: by a probe of the agent alone on 2026-12-07, when each kind of notice was read by a real model under its new tag. One other text was tried, 3 runs: "The reply above was cut off here at the output limit. Go on from exactly where it stops, and do not repeat what is already written." The model began again in 0 of 3; it went on from the cut word in 2 of 3, for a few words, and every other reply held reasoning alone, so a limit of 150 tokens is too small to say that it goes on to the end. The same day 49 more Runs were played, on two questions: an answer of about 900 words at a limit of 600 tokens, and a question the model reasons on at a limit of 200.
  - With the notice's text as it is, the long answer was begun again in 11 of 12 continuations and reached its end in 0 of 3 Runs; the reasoned question was answered in 3 of 4.
  - With two texts, picked by whether the cut reply held text, the long answer went on from where it was cut, with no part begun again, and reached its end in 4 of 4 Runs, and the reasoned question was answered in 4 of 4. The text after a reply that held text was "Your last reply was cut off at the output limit in the middle of its text. Go on from exactly where the text stops, and do not write again what is already written.", and after one that held none "Your last reply was cut off at the output limit before it wrote any text. Keep your reasoning short this time, then take the next step: call a tool, or write your answer, going on from any part of it already written above."
  - A text that says to go on from exactly where the reply stops, sent after a reply that held reasoning alone, ended 13 of 34 Runs with the provider's stop reason `refusal`; the 15 Runs with the two texts above and with the text as it is ended with none. Why the provider refuses is not known.
- next: the maintainer's choice between the two texts above and one text; then a test that holds which text follows which reply, and the same runs on a second model.
- related: [F4.4.2: The continue notice](../FEATURES.md#f442-the-continue-notice), [F4.4.4: The cut-off notice](../FEATURES.md#f444-the-cut-off-notice)
