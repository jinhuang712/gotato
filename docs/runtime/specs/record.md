# The Record

A Session has to outlive its Instance, so Gotato keeps what happened in a Record, one Entry at a time, and never rewrites an Entry. The Session in memory is rebuilt from the Record, and nothing else holds the truth. This spec is the Record half of the `record` layer of the [map](ARCHITECTURE.md). Where the log is saved, and what keeps two writers apart, is in `store.md`; compaction and the read-back tools, which are in the same package, are in `compaction.md`.

## TL;DR
- A Record is an append-only log of Entries. Facts rebuild the Session, Log entries only say what happened, and every Entry is also an Event.
- A load starts at the last Checkpoint, which holds the Facts at one point and lists the Segments the Context uses, so a long Session opens as fast as a new one.
- A Session opened for a TaskSpec keeps that TaskSpec in its metadata, so every Instance rebuilds the Session the same.
- A Rewind takes a Session back by appending a Checkpoint with its earlier state, and the history then skips what it left behind.
- A Fork and a spilled result point into a log by position and epoch. They copy no body and never read another Record's future. A clone is the Fork that copies the log, so nothing in it points out of it.

## The Record in memory

`record.Record` is the in-memory form of one Session's log, and the one a live Session commits to. Every change queues an Entry, and a Writer (in `store.md`) writes the queued Entries as one batch. A Record has an identity as a log, its Record epoch, chosen when it is created, so a number means the same Event only within one epoch. `Snapshot` gives a `Document`, a copy with no way to write, for export and tests.

## Facts and log entries

The Record is one line of Entries numbered from 1, and each Entry is a Fact or a Log entry.

```text
 Seq     1             2            3          4              5           6          7
         session_      session_     run_       message_       reply_      reply_     tool_
         created       claimed      started    committed      started     ended      started
 layer   FACT          FACT         FACT       FACT           log         FACT       FACT
         └ Checkpoint
```

One table in the code says which kinds are Facts, so a new kind that is forgotten fails its first write instead of quietly becoming a log entry a load leaves out.

| Facts | Log entries |
|---|---|
| `session_created`, `session_claimed`, `session_released` | `turn_started`, `turn_ended` |
| `run_started`, `run_ended` | `abort_requested` |
| `message_committed`, `notice_committed`, `message_queued`, `notice_queued`, `message_dropped` | `message_rejected` |
| `reply_ended`, `reply_cut_off`, `reply_part_kept` | `context_built`, `reply_started`, `model_retried` |
| `tool_started`, `tool_result_committed`, `tool_loaded`, `tool_unloaded` | `tool_ended`, `tool_result_spilled` |
| `metadata_changed`, `segment_closed`, `compaction_ended` and `session_rewound` (each a Checkpoint) | `compaction_started`, `compaction_failed`, `extension_failed` |

A kind is a Fact when a rebuild that missed it would build another Session ([054: Every Entry a rebuild reads is a fact](../plan/decisions/054-every-entry-a-rebuild-reads-is-a-fact.md)). Log entries only tell what happened, for people and telemetry. Splitting them keeps a load cheap, because its cost follows the state of the Session and not how chatty its Runs were.

## What a rebuild does

A Checkpoint stands in for everything before it, so a load starts at the last one.

```text
 Record   1 ... [seg 3][seg 4][CP 5: lists 3, 4 + tail] 6 ... 71 (head)
                                    └── Facts from here on ──┘
 rebuild  the Messages, metadata and totals (Runs, usage, last Run end, pending notices,
          the Run in flight) from the Checkpoint, then each later Fact
          the Segments the Checkpoint lists, by number, from their segment_closed Entries
          a Claim: the Instance and its Epoch; busy or released
          a Run that started and never ended: ended as failed, cause `interrupted`
          a Tool call that started and has no result: answered "outcome unknown";
          one that never started was not run
```

The Checkpoint names its Segments by number and does not copy them. A Claim is a Fact, and `host.md` covers how it makes one Writer.

## A TaskSpec in the Record

A Session opened for a TaskSpec keeps the TaskSpec as it was, in its first Entry.

```text
 session_created ─ metadata: gotato.agent     the TaskSpec's AgentProfile name
                            gotato.task_spec   the TaskSpec as a JSON document (profile.TaskSpecDoc)
```

Any Instance that loads the Session decodes the document and narrows the AgentProfile it looks up by name, whatever the registered spec says by then. A registered spec that changes reaches only new Sessions. Both keys are the Runner's, and a caller who sets one is refused. How a TaskSpec is registered and narrowed is in `profile.md`.

## A Rewind

A Rewind takes a Session back to before a user Message that started a Run. It rebuilds the state at the Entry before that Run, from the last Checkpoint up to there, and appends it as a new Checkpoint.

