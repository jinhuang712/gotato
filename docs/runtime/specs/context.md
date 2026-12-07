# Context

The model never reads the Transcript directly. On every Turn Gotato builds a Context, the model's view of the Session, and sends that. The aim is a request that only grows at its end, so the provider's prompt cache keeps hitting, and that the model can always reach what was left out, through a tool. The Context is built in the package `core`, from the Transcript, which in a service is a Record (`record.md`, `compaction.md`). This spec is a thread through those two layers of the [map](ARCHITECTURE.md).

## TL;DR
- A `ContextBuilder` turns the Transcript into the Context on every Turn; the default shows the whole committed history, and nothing is committed back.
- The request is laid out static first: system, tools, then Messages. A cache breakpoint sits at the end of each of the three, and a Notice or a new Message is only ever appended.
- Big Tool Results and old Segments leave the Context but not the Record: the model reads them back with `read_result` and `read_segment`.
- Every request is told part by part, grouped by what a compaction can do to it, and each part is the bytes the model reads of it over 4.

## One Turn builds one request

The Loop builds the request from the Transcript just before it calls the model, and may build it a second time.

```text
 1 commit queued Notices ─▶ Transcript
 2 read the Messages       ◀ Transcript
 3 ContextBuilder.Build         the Messages the model sees now
 4 Extensions                   may reshape those Messages
 5 assemble the request        system, tools, Messages, cache breakpoints
 6 TurnPreparer.PrepareTurn     may rewrite the Transcript
        │ changed ─────────────▶ back to step 2
        ▼ not changed
 7 context_built Event, then the request goes to the Model
```

The Context is a fresh value every Turn and never a thing that is edited: the builder picks the Messages, the Extensions may reshape them, and neither result is written back. Step 6 is the one safe moment to rewrite the Transcript, which is how a compaction happens. If the provider refuses the request as too long, step 6 runs once more with that refusal.

## The request, top to bottom

The request is a stack with the most stable content on top and the newest on the bottom.

```text
┌────────────────────────────────────┐ ─ breakpoint 1: after the system part
│ instruction + context blocks       │
│ one fixed sentence about tags      │
├────────────────────────────────────┤ ─ breakpoint 2: after the tools
│ tools visible to the Agent,        │
│ sorted by ID                       │
├────────────────────────────────────┤
│ Segments (if any)                  │
│ Messages, oldest to newest         │
│ ...                                │
│ last Message                       │ ─ breakpoint 3: on the last Message
└────────────────────────────────────┘
   prefix hash = everything above, except the last Message
```

The provider's cache matches on a prefix, so what changes least goes first. Two Turns with the same prefix hash share a cacheable prefix, and the hash is in every `context_built` Event and in an inspection. The system part ends with the sentence about Gotato's tags in every request, before any tagged Message is there: a provider binds its cache to the system part, and some bind a reply's reasoning to it and refuse the reasoning under another, so a Session's first Notice or Segment must leave it as it was. Nothing that changes each Turn is added, not even the time: a fact the model needs now comes from a tool. The one time the model is told is the `time_away` Notice, which is appended once and kept as a Message.

## The cache key and the markers

Two things on the request help the provider find its cache: a key that names the conversation, and markers that say where a cached prefix ends.

The key rides on every request, so a provider that shards its cache serves one conversation from one place. In a service the host sets it to a hash of the Session ID, because an ID the caller chose may name a user or a tenant and the key leaves the service. A fork keeps its parent's key, so its first Turn reads the parent's cached prefix.

The markers are the three breakpoints of the stack above. On the Anthropic wire they become `cache_control` marks, and when the model takes back only the current Round's reasoning the bridge adds one more where the current Round starts, which keeps the prefix before it readable from the cache. The other wires cache by prefix and the key, with no marks.

## What a Message looks like on the wire

Before it is sent, each Message is cut down to what a provider needs, and its text is made safe.

```text
 Transcript Message                     what the model gets
 ┌────────────────────────┐            ┌────────────────────────┐
 │ id, usage, stop reason │  ───────▶  │ role, parts,           │  runtime fields dropped
 │ role, parts, calls     │            │ calls, results         │
 ├────────────────────────┤            ├────────────────────────┤
 │ text with "<system>"   │  ───────▶  │ text with "&lt;system>"│  look-alike tags escaped
 ├────────────────────────┤            ├────────────────────────┤
 │ a reply cut off        │  ───────▶  │ its text, when the     │
 │ mid-stream             │            │ notice of its cut      │
 │                        │            │ follows; else left out │
 └────────────────────────┘            └────────────────────────┘
```

Runtime fields would differ between Instances, so they never reach the prompt bytes. A Cut-off reply is sent as far as it got when a `reply_cut_off` Notice follows it in the Transcript, so the model never reads half a reply with nothing that says why it is half. One with no such Notice is left out: its stream was sent again and the reply after it is the answer, or a Record kept it before Gotato told a cut. Four tag names belong to Gotato: `system`, `segment`, `tool_calls` and `recap`. A Notice's tag is `system`, a colon and its kind, so the one name covers every kind. If a user, a tool or the model itself writes one of them, it is escaped, so nobody can speak as the system.

