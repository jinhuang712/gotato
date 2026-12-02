# 049. The store contract holds only what every store must do

Decided: 2026-11-02

## The problem
`session.Store` mixes layers: a file-name limit binds every store, the checks are unexported so adapters copy them, `Store` embeds `Liveness` so two databases need a hand-written composite, `List` has no paging, and `RecordInfo`, a listing view, also carries rebuild state.

## The choice
The contract keeps what principles 1 and 8 need: one conditional write per batch, the epoch fence before the position, a Load in one read, and Liveness by the store's clock. The rest moves out:

- **Exported checks**: `CheckID` and `CheckBatch` are what every store calls, and the file-name limit is the FileStore's own.
- **Two seams**: `Records` and `Liveness`, with `Store` a struct of the two.
- **Optional listing**: `Lister`, with a limit and a cursor; without it, `Runner.Sessions` is `not_supported`.
- **Columns apart from state**: a write passes a `Header`, and `RecordInfo` holds listing columns only. What the Header holds beside them was settled again by [054](054-every-entry-a-rebuild-reads-is-a-fact.md).

## Not chosen
- The file-name limit for every store: each pays for a file name it never writes.
- Adapters copy the checks: copies drift.
- `List` required: every adapter builds cursors for a call the runtime never makes ([024](024-gotato-builds-no-infrastructure.md)).
- Filters in `ListQuery`: each database indexes differently, and the service queries its own columns.
- Keep the embedding and ship a composing wrapper: a wrapper hides the optional interfaces of what it wraps.
- `Load` then `Log` bounded at the head: still two reads, blind to a Record recreated between them.

## Consequences
Adapters call Gotato's checks, a SQL store keeps every ID Gotato makes, Records and Liveness can live apart, and a rebuild has no conflict path. A store without `Lister` cannot list, a page may repeat or skip a Record updated while paging, and `Records` gains no methods after 0.3.0.
