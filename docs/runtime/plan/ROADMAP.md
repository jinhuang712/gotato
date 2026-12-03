# Gotato Runtime — Roadmap

**Current checkpoint:** none scheduled yet. [CP4: The 0.3.0 release](#cp4-the-030-release) was tagged on 2026-11-29.

The roadmap schedules what [GOALS.md](GOALS.md) checks and what [FEATURES.md](../FEATURES.md) marks as planned. It adds no feature. The guidelines are in [DESIGNS.md](../DESIGNS.md), concrete issues are in [ISSUES.md](ISSUES.md), and open discussions and ideas are in [TODO.md](TODO.md).

## Now & Next

- **Current state:** `v0.3.0` is released (`CP1`–`CP4` ✅) for the root module, `adapters/http`, and `adapters/mcp`.
- **What drives the next runtime work:** Fixes and missing public-API capabilities surfaced by the harness ([../../harness/plan/ROADMAP.md](../../harness/plan/ROADMAP.md)) or cloud service use.
- **Next, by stage (2026-12-03):** all work follows the nine stages of the root `ROADMAP.md`, where daily use of Gotato Desktop leads, and [F4.7: The Context by part](../FEATURES.md#f47-the-context-by-part) is built. The runtime's items, by stage:
  - **2. Clear what stops daily work:** [I7: A call that is canceled or past its deadline loses what its tool printed](ISSUES.md#i7-a-call-that-is-canceled-or-past-its-deadline-loses-what-its-tool-printed).
  - **4. Finish what 0.1 owes:** [I3: Support mid-Run custom application events or metadata updates in Record](ISSUES.md#i3-support-mid-run-custom-application-events-or-metadata-updates-in-record), which the timeline of the harness's `update_session` needs.
  - **5. Make the Context lean:** [I9: The budgets of the Segments count 4 bytes a token](ISSUES.md#i9-the-budgets-of-the-segments-count-4-bytes-a-token-which-reads-a-claude-models-segments-small), once the curves by part of real Sessions show how a Claude model's Segments grow; [A soft ceiling for a model priced alike at every size](TODO.md#p2discussion-a-soft-ceiling-for-a-model-priced-alike-at-every-size), with its measurement on a real model; and the ideas [A warm Session holds about 550 bytes a Message](TODO.md#p3idea-a-warm-session-holds-about-550-bytes-a-message) and [A Tool Result Message holds its text twice](TODO.md#p3idea-a-tool-result-message-holds-its-text-twice).
  - **8. Release 0.4.0,** the five libraries on one train with the harness, once the maintainer finds the harness sufficient: [I4: The guides and the goals still describe 0.3.0](ISSUES.md#i4-the-guides-and-the-goals-still-describe-030), [I1: Play the live goals that no driver plays yet](ISSUES.md#i1-play-the-live-goals-that-no-driver-plays-yet), [I5: No scenario runs several Instances on a real cluster any more](ISSUES.md#i5-no-scenario-runs-several-instances-on-a-real-cluster-any-more) and [I2: The smallest tasks take about 0.01 ms a Turn more than in 0.2.0](ISSUES.md#i2-the-smallest-tasks-take-about-001-ms-a-turn-more-than-in-020), then the tags.
  - **9. Beyond the desk:** [Operators see little of an instance](TODO.md#p3idea-operators-see-little-of-an-instance), with the harness on a server.
- **Open issues:** 7 items in [ISSUES.md](ISSUES.md) (`I1` live goals driver, `I2` `lookup` 0.01 ms per-Turn overhead, `I3` mid-Run custom app events/metadata in `Record`, `I4` guides and goals that still describe 0.3.0, `I5` no scenario on a real cluster, `I7` the output a canceled or late tool call loses, `I9` the Segments' budgets at 4 bytes a token).
- **Open discussions:** 1 in [TODO.md](TODO.md).

## Summary

```
Roadmap
├── ✅ CP1: The first release, 0.2.0 — a library that runs on many instances, tagged 2026-10-29
├── ✅ CP2: What a compaction takes out stays readable — the fixes from real use, and a reference for everything a compaction removes
├── ✅ CP3: Layers a team can replace — profiles, one model description, parts and one package per layer
└── ✅ CP4: The 0.3.0 release — the goals checked again, tagged 2026-11-29
    ├── ✅ CP4.1: Objectives and constraints — met again on 2026-11-28
    ├── ✅ CP4.2: The scripted benchmarks — measured again beside 0.2.0
    ├── ✅ CP4.3: The live run — named in the release notes as not measured
    ├── ✅ CP4.4: Breaking changes are written down — checked against 0.2.0
    └── ✅ CP4.5: The version is cut — the root and both adapters tagged v0.3.0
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

Run on 2026-11-27 with 0.2.0 built beside the current code and played alternately, on a machine with other work running (load average 4 to 10), which the release notes say. Two passes over the whole history that made a Turn 1.2 to 1.4 times slower than in 0.2.0 were removed; a fixed cost of about 0.01 ms a Turn on the smallest tasks is left ([ISSUES.md](ISSUES.md#i2-the-smallest-tasks-take-about-001-ms-a-turn-more-than-in-020)). The reference service's resident memory ([B8: Memory per task](GOALS.md#b8-memory-per-task)) is measured by `bench/refservice/memory.sh`. On 2026-11-28 the final code took 0.96 to 1.02 times as long on the reference tasks as the code measured here, with the same allocations to within 5 a task, and the reference service's binary was 1,280 bytes larger, so the scores stand.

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
