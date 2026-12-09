# Compaction

A Session grows with every Turn, and the model can read only so much. Compaction closes the old Messages into a Segment, a compact copy that stays on the Record, so the Context holds the Segments and the newest Messages. This spec is the compaction half of the `record` layer of the [map](ARCHITECTURE.md), with the form of a reference in `core/ref`. A default number is a constant of the package `record`, or of `host` for the idle timer and the soft ceiling, and its doc comment is its home.

## TL;DR
- A compaction closes the Messages since the last Checkpoint, less a kept tail, into a Segment; one batch writes the Segment and a Checkpoint.
- Code builds the Segment; the model writes only the Recap, which may be absent.
- Past their budget, the oldest Segments merge. A failed compaction never half-writes.
- What a Segment leaves out stays readable: a ref stands for it, and `read_result` returns the original from the Record.
- A fixed frame, `record.Compactor`, runs the steps and alone writes. A user replaces a step, and the frame keeps every guarantee whatever the step returns.

## The Record over time

The Record only grows; a load starts from the last Checkpoint and reads nothing before it.

```text
Record  Messages ... │Seg 1│CP 1│ Messages ... │Seg 2│CP 2│ tail │ new Messages ─▶
                                                       ▲
        read by nobody: before the last Checkpoint     └ last Checkpoint: a load starts here
```

A compaction is an append, so nothing is rewritten and the old Messages stay readable. A Segment is written before the Checkpoint that lists it, so a Checkpoint never points at a Segment that is not there.

## What the model is sent

The Context is a stack; a compaction changes the bottom and leaves the top as it was.

```text
   before                      after one compaction
┌──────────────────┐        ┌──────────────────┐
│ system + tools   │        │ system + tools   │ ┐ same bytes:
│ Segment 1        │        │ Segment 1        │ │ the provider's
│ Segment 2        │        │ Segment 2        │ ┘ cache prefix
├──────────────────┤        ├──────────────────┤
│ Messages since   │ ─────▶ │ Segment 3 (new)  │ written once
│ the Checkpoint   │        │ kept tail        │
└──────────────────┘        └──────────────────┘
```

The provider's prompt cache matches on a prefix, which is why a Segment is written once and never edited. The kept tail is the newest Messages, left whole. In the middle of a Run it always holds the Run's last reply and everything committed after it, since the next model call continues from there.

## One compaction

Steps run top to bottom, and only step 5 writes.

```text
 Loop / hook                  Recap model              Store
     │ 1 cut: the Cutter picks the kept tail              │
     │ 2 compaction_started        │                      │
     │ 3 ──── Recap request ─────▶ │                      │
     │   ◀── Recap, or an error ── │                      │
     │ 4 the Builder builds the Segment                   │
     │ 5 segment_closed + Checkpoint ── one batch ──────▶ │  ◀ the only write
     │ 6 tool_unloaded, one per tool not kept             │
     │ 7 merge, if the Segments pass their budget         │
```

The model is asked for one thing, the Recap, so a bad answer cannot damage the Segment. The Segment and the Checkpoint go in one batch, so either both exist or neither does. With the default `SegmentStore`, the Record, the batch is queued and the Writer writes it at the next Step of the Turn.

## The frame and its parts

A compaction is a frame around parts. The frame runs the parts in a fixed order and is the only thing that writes; a part returns a value.

```text
              ┌──────────────── Compactor (the frame) ─────────────────┐
 TurnState ─▶ │ Trigger ─▶ Cutter ─▶ Recap ─▶ Builder ─▶ check, stamp  │
              │ (due?)    (cut at)  (text)   (Segment)       │         │
              │ Picker ─▶ Recap or digest ─▶ check, stamp    │ (merge) │
              └──────────────────────────────────────────────┼─────────┘
                                                             ▼
                                   SegmentStore: one batch per call (the only write)
```

The table lists the parts a team can replace. A nil part is its default.

