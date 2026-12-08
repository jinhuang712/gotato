# Session

A conversation with an agent has to survive a crash, a deploy and a week of silence, and it has to accept a new message while a Run is still going. An Agent says how to run, a Session is the conversation that runs it, and a Run is one request to that Session, written to the Session's Record as it happens. This is the spec of the `core` layer of the [map](ARCHITECTURE.md): the live Session and its Loop. The host that builds one for each Run is in `host.md`, and the definitions it builds from in `profile.md`. A default limit is a constant of `core/limits.go`, and its doc comment is its home.

## TL;DR
- An Agent is a definition and holds nothing; a Session is one conversation, and its Record in the Store is the truth. The live Session is a goroutine built over that Record for each Run.
- A Run is made of Turns, and a Turn of Steps that are each written before the next one starts. Every Run ends exactly once, in one of five ways.
- Steer, FollowUp and Interrupt reach a Run in flight, each at its own point. What is only queued in memory is lost if the Instance dies; what is written is not.
- Each value has one owner and one typed way in. Any other way in is refused with `invalid_argument` before anything is written.

## Who holds what

The Agent is on top and holds nothing; the Record at the bottom holds everything that must last.

```text
 Agent            model, instruction, tools, Effect cap, Sampling, limits   (a definition, shared)
   │ runs, many times
   ▼
 Session          one conversation, named by its ID = its Record's ID
   │ built over, for each Run
   ▼
 live Session     a goroutine: its parts and its Loop (Status, queues)   (in memory, cheap to drop)
   │ writes every Step through a Writer
   ▼
 Record           append-only log of Entries                      (in the Store: the truth)
```

The Agent is shared by many Sessions, so it can hold no conversation. The live Session can be dropped at any time, because the Record holds everything it needs, and its ID is the Record's ID, so whichever Instance builds it, it is the same Session.

## A Session is built from parts

The live Session is one package and one goroutine, built from parts that each do one job ([decision 048: Parts with one job](../plan/decisions/048-the-runner-and-the-session-are-built-from-parts-and-host-plumbing-is-internal.md)).

```text
 Session
   def      what the Agent gave: Model, instruction, extensions, limits, Sampling, cache key     no lock
   life     commands, the token that admits one Run, status, close                              no lock
   run      the Run in flight: ID and Turn, ending, how to stop it, the interrupt cancel,       run.mu
            the count of abort writes (a sync.WaitGroup)
   events   the Journal, what is staged, the numbers, the Feed                                  events.mu
   history  the Transcript and its encoded size; a result too large for a Message is replaced   no lock
            by one that says why
   tools    the registry of installed and loaded Tools                                         tools.mu
   queue    the messages that wait for a Run (Steer, FollowUp, Interrupt, notice)               its own lock
   host     what the host set: the Run-start call, the hand-off of leftovers, the request ID    no lock
```

The locks are taken in one order: events, then run, then queue. The tools lock is taken with none of them held, and no call into the host is made under any lock.

## Who may set what

A value that a layer owns is set only through that layer. The table is the whole rule: the owner, the one typed way in, and what any other way gets.

| Value | Owner | The one way in | Any other way |
|---|---|---|---|
| instruction, model, tools, Effect cap, Sampling, Extensions, ceiling | the Agent | the fields of `profile.AgentProfile` | there is none: another instruction or ceiling is another Agent |
| the AgentProfile a Session runs | the Runner | `RunRequest.Agent`, `CreateSessionRequest.Agent` | a `gotato.agent` key in metadata: `ErrReservedKey` |
| the TaskSpec a Session was opened for | the Runner | the `Task` and `TaskSpec` fields of the two requests | a `gotato.task_spec` key: `ErrReservedKey` |
| a tool switched off for a Session | the Runner | `Runner.SetToolActive` | a `gotato.tool.<id>` key: `ErrReservedKey` |
| the prompt cache key | the Runner | `Runner.Fork` | a `gotato.cache_key` key: `ErrReservedKey` |
| a single-valued option of a live Session | `core.Session` | one `With…` option | the option given twice: `NewSession` fails, naming it |
| what a Transcript stores | the Transcript | `Transcript.Capabilities()` | a wrapper that hides the Journal while it says `Durable`: `NewSession` fails |
| the stored Record | the Runner and its Writer | `CreateSession`, `Run`, `Fork`, which answer values | a value returned has no `Set` |