```text
 Record   1 ... 20 │ 21 run_started "b" ... 40 │ 41 session_rewound │ 42 run_started "c" ...
                   │                           │    kept 20         │
 history  1 ... 20 ┤     left behind: 21 to 41                      ├ 42 ...
                   └────────────────────────────────────────────────┘
```

A load starts at the new Checkpoint and needs no rule of its own. What reads the log by range, the originals of a Segment and a spilled result found by its call, walks back from its end instead: from each `session_rewound` it goes on at the Entry that one kept. A `session_rewound` in a part left behind is then never met, so a Session can go back into such a part, or on from its end. The end of a part is the last Entry before the next Run or before the Rewind that left it, without the `message_dropped` Entries that Rewind wrote for the waiting notices, so those wait again. Above, going on from the end of "b" keeps 40. The Messages, Segments, loaded Tools, waiting notices and the last Run's end are those of the kept Entry; the metadata, the Runs, the usage, the list of compactions and the next Segment's number go on from now.

## A Fork

A Fork is a new Record that starts from a point in another Record's log, and it writes the Store only. The point is the log's head, or the Entry before the Run that a user Message started, as for a Rewind.

```text
 parent "p"   1 ... 40 ... 58 (head when forked)
                           ▲
 fork "f"     1 session_created   forked_from {p, 58}, its own epoch
              2 segment_closed    inherited Segments, Source = p
              … session_claimed, session_released        ← one Create; the fork starts idle
```

A Segment keeps its number and names the parent as its Source, with the parent's epoch, so the original Messages are read from the parent's log. Nothing of the parent written after position 58 reaches the fork. A Tool call of the parent's Run that had no result yet is answered in the fork as not finished at the time of the fork, since the parent's writer may be alive and about to answer it.

A clone copies the log up to that point instead, and every Entry keeps its number, so the pointers of the Segments and the spilled results hold in the copy as they are.

```text
 parent "p"   1 session_created ... 40 │ 41 run_started ...
                                       ▲ before the Message that started Run 41
 clone "c"    1 session_created   forked_from {p, 40}, its own epoch and creation time
              2 ... 40            as in p, each naming Session c
              41 ...              what the caller set, session_claimed, session_released   ← one Create
```

Of the copied Entries only `session_created` is published, because the others happened in the parent and telemetry counted them there. The clone's Claim takes the Epoch after the last one copied. A message that was queued and not committed at that point is dropped, with the why `forked`. A log with Entries removed, and one whose last Run has not ended, is not copied.

## A spilled result

A Tool Result over one page is stored whole as an Entry of its own, and the Message keeps a preview and a pointer.

```text
 Record   ... 11 tool_started │ 12 tool_result_spilled        │ ... 15 tool_result_committed
                              │    call_id, body (412 KiB)    │       preview + ref result:<call_id>
                              ▲                               │       Spilled{seq: 12, bytes}
                              └───────────────────────────────┘ the Message points back by position
 read_result(ref, page) ─▶ Records.Log(after=11, limit=1) ─▶ the body, one page at a time
```

The body is written before the Message, so a crash between the two leaves a Log entry nobody points to, and nothing else. It is a Log entry, so a load does not read it, and a Session with many large results loads as fast as one with none. A fork that is no clone keeps the parent's Session and epoch in the pointer, so a parent that was deleted and created again reads as pruned and not as another body.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guidelines [the store is the only truth](../DESIGNS.md#1-the-store-is-the-only-truth), [no instance is special](../DESIGNS.md#8-no-instance-is-special) and [a Session has one writer at a time](../DESIGNS.md#11-a-session-has-one-writer-at-a-time), [F8: Store](../FEATURES.md#f8-store), [F2.7: Go back in a Session](../FEATURES.md#f27-go-back-in-a-session), [F3.3.4: A task Session keeps its spec](../FEATURES.md#f334-a-task-session-keeps-its-spec) and [F6.7: Large results](../FEATURES.md#f67-large-results), and decisions [002: The store is the truth](../plan/decisions/002-the-store-is-the-truth-and-memory-is-a-cache.md), [017: An append-only Record](../plan/decisions/017-the-record-is-an-append-only-log.md), [028: Facts and a log](../plan/decisions/028-every-step-is-written-as-facts-and-a-log.md), [030: Every Entry is an Event](../plan/decisions/030-every-entry-is-an-event.md), [040: Large results are spilled](../plan/decisions/040-a-large-tool-result-is-spilled-and-read-in-pages.md), [044: A job only narrows its Agent](../plan/decisions/044-an-agent-profile-and-a-task-spec-are-registered-inline-or-from-a-store.md), [050: A transport is an adapter](../plan/decisions/050-each-package-is-one-layer-named-for-its-job.md) and [054: Every Entry a rebuild reads is a fact](../plan/decisions/054-every-entry-a-rebuild-reads-is-a-fact.md).