| Part | Answers | Default |
|---|---|---|
| `SegmentStore` | where the Segments, the tail and the loaded Tools live, and how a batch is written | `*record.Record` |
| `Trigger` | is a compaction due, and why | `CeilingTrigger` |
| `Cutter` | where the tail starts | `TailBudget` |
| `Builder` | the words of the Segment | `CodeSegments` |
| `RecapWriter`, `MergeRecapWriter` | the Recap of a Segment, and of a merge | none |
| `Picker` | how many of the oldest Segments merge | `OldestToHalf` |

The frame keeps four rules, whatever a part returns.

| Rule | What the frame does |
|---|---|
| Writes | One batch per `SegmentStore` call. A part that fails, panics or breaks a rule drops the compaction (`compaction_failed` with the cause `extension_failure`, nothing written) and never the Run. A part gets copies of its arguments. |
| The prefix stays | No Segment is dropped or moved. The frame moves the cut forward to a Turn boundary, so a tool call keeps its result, and, mid-Run, back to keep the Run's last Turn. A merge replaces two or more of the first Segments. |
| Segments are written once and stay readable | The frame stamps the numbers and the Message IDs, and appends the Recap escaped. It refuses a Segment whose text holds a tag, a Message that is not a plain user or assistant Message, and a ref that names nothing the Segment closed. |
| Per Turn | A Turn compacts at most once. A Run still past the ceiling after its compaction ends `limit_exceeded` ([038: A limit guards a real failure](../plan/decisions/038-a-limit-guards-a-real-failure.md)). |

The frame does what a mistake would turn into lost history or a cold cache: the write, the numbers, the escaping, the cut at a Turn boundary. A part does what a team has a view on: when, where, what to say.

## A merge

The oldest Segments become one at the front, with one Recap and a Checkpoint of their own; `read_segment` still reads 1 to 3.

```text
before   [Seg 1][Seg 2][Seg 3][Seg 4][Seg 5] tail
after    [Seg 1-3, one Recap][Seg 4][Seg 5] tail
          └─ new bytes ─────┘ └─ unchanged ─┘
```

The merged Segment keeps the user's messages, the newest up to a quarter of the budget, and the Recap stands for the rest. It drops the notices, which told facts of their moment. Between two messages one line names what was there, as in `left out: calls:1.1 msg:m05`. A digest by code also quotes the start of each message.

Each Segment costs tokens every Turn, so past their budget the oldest become one. Only the front of the Context changes, so the cache loses as little as it can. The refs go through the merge, so a line of the front Segment still has a way back to its original after many merges. A merge whose Picker, Recap or write fails merges nothing, and the Segments stay as they were.

## What a Segment keeps, and the way back

A Segment shows the user's messages, each Run's final reply and the Recap. One ref stands for the tool calls between two of them, so the work takes no room and can still be reached step by step.

```text
Some charges in last night's batch failed. Why?
2 calls [calls:1.1]                       calls:<segment>.<group>
  └ read_result lists them:  payments.get_batch {"batch_id":"B-1"} → ok [result:c1]
      └ read_result returns the call and its whole result    result:<call_id>
3 of 412 failed.
```

The table shows what the default Builder, `CodeSegments`, writes for each thing it closes. A Segment holds half the Segments' budget, `SegmentInfo.BudgetTokens`: past it, the newest of these stay as the table says, and before them only the user's messages, the newest, with one line between two of them that names what was left out, as a merge writes it. Its header says so.

| What was closed | What the Segment holds |
|---|---|
| a user Message, a Run's final reply | word for word; one past a limit is folded: its start, a line with its ref `msg:<message_id>`, and its end |
| the tool calls between two of them | with a Recap, their number and one ref |
| the same with no Recap | the newest of them, in half the Segment at most, one line each: time, tool, its arguments cut short, `ok` or the error code, and `[result:<call_id>]`, a repeated call counted; a ref for the older ones; and the line `ref msg:<id>` after each message |
| an image or a file | a placeholder that names its kind and size |
| a notice from the service | word for word; Gotato's own notices are left out |
| a Run's other text, its reasoning, the tool results | nothing; the refs lead back to them |

