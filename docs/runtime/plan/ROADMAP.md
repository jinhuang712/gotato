# Gotato Runtime — Roadmap

**Current checkpoint:** [CP5: Documents that serve the goal](#cp5-documents-that-serve-the-goal). [CP4: The 0.3.0 release](#cp4-the-030-release) was tagged on 2026-11-29.

The roadmap schedules what [GOALS.md](GOALS.md) checks and what [FEATURES.md](../FEATURES.md) marks as planned. It adds no feature. The guidelines are in [DESIGNS.md](../DESIGNS.md), concrete issues are in [ISSUES.md](ISSUES.md), and open discussions and ideas are in [TODO.md](TODO.md).

## Now & Next

- **Current state:** `v0.3.0` is released (`CP1`–`CP4` ✅) for the root module, `adapters/http`, and `adapters/mcp`, and [F4.7: The Context by part](../FEATURES.md#f47-the-context-by-part) is built since.
- **Order (2026-12-03):** Gotato aims to be the benchmark open-source Go-native harness, and the runtime is what a Go developer embeds to make a service an agent, and what the harness runs on. Its checkpoints are cut by feature group: documents that say so; measures, light before live; tools and their results; the Record; compaction and the Context; examples and a first agent; the release of 0.4.0; and what an operator sees.
- **What drives the order:** what a developer needs to adopt and trust the library, and what the harness asks of its public API ([docs/harness/plan/ROADMAP.md](../../harness/plan/ROADMAP.md)).
- **Next:** [CP5: Documents that serve the goal](#cp5-documents-that-serve-the-goal), then [CP7: Live measures](#cp7-live-measures); [CP6: Light measures](#cp6-light-measures) is met since 2026-12-08. An item that comes up is placed in a checkpoint before it is started.

## Summary

```
Roadmap
├── ✅ CP1: The first release, 0.2.0 — a library that runs on many instances, tagged 2026-10-29
├── ✅ CP2: What a compaction takes out stays readable — the fixes from real use, and a reference for everything a compaction removes
├── ✅ CP3: Layers a team can replace — profiles, one model description, parts and one package per layer
├── ✅ CP4: The 0.3.0 release — the goals checked again, tagged 2026-11-29
│   ├── ✅ CP4.1: Objectives and constraints — met again on 2026-11-28
│   ├── ✅ CP4.2: The scripted benchmarks — measured again beside 0.2.0
│   ├── ✅ CP4.3: The live run — named in the release notes as not measured
│   ├── ✅ CP4.4: Breaking changes are written down — checked against 0.2.0
│   └── ✅ CP4.5: The version is cut — the root and both adapters tagged v0.3.0
├── 🟨 CP5: Documents that serve the goal — the runtime's stance as the runtime's, the harness and its users named
├── ✅ CP6: Light measures — the model layer's three checks, a Turn as fast as in 0.2.0
├── 🟨 CP7: Live measures — the live goals played, several Instances as separate processes
├── 🟨 CP8: Tools and their results — what a canceled or late call printed, a result held once
├── 🟨 CP9: The Record — events and metadata in the middle of a Run, a way back in a Session, a lighter warm Session
├── 🟨 CP10: Compaction and the Context — budgets at the provider's rate, a soft ceiling
├── 🟨 CP11: Examples and a first agent — runnable examples, the time to a first agent
├── ⬜ CP12: The 0.4.0 release — the five libraries on one train, the guides on the new paths
└── ⬜ CP13: What an operator sees — an instance read beyond Go
```

## CP1: The first release, 0.2.0

**Status:** ✅ 2026-10-29

A Session survives the loss of an instance, and many instances behave like one. Tagged as 0.2.0, and a break is written down from this release on.

**Delivers:**

- [F1: Runs](../FEATURES.md#f1-runs)
- [F2: Sessions](../FEATURES.md#f2-sessions)
- [F4: Context](../FEATURES.md#f4-context)
- [F5: Compaction](../FEATURES.md#f5-compaction)
- [F6: Tools](../FEATURES.md#f6-tools)
- [F7: Model](../FEATURES.md#f7-model)
- [F8: Store](../FEATURES.md#f8-store)
- [F9: Many instances](../FEATURES.md#f9-many-instances)
- [F10: Events](../FEATURES.md#f10-events)
- [F11: Extensions](../FEATURES.md#f11-extensions)
- [F12: HTTP API](../FEATURES.md#f12-http-api)
- [F13: MCP adapter](../FEATURES.md#f13-mcp-adapter)
- [F14: Library](../FEATURES.md#f14-library)

**Exit criteria:** each met on 2026-10-25 or before.

- **Objectives**
  - [O1: Session reconstructable](GOALS.md#o1-session-reconstructable-)
  - [O2: The same Record gives the same request](GOALS.md#o2-the-same-record-gives-the-same-request-)
  - [O3: No unplanned change to the prefix](GOALS.md#o3-no-unplanned-change-to-the-prefix-)
  - [O4: A long Session stays within its window](GOALS.md#o4-a-long-session-stays-within-its-window-)
  - [O5: A failure leaves the Session usable](GOALS.md#o5-a-failure-leaves-the-session-usable-)
  - [O6: One owner across instances](GOALS.md#o6-one-owner-across-instances)
  - [O7: No silent stream cutoffs](GOALS.md#o7-no-silent-stream-cutoffs)
  - [O8: No failures caused by Gotato](GOALS.md#o8-no-failures-caused-by-gotato)
  - [O9: Context fidelity](GOALS.md#o9-context-fidelity)
  - [O10: Effect cap holds](GOALS.md#o10-effect-cap-holds)

## CP2: What a compaction takes out stays readable

**Status:** ✅ 2026-11-02

What real use found was fixed in three rounds, each merged and checked on its own: safety and documentation, small compatible code, and a reference for everything a compaction takes out of the Context.

**Delivers:**

- [F5.1.3: What a Segment keeps](../FEATURES.md#f513-what-a-segment-keeps)
- [F5.3: Read back](../FEATURES.md#f53-read-back)
- [F6.7: Large results](../FEATURES.md#f67-large-results)

**Exit criteria:**

- **Objectives**
  - [O3: No unplanned change to the prefix](GOALS.md#o3-no-unplanned-change-to-the-prefix-) holds on a Segment written with refs.
  - [O2: The same Record gives the same request](GOALS.md#o2-the-same-record-gives-the-same-request-) holds on a Segment written with refs.
  - [O4: A long Session stays within its window](GOALS.md#o4-a-long-session-stays-within-its-window-) still holds.

## CP3: Layers a team can replace

**Status:** ✅ 2026-11-03

Each layer does one job, and a team replaces a default without copying the code around it. Definitions, the model bridge, compaction, the store and the host were rebuilt to that rule, and a value is set only through the layer that owns it.

**Delivers:**

- [F2.4: Your own metadata](../FEATURES.md#f24-your-own-metadata)
- [F3: Agent profiles and tasks](../FEATURES.md#f3-agent-profiles-and-tasks)
- [F5.6: Replace a part](../FEATURES.md#f56-replace-a-part)
- [F7.8: Replace a layer](../../models/FEATURES.md#f78-replace-a-layer)
- [F8.3: Your own store](../FEATURES.md#f83-your-own-store)
- [F8.8: Keep definitions](../FEATURES.md#f88-keep-definitions)
- [F9.8: Admission](../FEATURES.md#f98-admission)
- [F14.2: Layers that import only downward](../FEATURES.md#f142-layers-that-import-only-downward)

**Exit criteria:**

- **Constraints**
  - [R1: Each package imports only the layers below it](GOALS.md#r1-each-package-imports-only-the-layers-below-it)
- **Objectives**, met again after the last of these landed, on 2026-11-03
  - [O1: Session reconstructable](GOALS.md#o1-session-reconstructable-)
  - [O2: The same Record gives the same request](GOALS.md#o2-the-same-record-gives-the-same-request-)
  - [O3: No unplanned change to the prefix](GOALS.md#o3-no-unplanned-change-to-the-prefix-)
  - [O4: A long Session stays within its window](GOALS.md#o4-a-long-session-stays-within-its-window-)
  - [O5: A failure leaves the Session usable](GOALS.md#o5-a-failure-leaves-the-session-usable-)
  - [O6: One owner across instances](GOALS.md#o6-one-owner-across-instances)
  - [O7: No silent stream cutoffs](GOALS.md#o7-no-silent-stream-cutoffs)
  - [O8: No failures caused by Gotato](GOALS.md#o8-no-failures-caused-by-gotato)
  - [O9: Context fidelity](GOALS.md#o9-context-fidelity)
  - [O10: Effect cap holds](GOALS.md#o10-effect-cap-holds)

## CP4: The 0.3.0 release

**Status:** ✅ 2026-11-29

The release is 0.3.0 and not 0.2.1, because it holds breaking changes. Its gates are the goals checked again, in the order below, and then the tags. A goal whose last result is dated before 2026-11-02 predates the layers of CP3 and is measured again here.

**Delivers:**

- [F14.4: A small footprint](../FEATURES.md#f144-a-small-footprint)
- [F14.5: A versioned contract](../FEATURES.md#f145-a-versioned-contract)

**Exit criteria:**

- **Sub-checkpoints**
  - [CP4.1: Objectives and constraints](#cp41-objectives-and-constraints) is met.
  - [CP4.2: The scripted benchmarks](#cp42-the-scripted-benchmarks) is met.
  - [CP4.3: The live run](#cp43-the-live-run) is met.
  - [CP4.4: Breaking changes are written down](#cp44-breaking-changes-are-written-down) is met.
  - [CP4.5: The version is cut](#cp45-the-version-is-cut) is met.
- **Do not hold the release,** since they need people or a real model
  - [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-)
  - [M4: Time to a first agent](GOALS.md#m4-time-to-a-first-agent)
  - [B12: The Recap keeps the facts](GOALS.md#b12-the-recap-keeps-the-facts-)

### CP4.1: Objectives and constraints

**Status:** ✅

Run again on 2026-11-27, and on 2026-11-28 on the final code of 0.3.0: the suites of all six modules pass under the race detector, the reference workload played 30 times has no failure caused by Gotato and no Context mismatch, and the counts are in GOALS.

**Exit criteria:**

- **Objectives**, every one but [O11: Breaking changes are written down](GOALS.md#o11-breaking-changes-are-written-down), which [CP4.4: Breaking changes are written down](#cp44-breaking-changes-are-written-down) holds
  - [O1: Session reconstructable](GOALS.md#o1-session-reconstructable-)
  - [O2: The same Record gives the same request](GOALS.md#o2-the-same-record-gives-the-same-request-)
  - [O3: No unplanned change to the prefix](GOALS.md#o3-no-unplanned-change-to-the-prefix-)
  - [O4: A long Session stays within its window](GOALS.md#o4-a-long-session-stays-within-its-window-)
  - [O5: A failure leaves the Session usable](GOALS.md#o5-a-failure-leaves-the-session-usable-)
  - [O6: One owner across instances](GOALS.md#o6-one-owner-across-instances)
  - [O7: No silent stream cutoffs](GOALS.md#o7-no-silent-stream-cutoffs)
  - [O8: No failures caused by Gotato](GOALS.md#o8-no-failures-caused-by-gotato)
  - [O9: Context fidelity](GOALS.md#o9-context-fidelity)
  - [O10: Effect cap holds](GOALS.md#o10-effect-cap-holds)
- **Constraints**
  - [R1: Each package imports only the layers below it](GOALS.md#r1-each-package-imports-only-the-layers-below-it)
  - [R2: A Session runs in a small main with no server or database](GOALS.md#r2-a-session-runs-in-a-small-main-with-no-server-or-database)

### CP4.2: The scripted benchmarks

**Status:** ✅ 2026-11-27

Run on 2026-11-27 with 0.2.0 built beside the current code and played alternately, on a machine with other work running (load average 4 to 10), which the release notes say. Two passes over the whole history that made a Turn 1.2 to 1.4 times slower than in 0.2.0 were removed; a fixed cost of about 0.01 ms a Turn on the smallest tasks was left, and went on 2026-12-08. The reference service's resident memory ([B8: Memory per task](GOALS.md#b8-memory-per-task)) is measured by `bench/refservice/memory.sh`. On 2026-11-28 the final code took 0.96 to 1.02 times as long on the reference tasks as the code measured here, with the same allocations to within 5 a task, and the reference service's binary was 1,280 bytes larger, so the scores stand.

**Exit criteria:**

- **Benchmarks:** measured again and set against their reference
  - [B5: Gotato's time per Turn](GOALS.md#b5-gotatos-time-per-turn)
  - [B6: Time added before the first token](GOALS.md#b6-time-added-before-the-first-token)
  - [B7: Cold-load time](GOALS.md#b7-cold-load-time)
  - [B8: Memory per task](GOALS.md#b8-memory-per-task)
  - [B9: CPU per Turn, at 10, 100 and 1,000 messages](GOALS.md#b9-cpu-per-turn-at-10-100-and-1000-messages)
  - [B10: Startup time](GOALS.md#b10-startup-time)
  - [B11: Concurrent Runs per instance before Gotato's time per Turn doubles](GOALS.md#b11-concurrent-runs-per-instance-before-gotatos-time-per-turn-doubles)
  - [B13: What a user learns](GOALS.md#b13-what-a-user-learns)
- **Comparisons**
  - [C1: Footprint](GOALS.md#c1-footprint) is measured again and set against its reference.
- **Measures**
  - [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-): the sizes and tokens are measured again.
  - [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction): the tokens are measured again.

### CP4.3: The live run

**Status:** ✅ 2026-11-27, by the release notes of 0.3.0, which name B1 to B4 as not measured again against a real provider

The last live results are older than the layers of CP3, and three measures have no cost or time yet. A live run needs a model endpoint and its price, so it is on demand and not in CI. A goal not measured by the release stays ⬜, and the release notes name what was never checked against a real provider, as those of 0.2.0 do.

**Exit criteria:**

- **Benchmarks:** measured again, or named in the release notes as not measured
  - [B1: Cache hit rate](GOALS.md#b1-cache-hit-rate-)
  - [B2: Token cost per task](GOALS.md#b2-token-cost-per-task)
  - [B3: Tool-call success rate, split by cause](GOALS.md#b3-tool-call-success-rate-split-by-cause)
  - [B4: Error rate, split by cause](GOALS.md#b4-error-rate-split-by-cause)

### CP4.4: Breaking changes are written down

**Status:** ✅ 2026-11-27

Each break of 0.3.0 has its before-and-after entry, the shipped packages, the HTTP routes and bodies and the Event kinds were compared with `v0.2.0`, and the HTTP contract version is `"2"`. On 2026-11-28 the 35 names removed after that check were compared again: the 17 that `v0.2.0` had each have an entry, and the 18 others were new in 0.3.0.

**Exit criteria:**

- **Objectives**
  - [O11: Breaking changes are written down](GOALS.md#o11-breaking-changes-are-written-down) is met.

### CP4.5: The version is cut

**Status:** ✅ 2026-11-29

The Unreleased entries became the 0.3.0 entry of 2026-11-29. CI passed on the release commit in all six modules, and the root and both adapters were tagged `v0.3.0` on that commit, as the release procedure in CONTRIBUTING.md says; it is the first tag of `adapters/http`. A new module with an empty module cache got all three through proxy.golang.org, and the example of the getting-started tutorial ran on them.

**Exit criteria:**

- [CP4.1: Objectives and constraints](#cp41-objectives-and-constraints) to [CP4.4: Breaking changes are written down](#cp44-breaking-changes-are-written-down) are met, and the tags are pushed.

## CP5: Documents that serve the goal

**Status:** 🟨, the documents rewritten on 2026-12-03; the maintainer's reading is owed

The runtime's documents spoke as if they were all of Gotato, until 2026-12-03: a stance for purpose-built agents in the cloud reads as Gotato's, and the harness, the desktop app and a Go program that is not a service are missing from them. Every later checkpoint reads them first.

**Delivers:**

- `PHILOSOPHY.md` and `DESIGNS.md`: the stance on tools that change a system, on coding products and on a general agent, said as the runtime's, with the harness and the desktop app named for a person who is present.
- `GLOSSARY.md`: the Harness as the module `harness`, and an Application as what the runtime leaves to its users, the harness and the desktop app among them.
- `PROPOSAL.md` and `FEATURES.md`: Go developers who embed an agent in any program, and the harness, among the people the runtime serves.
- `plan/GOALS.md`: a reference task shaped like everyday desktop work, or a link to the harness's goals that cover it.
- The model layer: [specs/model.md](../../models/specs/model.md) says how a stream recovers for any caller, and [FEATURES.md](../../models/FEATURES.md) has a feature for the catalog of providers.

**Exit criteria:**

- The documents above say what the front page promises, and the maintainer has read them.

## CP6: Light measures

**Status:** ✅ 2026-12-08

What every change to the runtime and the model layer runs at no cost, so each step shows whether it made the library better or worse.

**Delivers:**

- ✅ The model layer's three checks, built on 2026-12-08: a test that writes a wire API outside the package `wire` with its exported names alone, the benchmark `BenchmarkCall` of one call of the layer apart from a Session, and `scripts/models-measure.sh`, which builds the program that only calls a model and reads its size ([F7.8: Replace a layer](../../models/FEATURES.md#f78-replace-a-layer), [F14.7: A model call with no Session](../FEATURES.md#f147-a-model-call-with-no-session)).
- ✅ The smallest tasks as fast as in 0.2.0, since 2026-12-08.

**Exit criteria:**

- **Constraints**
  - [R3: The model layer depends on nothing else of Gotato](GOALS.md#r3-the-model-layer-depends-on-nothing-else-of-gotato): ✅ 2026-12-08.
- **Benchmarks**
  - [B5: Gotato's time per Turn](GOALS.md#b5-gotatos-time-per-turn): back to 0.2.0's on `lookup`: ✅ 2026-12-08, 0.97 times.

## CP7: Live measures

**Status:** 🟨, several Instances played as separate processes on 2026-12-08; the live goals are open

What a checkpoint of the runtime reads at its end with a real model or with Instances that are separate processes. Each run that costs money is proposed with its cost and approved by the maintainer.

**Delivers:**

- [I1: Play the live goals that no run has played yet](ISSUES.md#i1-play-the-live-goals-that-no-run-has-played-yet), whose tasks are built since 2026-12-08
- ✅ A Session that moves to another Instance, a rolling release and an Instance killed in the middle of a Run, played on separate processes of the reference service since 2026-12-08 (`bench/refservice/cluster_test.go`).

**Exit criteria:**

- **Measures:** played with `gotato-workload -live`
  - [M1: Context size and cost per Turn by the Session's age](GOALS.md#m1-context-size-and-cost-per-turn-by-the-sessions-age-)
  - [M2: The first request after an idle return](GOALS.md#m2-the-first-request-after-an-idle-return-)
  - [M3: Cost of a compaction](GOALS.md#m3-cost-of-a-compaction)
- **Objectives**
  - [O6: One owner across instances](GOALS.md#o6-one-owner-across-instances): played on the reference service: ✅ 2026-12-08.

## CP8: Tools and their results

**Status:** 🟨, a canceled or late call keeps what its tool returned since 2026-12-08; the text held twice is open

A tool's result reaches the model whole and is kept once, even when its call is canceled or runs late.

**Delivers:**

- ✅ A call that is canceled or past its deadline keeps what its tool returned for its ended context, and the harness's shell tool returns what its command printed ([F1.7: Limits](../FEATURES.md#f17-limits)).
- The idea [A Tool Result Message holds its text twice](TODO.md#p3idea-a-tool-result-message-holds-its-text-twice)

**Exit criteria:**

- A test with a tool that returns its content the moment its context ends keeps that content in a canceled call, and fails before the fix: ✅ 2026-12-08, `core/toolgrace_test.go`.

## CP9: The Record

**Status:** 🟨, a Session goes back to an earlier Message since 2026-12-08; the other two items are open

An application records what it observes in the middle of a Run in the same Record, and a warm Session holds less beside its Messages.

**Delivers:**

- [I3: Support mid-Run custom application events or metadata updates in Record](ISSUES.md#i3-support-mid-run-custom-application-events-or-metadata-updates-in-record), which the timeline of the harness's `update_session` needs.
- ✅ [F2.7: Go back in a Session](../FEATURES.md#f27-go-back-in-a-session), taken on 2026-12-08 ahead of the other items here, since the harness's CP6: Sessions and the Daemon needed it for its MVP.
- The idea [A warm Session holds about 550 bytes a Message](TODO.md#p3idea-a-warm-session-holds-about-550-bytes-a-message)

**Exit criteria:**

- **Objectives**
  - [O1: Session reconstructable](GOALS.md#o1-session-reconstructable-): with an event written in the middle of a Run.
- **Benchmarks**
  - [B8: Memory per task](GOALS.md#b8-memory-per-task): measured again.

## CP10: Compaction and the Context

**Status:** 🟨, the soft ceiling of a model priced alike built on 2026-12-08

The Context's budgets count at the provider's rate, and a long Session stays lean on a model priced alike at every size. It reads the curves by part of real Sessions, which the harness's heavy evaluation records.

**Delivers:**

- ✅ The kept tail and the Segments' budget at the provider's rate, since 2026-12-09 ([F5.1.5: The kept tail](../FEATURES.md#f515-the-kept-tail), [F5.2.1: The Segment budget](../FEATURES.md#f521-the-segment-budget)).
- ✅ A Segment sized from the room a compaction leaves, worked out from recorded conversations, so a long talk compacts and a low line keeps room for work, since 2026-12-09 ([F5.2.1: The Segment budget](../FEATURES.md#f521-the-segment-budget)). Played with a real model, a merge over a merge among them.
- [I9: With no count from the provider, a Context is sized at 4 bytes a token](ISSUES.md#i9-with-no-count-from-the-provider-a-context-is-sized-at-4-bytes-a-token)
- ✅ A soft ceiling of 400K tokens for a model priced alike at every size, and an idle Session kept warm as long as its prompt cache ([F5.5.6: Past the soft ceiling](../FEATURES.md#f556-past-the-soft-ceiling), [F5.5.3: When idle](../FEATURES.md#f553-when-idle)). What the model still knows after such a compaction is not measured on a real model.
- ✅ A soft ceiling worked out from cost and use, which the harness suggests to the person since 2026-12-08 ([F4.7: A suggested size to compact at](../../harness/features/F4-configuration.md#f47-a-suggested-size-to-compact-at)).
- ✅ Compaction by code and the model together, as the maintainer chose on 2026-12-08: code keeps the conversation and a reference for the work, and the Agent's model writes what the work found ([F5.1.3: What a Segment keeps](../FEATURES.md#f513-what-a-segment-keeps), [F5.1.4: The Recap](../FEATURES.md#f514-the-recap)). Played with a real model.
- ✅ A talk that compacts and merges in the harness's light evaluation since 2026-12-09, the task `long-talk`, which reads the compactions, the merges, the cost of the Recaps and how often the Agent reads the Record back, so each change of compaction is measured against its base ([F5.2.3: A Recap of the Recaps](../FEATURES.md#f523-a-recap-of-the-recaps)).
- ✅ Compaction and read-back in a package of their own, `runtime/compaction`, above the Record, as the maintainer chose on 2026-12-10: every name keeps its name, and the Record no longer knows them.
- [How compaction improves in the long term](TODO.md#p2discussion-how-compaction-improves-in-the-long-term): the steps after that measure, paused by the maintainer on 2026-12-10 until a real Session shows a loss.

**Exit criteria:**

- **Objectives**
  - [O4: A long Session stays within its window](GOALS.md#o4-a-long-session-stays-within-its-window-)
- **Benchmarks**
  - [B12: The Recap keeps the facts](GOALS.md#b12-the-recap-keeps-the-facts-)

## CP11: Examples and a first agent

**Status:** 🟨, the examples built on 2026-12-08; the time to a first agent needs developers new to Gotato

A Go developer who has never seen Gotato runs an agent in their own program from an example, and the time it takes is measured.

**Delivers:**

- ✅ Runnable examples, which `go test` runs and the package documentation shows, each with public packages alone and a Model written in a few lines: one-shot use (`core`, `Example`), a persistent Session (`ExampleRunner_Run_persistent`), a compaction (`ExampleRunner_Compact`), a fork (`ExampleRunner_Fork`) and tools loaded on demand (`ExampleWithToolSet`).
- The idea [A first Runner takes ten lines that say nothing of the agent](TODO.md#p3idea-a-first-runner-takes-ten-lines-that-say-nothing-of-the-agent), which the examples showed.

**Exit criteria:**

- **Measures**
  - [M4: Time to a first agent](GOALS.md#m4-time-to-a-first-agent): measured, in a plain Go program and in a service.

## CP12: The 0.4.0 release

**Status:** ⬜

The five libraries (`models`, the root, `adapters/http`, `adapters/mcp` and `harness`) are released on one train, once the maintainer finds the harness sufficient.

**Delivers:**

- [I4: The guides and the goals still describe 0.3.0](ISSUES.md#i4-the-guides-and-the-goals-still-describe-030)
- The goals checked again, as for 0.3.0, and the tags.

**Exit criteria:**

- **Objectives**
  - [O11: Breaking changes are written down](GOALS.md#o11-breaking-changes-are-written-down)
- **Benchmarks**
  - [B13: What a user learns](GOALS.md#b13-what-a-user-learns): measured again.
- **Comparisons**
  - [C1: Footprint](GOALS.md#c1-footprint): measured again.

## CP13: What an operator sees

**Status:** ⬜

A team that runs the runtime on servers reads an instance beyond Go, with the harness's CP8: Servers and remote Sessions.

**Delivers:**

- The idea [Operators see little of an instance](TODO.md#p3idea-operators-see-little-of-an-instance), on [F10.4: Watch an instance](../FEATURES.md#f104-watch-an-instance).

**Exit criteria:**

- An instance's Events, its metrics and its readiness are read by a tool outside Go.
