# 046. Compaction and read-back are a fixed frame that keeps the guarantees, around parts a user can replace

Decided: 2026-11-02

## The problem
Compaction is one pipeline over `*session.Record` where only the Recap writer can be swapped, and a user's own Transcript gets no compaction. Read-back is split wrongly: the core names `read_result` in every preview, installed or not, and the page size has two owners. [Principle 10](../../DESIGNS.md#10-each-layer-does-one-job-and-each-default-can-be-replaced) wants replaceable defaults, and no part may break [034](034-a-segment-is-written-once.md) or [043](043-compaction-moves-content-out-and-never-makes-it-unreadable.md).

## The choice
`modelctx.Compactor` is a frame that runs the parts in order and alone holds the guarantees: parts return values, and only the frame writes.

| Part | Decides | Default |
|---|---|---|
| Store | where Segments are kept | `*session.Record` |
| Trigger | when a compaction is due | `CeilingTrigger` |
| Cut | where the tail starts | `TailBudget` |
| Builder | how a Segment is built | `CodeSegments` ([033](033-code-builds-a-segment-and-the-model-writes-only-the-recap.md)) |
| Recap | the Recap of a Segment and of a merge | none |
| Merge | how many of the oldest Segments merge | `OldestToHalf` |

The frame keeps, whatever a part returns:

- **Writes**: one batch per store call, and a part that fails or panics drops the compaction, not the Run.
- **The prefix**: the store lists every Segment in the Context, so none is dropped or moved, and the cut moves to a Turn boundary.
- **Readability**: the frame stamps the numbers and the Message IDs, escapes the Recap, and refuses a ref that names nothing closed.
- **Once per Turn**, with the hard ceiling after ([038](038-a-limit-guards-a-real-failure.md)).

Read-back follows the same cut:

- **The ref form is a contract**, since Segments carry it forever, so it is the public package `ref`.
- **The page size has one owner**, the `ReadBack` installed with `gotato.WithReadBack`: the spill threshold, the preview and both read tools use it.
- **Spill stays in core, only with a `ReadBack` installed**, so every ref has a reader.
- **`Originals` is where a ref and a Segment are read from**, with the Record as its default.

## Not chosen
- More fields on one pipeline: a user's Transcript still gets nothing.
- A part that writes: it could rewrite a Segment or skip its Checkpoint.
- A seam for the token estimate: bytes over 4 is the one rule everywhere.
- Renaming or disabling `read_result` and `read_segment`: written Segments name them.
- Moving the four tags out of core: the core escapes them in every request.
- Matching `ModelRecap` by type: a user's writer misses the model.

## Consequences
One step is replaced without copying the rest, and any Transcript compacts. The cost is seven interfaces stable from 0.3.0. It departs from the "concrete until a second exists" of [009](009-one-loop-extended-at-fixed-stages.md): the user's part is the second.