Every metadata key that starts with `gotato.` is the Runner's, and every way in from a caller refuses it. So a remote caller cannot replace an instruction, move a ceiling or switch an Agent through metadata, and the application's own keys are free.

## Where the Agent comes from

In code the Agent is a `profile.AgentProfile`, and a job that runs again is a `profile.TaskSpec` that only narrows one. The Runner looks the profile up by name each time it builds a live Session, so a replaced definition reaches the Sessions built after it and never a Run in flight. The core itself needs none of this: a program that calls `core.NewSession` gives the same parts as options.

## Run, Turn and Round

A Run is one request; a Turn is one model call and its Tool calls; a Round is one user Message and all that follows it.

```text
Messages  user         reply+call   Tool Result  reply        Steer        reply        user         reply
Turns                  ├─────────Turn 1─────────┤├───Turn 2──┤             ├───Turn 3──┤             ├───Turn 1──┤
Rounds    ├─────────────────────Round 1──────────────────────┤├────────Round 2─────────┤├────────Round 3─────────┤
Runs      ├───────────────────────────────────Run A────────────────────────────────────┤├─────────Run B──────────┤
```

A Steer is a user Message, so it starts a new Round inside the same Run. A Round matters to the model's view: a Model whose Facts say `RoundReasoning` is sent only the current Round's reasoning. The Run is the unit a caller waits for and the Record counts.

## One Turn, written Step by Step

Each arrow to the Store is a Step, and a Step is written before the next one begins.

```text
 Loop                                   Store              Model         Tool
  │ 1 build the Context from the Record    │                  │             │
  │ 2 context_built, reply_started ─ write ▶│  ◀ before the call              │
  │ 3 ─────────────── request ─────────────────────────────▶ │             │
  │   ◀── reply streams (parts kept) ─────────────────────── │             │
  │ 4 reply_ended ─────────────── write ───▶│                  │             │
  │ 5 tool_started, per group ─── write ───▶│                  │             │
  │ 6 ─────────── run the group ─────────────────────────────────────────▶ │
  │ 7 each Tool Result, in order ─ write ──▶│                  │             │
```

The model call is written before it is made, so a Writer that has lost its Claim stops at step 2, before it spends a model call. Results commit in the order the model asked for them, even when the Tools ran in parallel. A crash loses at most the Step in flight: a Tool call that started has an unknown outcome, a reply cut off mid-stream is kept as a Cut-off reply with a notice that it was cut, and the next Instance ends the Run as `failed` with the cause `interrupted`.

## How a Run ends

After every Turn the Loop decides whether to go on; the Run ends in one of five ways, and each writes exactly one `run_ended`.

```text
 Turn ends ─▶ TurnStopper says stop? ─ yes ─▶ completed (stopped by an extension)
                  │ no
                  ▼
        reply asked for Tools? ─ yes ─▶ next Turn (a waiting Steer goes in first)
                  │ no
                  ▼
        Steer or FollowUp waiting? ─ yes ─▶ next Turn, same Run
                  │ no
                  ▼
        cut at the output limit, no Tool call, and `MaxTruncatedContinuations` left?
                  │ yes ─▶ a `continue` notice, next Turn, same Run
                  │ no
                  ▼
        completed (the model's final reply)

 at any point:  Abort or ctx canceled ─▶ canceled         ctx deadline ─▶ deadline_exceeded
                a failure, or the compaction ceiling ─▶ failed (the cause says which)
```

