# Events

A Run does many things, and a caller wants to watch them: a UI that shows the reply, a bot that waits for the answer, a service that measures itself. Gotato reports every Step as an Event, one Go type for each kind. A stored Event is also an Entry of the Record, so a client that leaves and comes back can read exactly what it missed. This spec follows one thread through the layers of the [map](ARCHITECTURE.md): the core makes and sends Events, the Writer in `store` writes them, the host adds the Instance's own, and the HTTP adapter streams them.

## TL;DR
- Every Event embeds a Header, and lives in one of three places: stored in the Record, sent only (a delta), or on the Instance.
- A stored Event is written before it is sent, and its number is its Entry's position, so every Instance reads the same number.
- A Session never waits for a subscriber. A subscriber that falls behind catches up from the Record by number, and a client resumes the same way after a lost connection.

## One stream, sealed by a Header

An Event is any type that embeds a Header, and its kind decides where it lives.

```text
 core.Event      sealed: a type is an Event by embedding Header and stating its Kind and Class
 Header            time   session_id   number   run_id   turn

 stored    run_started  reply_ended  tool_started ...   number = its Entry's position   ─▶ the Record
 delta     text_delta  tool_call_opened  tool_progress   number = the stored Event it follows ─▶ sent, never stored
 instance  run_rejected  session_fenced  session_saved   no number                       ─▶ this Instance's subscribers
```

Sealing means a caller switches on the type and reads checked fields, and no outside type can pose as an Event. In JSON an Event is one flat object whose `kind` names its type, and a kind a later version adds comes back as an `UnknownEvent`, so an old consumer keeps running. A delta is not stored because what it carried ends up whole in a Message.

## An Event states its own class

An Event type says where it lives with its own `Class()`, beside `Kind()`, and no table of the core holds the answer ([decision 048: Parts with one job](../plan/decisions/048-the-runner-and-the-session-are-built-from-parts-and-host-plumbing-is-internal.md)). So an Event of the service, or of a host's own, is the same kind of thing as an Event of the core.

```text
 core.MarshalEvent(e)      any Event ─▶ {"kind": e.Kind(), ...its fields}      one flat object, kind first
 core.UnmarshalEvent(raw)  a kind the core defines ─▶ its type
                             any other kind (the service's, a host's, a later version's) ─▶ UnknownEvent
 UnknownEvent                keeps the JSON; MarshalEvent writes the same bytes back; its class is empty
```

The core defines the Events a Session makes. The Events only a Runner publishes are types of `host` with the same kinds and fields, so a client of the HTTP API sees no difference. `core.UnmarshalEvent` reads them as an `UnknownEvent`, because Gotato ships no Go client that needs more ([decision 026: No machine, client or catalog](../plan/decisions/026-gotato-ships-no-machine-no-client-and-no-tool-catalog.md)).

## An Event's Run is stamped when it is numbered

The writer that numbers Events holds the span of the Run: it opens when `run_started` is written and closes when `run_ended` is. An Event that another goroutine writes, such as a queued message or an Abort, is stamped with the open Run and its Turn at that moment, so every Event with a `run_id` lies between that Run's `run_started` and `run_ended`.

## What a Turn's Context is made of

