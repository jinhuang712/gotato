# 018. Events are typed values, written before they are sent, and no subscriber slows a Session

Decided: 2026-10-16

## The problem
Callers watch Runs: a UI, a bot, a service's telemetry. Clients leave and come back, instances go away and subscribers are slow, so an Event's number has to mean the same Event on every instance, and watching must never slow the Run.

## The choice
- **Each kind of Event is a type of its own**, named for what happened in the glossary's words: a change of state is a past participle (`run_started`), a delta is `…_delta`.
- **A stored Event is written before it is sent**, so a client never holds an Event the Record lacks; a delta is sent at once, marked with the number of the Event it follows.
- **A stream resumes from a position**: an Event's number is its Entry's position, so a client reconnects to any instance with the last number and the Record's epoch.
- **A Session never waits for a subscriber**: it puts each Event in the subscribers' queues and moves on, and a slow subscriber catches up from the Record.

## Not chosen
- One Event type with a map of fields: nothing the compiler checks.
- Sending an Event first and writing it with the next step: a resumed stream could show one number with two meanings.
- A stream that must reconnect to the same instance, or start over: an instance can go away at any time.
- Observers that the Session's goroutine calls and waits for: one slow client or exporter would slow every step.
- Counters inside Gotato, or a metrics endpoint of its own: a team computes the same numbers from Events and `Usage` in its own telemetry.

## Consequences
A stream continues on any instance with no gaps or duplicates, and a slow client slows only itself. An Event waits for the write of its step, and a number is only meaningful within one Record epoch ([030](030-every-entry-is-an-event.md)).
