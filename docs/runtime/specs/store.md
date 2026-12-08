# The Store

A Session has to outlive its Instance: the process can stop between two Steps, and any other Instance must be able to pick the Session up. The Store is where it lives, and Gotato asks very little of it, so that a plain SQL or document database, or a directory of files, can keep the contract. This spec is the `store` layer of the [map](ARCHITECTURE.md). The Record itself, the log that is saved, is in `record.md`, and the package `record` does not know how it is saved. A size or a time named here without its number is a constant of the package `store`, and its doc comment is its home.

## TL;DR
- A Store is two Extensions. `Records` makes one promise: a batch of Entries lands whole, at the position after the head the writer read, or it is refused. `Liveness` keeps one row per Instance, timed by the store's clock.
- Listing Records is an optional third Extension, `Lister`. Stored definitions are a separate contract, `Definitions`, that is not part of the Store.
- A Writer binds one Record to a `Records` as the Instance that holds its Claim. It writes every Step as one batch, and stops at its first failed write.
- A memory store and a file store ship. `storetest` is the suite that an adapter of your own runs to prove the contract.

## Two Extensions

A `store.Store` is a struct of two interfaces, so a service may keep them in two databases.

```text
 store.Store{ Records, Liveness }

 Records     Create(id, entries, header)            a new Record; its first Entry is a Checkpoint at Seq 1
             Append(id, after, entries, header)     a batch at after+1 onward, or refused
             Load(id)                               the Record in one read
             Log(id, after, limit)                  Entries in order, a page at a time
             Delete(id)
   optional  Lister.List(query)                     the Records, most recently updated first, paged
 Liveness    Beat(row, ttl)                         renew this Instance's row, by the store's clock
             Instance(id)                           alive or not, draining, its address

 Definitions SaveDefinition(kind, name, bytes), LoadDefinition(kind, name)     a contract of its own
```

`Records` gains no methods after 0.3.0: a later capability is an optional interface, as `Lister` is, so an adapter written today keeps working. A store calls `CheckID` on every ID and `CheckBatch` on every write, so all stores refuse the same IDs and batches the same way. What a read returns is the store's to keep, so a caller must not change it.

## One write

Every write is one conditional write: a batch lands all or nothing, and only at positions that are still free, so an adapter maps it to an insert on a unique (session, seq) key.

```text
 Writer A (holds the Claim)               Store               Writer B (stale)
   │ Append(after=41, Entries 42-44) ───▶  │
   │                                       │ last position is 41: write all three
   │ ◀─────────────────── ok ───────────── │
   │                                       │ ◀── Append(after=41, Entry 42) ──────│
   │                                       │ last position is 44, not 41
   │                                       │ ──────── ErrConflict ───────────────▶│
```

A Step is one batch, so a crash loses at most the Step in flight. A conflict means another writer took the Record. Any other failure of a write leaves the outcome unknown, so the Writer stops and the Record is opened again from the Store.

## Two fences on every write

An `Append` is checked in this order, and the epoch comes before the position.

```text
 Append(id, after, Entries, Header)
   0  Header names a Record epoch?         no ─▶ invalid_argument
   1  the Record exists?                   no ─▶ ErrNotFound
   2  the Record epoch is the stored one?  no ─▶ ErrNotFound  (deleted and created again)
   3  `after` is the last position?        no ─▶ ErrConflict  (another writer wrote first)
   4  write the batch, replace the Header
```

Fence 3 is the position: a Claim is an Entry written after the head its Instance read, so a writer that lost its Claim always writes to a taken position. Fence 2 is the Record epoch, an identity chosen when the Record is created, without which a writer of a deleted Record could land at a position that is free again in the new one. The fences are a promise about Gotato's code and not about the Store: whoever operates the Store can still change or delete a Record, and Entries are not signed.

## Delete and create again

A number means the same Event only within one Record epoch, so an ID that is reused starts a new epoch.

```text
 Record "s1"   epoch E1: 1 2 3 ... 40 41 │ deleted │ epoch E2: 1 2 3 ...
 Writer W1 (E1)                    Append(E1) ────────────▶ ErrNotFound
 Client C (saw E1, up to 40)                resume(E1, 40) ─▶ cannot_resume, with E2 and the head
```

The epoch is compared first, so the old Writer is refused even when the new log is as long as its own. A delete claims the Session first, so it never removes a Record from under a Run on another Instance.

## A load in one read

`Load` returns the Record in one read, so its Entries and its Header always belong together.

```text
 Record   1 ... [seg 3][seg 4][CP 5: lists 3, 4 + tail] 6 ... 71 (head)
                   │      │            └── Facts from here on ──┘
                   └──────┴── segment_closed Entries before the Checkpoint

 Records.Load  ─▶  Entries   the Facts from the last Checkpoint on
                   Segments  the segment_closed Entries before it
                   Seq       the position of the last Entry
                   Header    the Header of the last write
```

A Checkpoint holds the state of the Facts at one point, so a load starts at the last one, and a Session that has lived for weeks opens as fast as a new one. Every Entry a rebuild reads is a fact, so a Run that never ended is rebuilt from the facts alone ([054: Every Entry a rebuild reads is a fact](../plan/decisions/054-every-entry-a-rebuild-reads-is-a-fact.md)). `Log` is the other read: every Entry, facts and log, after a position.