`context_built` carries, next to its prefix hash and sizes, the request part by part, each with an estimate in tokens, as [context.md](context.md#the-request-by-part) lays them out. A part is an estimate, and the provider's count of the same request, in the `turn_ended` that follows, is its size.

## What a reply's text is

A `text_delta` and a `reasoning_delta` carry the phase the provider gave them, commentary or answer. A provider that gives none leaves a reader two facts: a `tool_call_opened` says the text before it was commentary, and a `reply_ended` with no Tool call says it was the answer. A `reply_part_kept` holds text of one phase, so a client that comes back in the middle of a reply knows the same. The core adds no guess of its own.

## Written, then sent

A stored Event reaches a subscriber only after the Journal has written it.

```text
 Session            Journal (Writer)          Store        Feed ─▶ Subscribers
   │ stage the Step's Events
   │ Write(events) ───▶ │ number them 42, 43, 44
   │                    │ Append(after=41) ─▶ │
   │                    │ ◀────── ok ──────── │
   │                    │ Publish(42, 43, 44) ────────────▶ queued
   │ ◀─ numbered Events │
   │ text_delta ──────────────────────────────────────▶ queued at once, not written
   │            if Write fails: the Run fails, nothing of the Step is sent
```

A client never holds an Event the Record lacks, so a resumed stream never shows one number with two meanings. A crash between the write and the send loses nothing: the Event is in the Record, and a reader finds it by its number. A stored Event reaches the Feed from one place, the Writer that wrote it, so a Session's stored Events have one sender, in the order of their numbers ([056: A stored Event is sent by the Writer that wrote it](../plan/decisions/056-a-stored-event-is-sent-by-the-writer-that-wrote-it.md)). A Session with no Journal, in library use, numbers its Events in memory and sends them itself.

## Order and numbering

A stored Event's number is its position in the Record, and a delta carries the number of the stored Event before it.

```text
 time ─▶
 stored    #20 reply_started ───────────────────────── #21 reply_ended    #22 tool_started
 deltas               text_delta(20)  text_delta(20)  text_delta(20)
 SSE id:       20                                          21                 22      (a delta has none)
```

The number counts the whole Record, not one Run, so two Instances give the same Event the same number. A client resumes from the last `id`, and the deltas before it are not sent again. A number means the same Event only within one Record epoch, so the number goes with the epoch (`store.md`).

## Feed and Subscription

A Feed fans each Event out to Subscriptions, and publishing never blocks.

```text
 Writer (stored)  ┐
 Session (deltas) ┴──▶ Session's Feed ──▶ Run's stream        one Run, first to last Event
                            │          └──▶ Session's stream    across Runs, from any number
                            └── mirror ──▶ Instance's Feed ──▶ Instance's stream
 Instance Events ───────────────────────────▶ Instance's Feed    every saved Session, plus these
                      each Subscription has its own queue and one goroutine, in order
```

Publishing puts the Event in each queue and moves on, so one slow reader slows only itself. An Instance's stream mixes many Sessions, so it has no single number and cannot be read again: a subscriber that falls behind is told how many Events it skipped in an `events_skipped` Event, and reads what it missed from the Record. The calls that publish to a Feed belong to the host, and the core hands them over through `internal/hostlink`, not through its API.

## A subscriber that falls behind

Only deltas may be dropped; a stored Event is read again from the Record by number.

```text
          the queue is full and holds no delta to drop,
          or a number was skipped (an Event this Feed was not given)
 ┌──────┐ ──────────────────────────────────────▶ ┌─────────────────┐
 │ live │                                         │ catching up:    │ reads the EventSource
 └──────┘ ◀────────────────────────────────────── │ deltas skipped  │ in batches, in order
          read up to the last number published    └────────┬────────┘
                                                           │ the source cannot give them back
                                                           ▼
                                        ended: ErrEventsLost (code cannot_resume)
```

A full queue drops its oldest queued delta first. A stored Event that finds no room sends the subscriber out of live mode: it reads by number from the Record, then rejoins when it has read as far as the Feed has published. The same path covers a gap: a number that jumps means another Instance wrote the Session. A store that is slow to show its last write is given a moment, and then the subscriber ends.

## Resuming from a number

A client that lost its connection resumes on any instance with the last number and the epoch it saw, and gets everything after, with no gap and no repeat. The instance does not need to be the writer. A stream follows one epoch and ends if the Record is deleted or created again, so it is never handed another Record's Events. Deltas are not replayed: the stored reply holds the whole text. How the HTTP API carries this is in `http.md`.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guidelines [the store is the only truth](../DESIGNS.md#1-the-store-is-the-only-truth) and [a Session can be stopped and seen](../DESIGNS.md#9-a-session-can-be-stopped-and-seen), [F10: Events](../FEATURES.md#f10-events), and decisions [018: Typed Events, written before sent](../plan/decisions/018-events-are-typed-written-before-sent-and-never-awaited.md), [028: Facts and a log](../plan/decisions/028-every-step-is-written-as-facts-and-a-log.md), [030: Every Entry is an Event](../plan/decisions/030-every-entry-is-an-event.md), [026: No machine, client or catalog](../plan/decisions/026-gotato-ships-no-machine-no-client-and-no-tool-catalog.md) and [048: Parts with one job](../plan/decisions/048-the-runner-and-the-session-are-built-from-parts-and-host-plumbing-is-internal.md).
