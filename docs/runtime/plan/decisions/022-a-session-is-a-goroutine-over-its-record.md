# 022. A Session is a goroutine over its Record, cheap to drop and rebuild

Decided: 2026-10-16

## The problem
The store is the truth ([002](002-the-store-is-the-truth-and-memory-is-a-cache.md)), so a live Session is a view of its Record. For one instance to hold many Sessions, most of them idle, a live Session must cost little to build and to lose.

## The choice
A Session's identity is its Record's ID, and a live Session is a goroutine that holds only what is cheap to rebuild: model clients and connections belong to the instance. A load starts from the last Checkpoint, and the Context depends only on the Record and the Agent, so every instance builds the same Context. An idle Session leaves memory at its TTL, and a Fork writes a new Record and activates nothing.

## Not chosen
- A process, a subprocess or a sandbox for each Session: one instance could then hold few Sessions.
- A Session that opens its own subprocesses or holds long-lived connections: anything expensive in a Session makes dropping it expensive.
- A pool of prepared Sessions: building one is cheap enough that a pool would only add state to keep right.
- A Session that stays in memory until someone destroys it: memory is a cache, so an idle Session gives it back.
- Replaying the whole history on a load: a long Session would grow expensive to rebuild.
- Copying a live Session in memory to make a Fork: the copy would live on one instance.

## Consequences
Dropping a Session loses nothing already written, and any instance rebuilds it at the cost of the part since its last Checkpoint. How a warm copy is kept is in [036](036-a-warm-copy-is-a-cache-not-a-lock.md).