`read_result(ref)` returns the original of a ref, page by page, from the Record, so every instance resolves it alike, after a merge and in a Fork too. `read_segment(n)` returns a whole Segment, and `read_segment(find="text")` the lines that hold a text, each with its ref, so a model that knows a number or a name need not open the originals to find it. Reasoning gets no ref and is not read back. The ref form is a contract, since a Segment carries it forever, so it lives in the small public package `core/ref`.

## The Recap

The Recap is the one part of a Segment a model writes, and nothing writes it unless the team sets a writer. `ModelRecap` is the Agent's own model: it sends the Context the next call would send, so the provider reads it from the cache, followed by one user message that asks for the Recap and is never stored. The request offers the tools, since it is the next call's own, so the ask says that a reply which calls one is thrown away. Its output limit is the model's own, since a model's reasoning counts in it.

The answer keeps five headings, in this order, and may leave out any but the first:

```text
## What happened      ## Key facts      ## Decisions      ## Open items      ## Where it stands
```

A Recap that breaks the form, calls a tool or stops at the output limit fails, and it costs only itself: the Segment is closed without one, and the compaction records why (`recap_error`). With no merge writer, code writes a digest of the merged Segments instead, under `## What happened`, with their refs.

## Size against the ceiling

These triggers compact a Session; each is recorded as the compaction's `why`.

```text
tokens ▲  (a compaction drops the size to Segments + tail)
       │
ceiling┼ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─
       │                         ● past_ceiling: checked before each model call
soft   ┼ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─
       │                         ● past_soft_ceiling: when a Run ends, else at the next Run's start
       │            ● before_unload / before_cache_expires: a warm Session goes idle
       │   ● on_demand: the service asks, at any size
       │
       │   ✕ overflow: the provider refused the request as too long, at any size
```

An overflow is the provider saying no, so it can happen below the ceiling when the size estimate was low. A Turn compacts at most once, so if the retry is refused again the Run ends instead of looping. The Segments have a budget of their own, and a Run's first Turn that finds them past it merges alone (`past_budget`).

The ceiling is the model's window less a reserve, unless the Agent sets its own. A negative ceiling turns the size trigger off, and with no window and no ceiling only an overflow compacts.

A Session's size is the provider's count of its last request, and what came after the last reply at the rate of that count, at most a token a byte. With no count, as after a compaction, which clears the counts of the Messages it keeps, it is the estimate of the request, its bytes over 4. A compaction counts the kept tail and the Segments' budget at the provider's rate too, taken between the first and the last count since the Checkpoint, so 20K tokens are 20K as the provider counts them ([065: The estimate sizes what the model reads](../plan/decisions/065-the-estimate-sizes-what-the-model-reads-and-the-provider-sizes-the-rest.md)).

The soft ceiling is a size that costs more and does not fail: the Agent's own, else the model's price tier (`ModelFacts.PriceTierTokens`), else 400K tokens where the ceiling is higher. A Run that grows past it goes on, so no work is cut short, and the Session compacts as soon as the Run ends, on the host's warm copy, while nobody waits for it. A message that arrives meanwhile cancels that compaction and is served first, and its Run compacts before its first call instead, as does a Session with no warm copy or with the idle compaction off.

```text
 Run 1 ends ── compaction ── ✕ a message cancels it
                  └ the Recap call goes on ───────────┐
                             └ Run 2 starts ─ compacts ┴ the same Recap ─ first call
```

The Recap call outlives the canceled compaction, so Run 2 waits only for the rest of it. The host hands it over only when the writer was shown all that Run 2 closes and the Session has not gone back since, and ends it when no compaction is due any more. A Stop ends Run 2 at once, and the compaction after it takes the same Recap ([064: Past the soft ceiling, compact when a Run ends](../plan/decisions/064-past-the-soft-ceiling-a-session-compacts-when-its-run-ends.md)).

The Segments' budget comes from the lower of the two lines, so the Segments alone never keep the Context past it:

