# Host

A service runs as many Instances behind a Load balancer, and any of them may get any request. Two of them must never write the same Session at once, an Instance may die in the middle of a Run, and a deploy should lose no work. Gotato solves this with the Store alone: no Instance holds anything the others cannot read. This is the spec of the `host` layer of the [map](ARCHITECTURE.md): the Runner that claims Sessions, keeps the Instance's row, holds warm copies and drains. The conditional write it relies on is in `store.md`, and the live Session it builds for each Run is in `session.md`. The default of every setting of the host is listed for operators in [RUNBOOK.md](../RUNBOOK.md).

## TL;DR
- The Store is the only place Instances meet. A Claim, written into the Record at a free position, makes one Instance the Writer, and the Store refuses any later write from another.
- Each Instance keeps one Liveness row, timed by the Store's clock. When it expires, every Claim of that Instance ends at once, so a crashed Instance's Sessions can be taken over.
- A Warm Session is a cache and holds no Claim. A message that misses the Writer gets `not_writer` with the Writer's address, and a Drain finishes work before an Instance leaves.

## One Store, no Instance talks to another

Every Instance reads and writes the same Store; none connects to another.

```text
                    Load balancer  (hash of the session-id)
              ┌──────────┼──────────┐
              ▼          ▼          ▼
         Instance A  Instance B  Instance C     no arrows between them
              └──────────┼──────────┘
                         ▼
         Store   Records (append-only logs)  +  Liveness rows (one per Instance)
```

The hash is routing and not correctness: if it misses, or an Instance leaves, the request lands elsewhere and still works. The Store's conditional writes are the only coordination, and Gotato spreads no load. The load balancer the team already runs needs three things, and nothing else:

- a consistent hash on the `session-id` header, so the requests of a Session reach its writer;
- one retry on another instance after a refusal marked both not run and retryable;
- readiness from `/readyz`, which answers 503 while the instance drains or its row has lapsed.

## A Claim makes one Writer

A Claim is an Entry in the Record, written at the position after the head its Instance read.

```text
position   41          ...    47          48                49
Record     Claim(A,1)  ...    reply       Claim(B,2)        message
                                ▲            ▲
           A wrote at 47 ──────┘            └ B read head 47 and wrote its Claim at 48

           A, paused, wakes up:  Append(after 47)  ──▶  position 48 is taken  ──▶  conflict, A stops
```

The Store accepts a write only to a free position, so one rule fences every append. A timeout could not do this, because a paused process wakes up believing it still owns the Record. If two Instances open one Session at the same moment, only one Claim lands, and the other gets a conflict and looks again. A Claim blocks others only while the Record is busy, and a release (`session_released`) frees it.

## An Instance comes and goes

An Instance proves it is alive with one row, however many Sessions it holds.

```text
Instance A   ·──·──·──·──·──·──·──·─┐   a beat every TTL/3 renews the row to "now + TTL"
                                    │   by the Store's clock
                                    ├─ Drain: row marked draining, no new Run, no takeover;
                                    │         Runs finish, save, release (at the deadline: stopped first)
                                    └─ Close: row removed ─▶ A's Claims end at once

Instance B   ·──·──·──✕                 crash or pause
                       │ B's own guard: refuse writes once the last beat is too old
                       └ row expires ─▶ every Claim of B is dead at once ─▶ others may take over
```

One write per Instance per beat, and one expiry ends every Claim, so the cost does not grow with the Sessions. Before each write the Writer checks that its last renewal is recent enough, so a paused Instance stops itself first. A row that has expired never comes back: the Instance registers a new name, its old Writers are refused for good, and its warm copies are dropped. While its row is in doubt the Instance refuses to claim and `/readyz` answers 503, and it heals by itself when the Store answers again. An Instance paused longer than its row lives may still send one model request when it wakes, but its result can never be written.

## Taking a Session over

Who may claim a Session depends on whether its last Writer is still using it.

```text
 request for Session S lands on B
   │ B draining? ─ yes ─▶ draining (Not run, Retryable)
   ▼
 read S: last Claim, and is it busy?
   ├─ not busy (released) ─────────▶ claim at once            (why: idle)
   ├─ busy, holder's row alive ────▶ wait, look again, backoff up to a bound
   │                                   ├─ released meanwhile ─▶ claim        (why: waited)
   │                                   └─ still busy ─────────▶ busy, retry_after_ms (Not run, Retryable)
   └─ busy, holder's row dead ─────▶ claim                    (why: writer_gone)
                                       the Run that never ended ends as failed, cause `interrupted`;
                                       queued messages are dropped; a half reply stays as a Cut-off reply, with a notice that it was cut
```

A live holder is waited for, even a draining one, because taking its Session would fence a Run that is about to be saved. A dead holder costs one expiry. What the dead Writer only had in memory, a queued message or the Step in flight, is gone, and its caller sends it again.

## A Warm Session is a cache

After a Run the Instance keeps the Record and its Writer in memory, with no Claim.