The core counts no Turns and no Tool calls; a team that wants a cap writes a `TurnStopper`. `context.Context` is the only way to stop a Run, so an Abort reaches the model call, the Tool and the Store call together. A canceled Run still writes what it had committed, and a Run whose last write fails is `failed` with `store_failure`, never `completed`.

## Limits

Each limit guards one failure that a real Session can hit, and a team sets them on the Agent ([decision 038: A limit guards a real failure](../plan/decisions/038-a-limit-guards-a-real-failure.md)). A zero field means its default.

```text
 what could go wrong                      the limit that stops it
 a load reads a history too big to hold   MaxMessages, MaxTranscriptBytes
 one reply fills memory while it streams  MaxMessageBytes
 messages pile up faster than Turns end   MaxSteerMessages, MaxFollowUpMessages, MaxNotices
 tools run together that never should     MaxParallelTools
 one call hangs and holds the Run         ModelCallDeadline, ToolCallDeadline
 a tool floods its progress               a fixed cap on the bytes and the reports of one call
```

A limit that is passed fails the one thing it guards, with `limit_exceeded` or `deadline_exceeded`: the load, the reply, the message or the call. A deadline ends one call and the Run goes on, and progress past its caps is dropped. A Tool call whose context ended, by its deadline or with the Run, has half a second to hand back what it has, so a Tool that ignores its context holds a canceled Run no longer than that, however many run together. `MaxTruncatedContinuations` is not a guard but a choice, and it is off by default.

## When your code panics

The Session calls code it does not own: the model, the Transcript and its Journal, every tool, tool set and tool source, every extension, and the host's own calls. Each call goes through one guard that turns a panic into an error, and a test fails when a call into host code is not guarded. The table shows what the error costs.

| What panicked | What fails | Code |
|---|---|---|
| a tool's run | that call; the model reads a failed result, and the Run goes on | `tool_execution_failure` |
| a tool set or a tool source | that source: a tool set is skipped for this Run, a tool source keeps its last tools | `tool_resolution_failure`, stored as a warning |
| an extension | the Run, unless the extension is advisory | `extension_failure` |
| the model, the Transcript, the Journal, the host's call at the start of a Run, the tool filter | the Run | the code of the call, or `internal_invariant` |

The error's message is fixed text, because it reaches clients; what the code panicked with, and the stack, are on the error's cause.

## Steer, FollowUp and Interrupt

Three ways to reach a Run in flight; they differ in where the Message lands.

```text
 time ─▶   [ model call ][ Tool ][ model call ][ Tool ][ model call: final answer ]
                │           │          │          │               │
 Interrupt ─────┘ cuts the call, keeps the text as a Cut-off reply with its notice; next Turn starts
 Steer      ────────────── lands at the next Turn boundary (┴), never cuts work in flight
 FollowUp   ─────────────────────────────────────────── waits for where the Run would settle
                                                         │
 too late (after the last boundary) ─▶ kept for a following Run, or dropped (see below)
```

Each message is written as queued before it can be committed, so the Record never shows a commit with no queueing. A message the Run took and could not commit goes back to its queue, in its place. A message ends in one of three ways, each with its Event: committed, refused before it was queued, or dropped after it was queued, and every drop names why:

| Why | When |
|---|---|
| `queue_full` | the queue was at its bound, so the message was refused and never queued |
| `commit_failed` | the Run took it, and its commit failed |
| `session_closed` | the live Session closed with it still queued |
| `run_ended` | its Run was stopped or past its deadline, so no following Run starts |
| `draining` | the instance drains, so no following Run starts here |
| `writer_failed` | the Writer failed, so nothing more can be written |
| `writer_gone` | its Writer died, and the Instance that took the Session over says so |
| `forked` | it waited at the point a clone was made from, and the clone starts without it |
| `withdrawn` | the caller took it back while it waited; an Interrupt cannot be, since the Run whose model call it cut goes on only while it waits |