```text
 room   = line − tail (20K, ≤ line/4) − read again after a compaction (32K, ≤ line/3)
 budget = room / 8, at least 4K (≤ line/4), at most 50K     merge past it
 one    = budget / 2                                          a Segment's own
```

However often a Session compacts, seven eighths of the room stay for its work ([066: A Segment is sized from the room a compaction leaves](../plan/decisions/066-a-segment-is-sized-from-the-room-a-compaction-leaves.md)).

An idle compaction runs on the warm Session's own timer, outside any Run, and a message that arrives cancels it. Its time comes from two clocks, how long the host keeps the Session warm (`TTL`) and how long the provider keeps the cache (`retention`). A host that sets no `TTL` follows the cache:

```text
 TTL    = the host's, else retention if retention ≥ 2 × IdleLead, else 60 minutes
 lead   = min(IdleLead, TTL / 2)
 after  = TTL − lead                                   why: before_unload
 if retention ≥ 2 × IdleLead and retention − lead ≤ after:
 after  = retention − lead                             why: before_cache_expires
```

On demand, a call that does nothing says why: `below_min_tokens`, or `nothing_to_close`. A Session running on another instance is waited for, as for a Run, then refused as `busy`.

## When it fails

A crash leaves no half-compaction: the Context is what the last Checkpoint lists.

```text
 step         1 cut   2 started   3 Recap   4 build   5 write    6 unload   7 merge
 a crash      nothing  an Event    nothing   nothing   all or     the Event  Segments
 here leaves           only                            none       is lost    unmerged
┌─────────────────┬──────────────────────────────────────────────────────────┐
│ Recap fails     │ the Segment is kept without a Recap (recap_error)        │
│ write refused   │ the Store keeps nothing of the batch; the Writer stops   │
│                 │ and the Run ends store_failure (see below)               │
│ a part fails,   │ the compaction is dropped (extension_failure); nothing   │
│ panics or breaks│ is written; the Run goes on                              │
│ a rule          │                                                          │
│ overflow        │ compact and send again, once per Turn; refused twice:    │
│ (twice)         │ context_overflow; still past the ceiling: limit_exceeded │
└─────────────────┴──────────────────────────────────────────────────────────┘
```

A compaction helps a Run but is not a step the Run needs, so a failure of a part, of the Recap or of the build is dropped and the Run goes on. A refused write is different, because the default `SegmentStore` only queues the batch: the Record is as it was, but the Writer fails on its first failed write like any other, and the Run ends `store_failure`.

The ceiling is a hard line and not a cost knob; the soft ceiling is the line for cost, and a team that wants a cap on what a Run spends writes its own `TurnStopper`. A ceiling below the window must stay above what a compaction cannot remove: the instruction and tool definitions, the kept tail, a Recap if any, and the largest Tool Result one Turn can hold. This is a rule of thumb and is not measured.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guidelines [a request only grows at its end](../DESIGNS.md#2-a-request-only-grows-at-its-end) and [the Context is a bounded view](../DESIGNS.md#3-the-context-is-a-bounded-view), [F5: Compaction](../FEATURES.md#f5-compaction), and decisions [032: Compaction closes a Segment](../plan/decisions/032-compaction-closes-a-segment-and-never-rewrites-one.md), [033: Code builds a Segment](../plan/decisions/033-code-builds-a-segment-and-the-model-writes-only-the-recap.md), [034: A Segment is written once](../plan/decisions/034-a-segment-is-written-once.md), [038: A limit guards a real failure](../plan/decisions/038-a-limit-guards-a-real-failure.md), [043: Moved content stays readable](../plan/decisions/043-compaction-moves-content-out-and-never-makes-it-unreadable.md), [046: Compaction as a frame with parts](../plan/decisions/046-compaction-is-a-fixed-frame-around-parts-a-user-can-replace.md), [064: Past the soft ceiling, compact when a Run ends](../plan/decisions/064-past-the-soft-ceiling-a-session-compacts-when-its-run-ends.md) and [065: The estimate sizes what the model reads](../plan/decisions/065-the-estimate-sizes-what-the-model-reads-and-the-provider-sizes-the-rest.md).