## A Notice joins at the end

A Notice is a Message of its own kind. It waits in a queue, and goes in right before the next model call.

```text
 Round 1:  user ▶ assistant ▶ tool result │ queue: [Notice] ◀ service calls Notice(...)
                                          │
 next Turn:  ... tool result ▶ <system:time_away>...</system:time_away> ▶ model call
                               └─ appended at the end, never in the middle
```

A Notice is stored once, as a Message, so every Instance that builds the Context writes the same bytes. The model reads it in a tag named for its kind, and the word "notice" stays in the Record and the Events. It never starts a Round, which keeps the model's reasoning in flight, and it never starts or extends a Run. Gotato sends three of its own: `continue` after a reply hit the output limit, `time_away` after a long pause, and `reply_cut_off` after a reply that was cut, which alone does not wait in the queue and goes in right after the reply. A service names its own kinds, each of letters, digits, `_` and `-`, since a kind names its tag. A Notice from the service survives its writer: the host writes it to the Record as queued, and the next Run on any Instance commits it.

`time_away` follows four rules, so every Instance writes the same one:

- It follows only a message that starts a Run, never a Continue.
- The idle time is read from the Record: from the end of the last Run to now, so a Session evicted or loaded elsewhere gets it the same.
- A Session that never finished a Run gets none.
- Its text says the time away in the largest whole unit that fits, and the time now, in the compaction's time zone.

## A big result stays out

A Tool Result over one page is written to the Record first, and the request keeps only its start: a preview and a ref, in a Message written once, so the bytes already sent never change. The model reads the rest a page at a time with `read_result`. How a result is spilled is in `tools.md`.

## The request by part

Every Turn's `context_built` and every inspection tell the request part by part, so a run reads as a curve of each part. A part gathers the pieces of one kind and one name, in the order the request first holds them, and its kind says what a compaction can do to it.

```text
fixed       instruction    its own text, then each tagged block, named by its tag
            tools          a Tool by its ID, a ToolSet's Tools under its name
mergeable   segment        a Segment by its number: header, kept messages, call lines, Recap
closable    user, notice, reply, reasoning
            tool_call      the arguments, by Tool
            tool_result    the output, by Tool
```

A piece is sized by the bytes the model reads of it, once: the text, a Tool call's ID, Tool and arguments, a Tool Result's output, and nothing for a signature or the JSON around a Message. A part is those bytes over 4. An image is sized by its pixels instead, as a model reads it: width times height over 750 tokens, or 1,600 tokens when its size cannot be read. Each tokenizer packs bytes at its own rate, so the parts tell how the request divides, and the provider's count of the same request tells its size ([065: The estimate sizes what the model reads](../plan/decisions/065-the-estimate-sizes-what-the-model-reads-and-the-provider-sizes-the-rest.md)). The Record gives every Message of a Segment an ID that names it, so a message the Segment kept word for word counts with its Segment. An application that wants its pieces of the instruction told apart hands them over as tagged Context blocks, as the harness does with its rule files and its skill list.

## Your own builder, and an inspection

A team that wants retrieval, a window or any other choice of what the model sees writes its own `ContextBuilder` and sets it on the Agent. It writes nothing back, so it cannot lose history, and the next Turn builds again from the same Record.

An inspection builds the request the next Turn would send, through steps 1 to 5 above, and returns it without calling the model. It runs the extensions and tool sources, which must therefore have no side effects, and it cannot know a tool the model will load later in that Run. During a Run it is refused as `busy`, since the Transcript is changing under it.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guidelines [a request only grows at its end](../DESIGNS.md#2-a-request-only-grows-at-its-end) and [the Context is a bounded view](../DESIGNS.md#3-the-context-is-a-bounded-view), [F4: Context](../FEATURES.md#f4-context) and [F6.7: Large results](../FEATURES.md#f67-large-results), and decisions [065: The estimate sizes what the model reads](../plan/decisions/065-the-estimate-sizes-what-the-model-reads-and-the-provider-sizes-the-rest.md), [006: The request is laid out for the cache](../plan/decisions/006-the-request-is-laid-out-for-the-cache-and-a-change-is-appended.md), [007: The Context is a built value](../plan/decisions/007-the-context-is-a-value-built-every-turn-and-a-team-can-replace-it.md), [029: Reasoning for the current Round](../plan/decisions/029-reasoning-goes-back-for-the-current-round.md), [031: Notices](../plan/decisions/031-a-notice-is-a-message-of-its-own-kind.md), [034: A Segment is written once](../plan/decisions/034-a-segment-is-written-once.md), [040: Large results are spilled](../plan/decisions/040-a-large-tool-result-is-spilled-and-read-in-pages.md) and [046: Compaction as a frame with parts](../plan/decisions/046-compaction-is-a-fixed-frame-around-parts-a-user-can-replace.md).