```text
 Run ends ─▶ release (busy = false) ─▶ warm copy: Record + Writer, no Claim, timers armed
                                         │ past a ceiling: compacted at once
                                         │ idle compaction before the cache expires or the TTL
                                         │ TTL ends, or the Instance is full ─▶ copy dropped
 next request, on this Instance:
   cancel any idle compaction (the request is served first)
   head check: does the Store hold Entries after my head?
     no  ─▶ resume: write a Claim again (same Epoch) ─▶ run on the copy, nothing loaded
     yes ─▶ another Instance wrote: drop the copy, load from the last Checkpoint
```

The copy holds no Claim, so another Instance can take the Session over at any time, and the head check finds out in one cheap read. Warm Sessions count toward the Instance's limit of active Sessions, and the longest-idle one is evicted first, so a Run is refused only when every live Session is running. A copy whose Writer failed is never kept.

## A Runner is built from parts

A Runner does seven jobs, and each is a part with its own lock and file, called in order ([decision 048: Parts with one job](../plan/decisions/048-the-runner-and-the-session-are-built-from-parts-and-host-plumbing-is-internal.md)).

```text
 Runner
   instance   the Liveness row: the name, the row, the guard, the drain mark     internal/heartbeat
   runs       the admitted Runs, their counts and the drain wait                 internal/runs
   warm       the idle copies, their timers, one eviction                        internal/warm
   locks      one Run per Session in this process
   feeds      the Instance's stream and the Feed of each Record in use
   streams    the Session streams open for clients
   releases   the Sessions whose release write failed, repaired on the heartbeat
   + the definitions, the store, one clock (internal/clock) and the test hooks
```

The lock order is runs, then warm. All service code reads the one clock, so a test advances a TTL, a renewal and a wait together and never sleeps.

Whether a Run may start is decided in a fixed order, and only the last step is a policy the service can replace:

```text
 Run ─▶ draining?             refuse (draining)                     the Instance is leaving
     ─▶ memory bound?         evict the longest-idle warm copy, or refuse (overloaded)
     ─▶ Admitter.Admit(ctx, Admission, Load) ─▶ release | refusal   the service's own policy
     ─▶ registered, counted; release is called once when the Run ends
```

The drain and the memory bound guard the Instance, so a policy cannot hold more Sessions than memory allows. With no `Admitter` set, every Run is admitted. The `Admission` names the Session, the AgentProfile and the TaskSpec, so a policy may treat a nightly job apart from a chat.

Every Instance of a service registers the same definitions and looks them up by name when it builds a Session, so a replaced profile reaches the Sessions built after it, on any Instance, and never a Run in flight.

## A message that misses the Writer

A message for a Run goes to the Writer; an Instance that is not the Writer says so and names it.

```text
 Client        Instance B (not the Writer)        Store             Instance A (Writer)
   │ Steer ───────▶ │ no Run of S here              │                      │
   │                │ ── read S ───────────────────▶│                      │
   │                │ ◀─ busy, Claim A, A alive, A's address               │
   │ ◀─ not_writer: Not run, Retryable, A's address (forwarding off)       │
   │                │ forwarding on, address allowed:                      │
   │                │ ── same request + Gotato-Forwarded ─────────────────▶│
   │ ◀──────────────────────────── A's answer, relayed ────────────────────│
```

`not_writer` is the answer for a Steer, a FollowUp, an Interrupt, a Notice, an Abort or a delete, because each takes effect in the Writer's own process. It says Not run, so the caller can send it again. Forwarding goes only to an address the team allows, never follows a redirect, and never forwards a request that was forwarded already. A new Run on a Session another Instance is running waits for the Writer up to a bound, then gets `busy` with `retry_after_ms`.

## Bounded writes

A write of the Writer has a bound of its own, so a Run's last write outlives a canceled caller, and a slow store fails the write as unknown instead of holding the Run.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guidelines [the store is the only truth](../DESIGNS.md#1-the-store-is-the-only-truth), [stay inside the boundary](../DESIGNS.md#6-stay-inside-the-boundary), [no instance is special](../DESIGNS.md#8-no-instance-is-special) and [a Session has one writer at a time](../DESIGNS.md#11-a-session-has-one-writer-at-a-time), [F9: Many instances](../FEATURES.md#f9-many-instances), and decisions [002: The store is the truth](../plan/decisions/002-the-store-is-the-truth-and-memory-is-a-cache.md), [019: One writer per Session](../plan/decisions/019-one-writer-per-session-claimed-in-the-store.md), [020: No Session bound to an Instance](../plan/decisions/020-no-session-is-bound-to-an-instance.md), [024: No infrastructure](../plan/decisions/024-gotato-builds-no-infrastructure.md), [027: Conditional writes and liveness](../plan/decisions/027-instances-coordinate-through-the-stores-conditional-writes.md), [036: A warm copy is a cache](../plan/decisions/036-a-warm-copy-is-a-cache-not-a-lock.md), [037: The answer names the writer](../plan/decisions/037-when-the-hash-missed-the-answer-names-the-writer.md) and [048: Parts with one job](../plan/decisions/048-the-runner-and-the-session-are-built-from-parts-and-host-plumbing-is-internal.md).