## The Header

A write passes a `Header` with its Entries, and the Store keeps the last one with the Record and returns it from `Load`.

```text
 Header   Epoch    the Record epoch: the fence, read by every store
          Info     listing columns: ID, parent, times, Messages, Runs, Usage, metadata, last Run and reply   (read by a Lister)
```

`Info` holds what a service lists and a database may index, and nothing a rebuild needs. How the last Run ended and the start of its last reply are columns too, so a list of Sessions shows them with no read of a log; no Checkpoint holds them, and a Record loaded from one takes them over from the Header. So a store keeps the Header as it is, and a later field of `Info` needs no change to an adapter.

## Listing

Listing is optional because the runtime never lists. `Lister.List` returns the Records, most recently updated first, a page at a time; without it `Runner.Sessions` is `not_supported`. There are no filters: a service queries its own columns.

## Liveness rows

An Instance proves it is alive with one row, however many Sessions it holds. `Beat` renews the row by the store's clock. An expired row stays, so the next `Beat` fails with `ErrExpired` and the row never comes back, and a TTL of 0 removes the row, which is how an Instance leaves. An unknown Instance is simply not alive, so every Claim that names it is dead. The memory and file stores time rows by the clock of the machine, so a file store shared by several machines needs synced clocks.

## The Writer

A Writer writes one Record's Entries to a Store as the Instance that holds its Claim. Every change to the Record queues an Entry, and `Flush` writes what is queued in one write.

```text
 CreateWriter   a new Record: write session_created with the first Claim            Create
 OpenWriter     Load; ask the host's holder check; claim with the next Epoch;      Load, then Append
                end a Run that never ended as `interrupted`
 resume         claim again on a warm copy, with the same Epoch                     Append
 Stale          does the Store hold Entries after my head?                          Log(after=head, limit=1)
 Flush, Release write what is queued; Release adds session_released                 Append
```

Four rules make it safe.
- **It stops at its first failed write.** Every later `Flush` returns the same error.
- **A guard runs before every write.** The host gives it a check of its own Liveness row, so an Instance whose row may have expired does not write.
- **A write is not canceled with its caller.** It has a bound of its own, so a canceled Run still writes its last Steps and a slow Store cannot hold a Run for good.
- **Publishing follows storing.** An Event is handed to the publisher only after the write that holds it succeeded, so a Session's stored Events have one sender.

## The two stores that ship

The memory store is for library use and tests. The file store keeps each Record under a directory of its own epoch, one file per write.

```text
 <dir>/<id>/<epoch>/00000000000000000001.json     {"entries": [...], "header": {...}}
 <dir>/<id>/<epoch>/00000000000000000003.json     named by the write's first position
 <dir>/.instances/<instance>.json                 one Liveness row per Instance
```

A write goes to a temporary file, is synced, and is then linked to its name. Linking fails when the name exists, so two writers can never both write a position, and a crash never leaves a torn write. The epoch is in the path, so a writer of a deleted and created Record finds no directory to write into. A cold load reads the `segment_closed` Entries of every earlier file, so it is the store to try things with and not the one for a busy service.

## Definitions

`store.Definitions` is a store of documents by kind and name, for the profiles a service keeps in its own database. It keeps the bytes as written. It is not a field of `Store`: a service passes it to a registration (`profile.md`).

## Proving an adapter

`runtime/store/storetest` has one suite for each Extension: `RunRecords`, `RunLiveness`, `RunLister` and `RunDefinitions`. An adapter runs the ones it implements from its own tests, and the suites check the rules above by their failure messages. A liveness test moves the store's clock and never sleeps.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guidelines [the store is the only truth](../DESIGNS.md#1-the-store-is-the-only-truth), [no instance is special](../DESIGNS.md#8-no-instance-is-special), [a Session has one writer at a time](../DESIGNS.md#11-a-session-has-one-writer-at-a-time) and [the contract is versioned, and a break is written down](../DESIGNS.md#12-the-contract-is-versioned-and-a-break-is-written-down), [F8: Store](../FEATURES.md#f8-store), and decisions [002: The store is the truth](../plan/decisions/002-the-store-is-the-truth-and-memory-is-a-cache.md), [013: A conformance suite](../plan/decisions/013-a-conformance-suite-ships-with-the-store-contract.md), [017: An append-only Record](../plan/decisions/017-the-record-is-an-append-only-log.md), [019: One writer per Session](../plan/decisions/019-one-writer-per-session-claimed-in-the-store.md), [027: Conditional writes and liveness](../plan/decisions/027-instances-coordinate-through-the-stores-conditional-writes.md), [049: The store contract](../plan/decisions/049-the-store-contract-holds-only-what-every-store-must-do.md), [050: A transport is an adapter](../plan/decisions/050-each-package-is-one-layer-named-for-its-job.md), [054: Every Entry a rebuild reads is a fact](../plan/decisions/054-every-entry-a-rebuild-reads-is-a-fact.md) and [055: A delete keeps nothing](../plan/decisions/055-a-delete-keeps-nothing-and-the-record-epoch-tells-lives-apart.md).
