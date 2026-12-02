# 054. Every Entry a rebuild reads is a fact

Decided: 2026-11-04

## The problem
A Run's start and end, the release of a Session, the queued messages and notices, and the parts of a streaming reply were log Entries, which a load leaves out, yet a rebuild needed them. So [049](049-the-store-contract-holds-only-what-every-store-must-do.md) made every store keep Gotato's state in the Header and return log Entries from a position, and the same state lived in the Entries and in the Header.

## The choice
A kind is a fact when a rebuild that missed it would build another Session, so `run_started`, `run_ended`, `session_released`, `message_queued`, `message_dropped`, `notice_queued` and `reply_part_kept` become facts. A Checkpoint carries the totals before it, the Header keeps `Epoch` and `Info` only, and `Load` returns the facts from the last Checkpoint and nothing else. This replaces the Header fork of 049.

## Not chosen
- Keep the state and the log position in the Header: two rules every adapter must get right, for state the Entries already hold.
- Keep the kinds as log and give up the reply that was streaming when an Instance died: the Run would end with nothing of the text the client already saw.

## Consequences
A store never applies a position of its own in `Load`, and the state is in one place. A Session that never compacts loads three more Entries for each Run, and a long streamed reply's text is loaded twice until a compaction writes a Checkpoint after it; with compaction the measured load grew from 126 to 128 Entries over 300 Turns.