## Extensions at fixed stages

The Loop is one loop, and an extension adds behavior at one of six fixed stages instead of forking it ([decision 009: One Loop](../plan/decisions/009-one-loop-extended-at-fixed-stages.md)).

```text
 Turn ─▶ TurnPreparer ─▶ build the request ─▶ ContextTransformer ─▶ MessageConverter ─▶ model call
           may rewrite                          may change the        converts Messages
           the Transcript                       built request         for the model
                                                                                  │
 ◀─ TurnStopper ◀── commit ◀── PostToolUse ◀── run the tool ◀── PreToolUse ◀──────┘
    may stop the Run              sees the result                 may refuse the call
```

Every stage runs on the Run's goroutine, and there is no observer stage: a reader of the Session subscribes to its Events. An error from a stage ends the Run, unless the extension says it is advisory, and then its failure is stored as `extension_failed`. An extension whose `Advisory` method panics counts as blocking, and `WithExtension` refuses a method named like a hook with the wrong signature, so a failure or a typo never switches a safety check off.

## What a Session holds, and what a crash loses

The Record keeps the facts; the live Session keeps only what is cheap to rebuild.

```text
 in the Record (survives)             in memory only (lost with the Instance)
 ┌─────────────────────────────┐      ┌──────────────────────────────────┐
 │ Messages, Tool calls started│      │ Status: created idle busy        │
 │ Runs, usage, every Event    │      │         closing closed           │
 │ loaded Tools, metadata      │      │ Steer / FollowUp / Notice queues │
 │ Claims, Checkpoints         │      │ Subscriptions and their Feed     │
 └─────────────────────────────┘      └──────────────────────────────────┘
        a crash:   a Step in flight is lost;  a queued message is lost
        (its message_queued stays in the Record with no closing Event)
```

The Session takes one Run at a time: a second Prompt gets `busy` at once. `Close` lets the Run in flight finish and drops what is still queued, each with a `message_dropped`. When a Run settles with messages still queued, the Runner starts a following Run with them on the same Instance, unless the Run was stopped, the Instance is draining, or the Writer failed. A Run that failed settles in this sense, and the first message of a following Run keeps the source it was queued under.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guidelines [the store is the only truth](../DESIGNS.md#1-the-store-is-the-only-truth), [a failure stays local](../DESIGNS.md#4-a-failure-stays-local), [a Session can be stopped and seen](../DESIGNS.md#9-a-session-can-be-stopped-and-seen) and [each layer does one job, and each default can be replaced](../DESIGNS.md#10-each-layer-does-one-job-and-each-default-can-be-replaced), [F1: Runs](../FEATURES.md#f1-runs), [F2: Sessions](../FEATURES.md#f2-sessions) and [F11: Extensions](../FEATURES.md#f11-extensions), and decisions [004: Agent and Session](../plan/decisions/004-an-agent-is-a-definition-and-a-session-is-the-live-unit.md), [016: Session and Record types](../plan/decisions/016-gotato-session-is-the-live-unit-and-session-record-is-what-the-store-keeps.md), [021: Messages reach the writer](../plan/decisions/021-messages-reach-the-writer-and-take-effect-in-its-process.md), [022: A Session is a goroutine](../plan/decisions/022-a-session-is-a-goroutine-over-its-record.md), [028: Facts and a log](../plan/decisions/028-every-step-is-written-as-facts-and-a-log.md), [038: A limit guards a real failure](../plan/decisions/038-a-limit-guards-a-real-failure.md), [047: A value set only through its layer, any other way refused](../plan/decisions/047-a-value-a-layer-owns-is-set-only-through-that-layer.md) and [048: Parts with one job](../plan/decisions/048-the-runner-and-the-session-are-built-from-parts-and-host-plumbing-is-internal.md).
