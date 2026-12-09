# 067. Compaction is a layer of its own, above the Record

Decided: 2026-12-10

## The problem
The package `record` held two jobs: the Record, a Session's log and the one copy of what happened, and compaction with read-back, which decide what of that log the model is shown. Compaction and read-back were about 5,000 of its 7,900 lines, and they change far more often than the log does. A reader who came to learn how a Session is kept met the sizes of a Segment, the wording of a Recap and the merge, and a change to any of them was a change to the package every store is written against. The maintainer chose on 2026-12-10 to set the two fully apart.

## The choice
- Compaction and read-back are the package `runtime/compaction`, a layer between `store` and `record`: it imports `record`, and `record` never imports it.
- The Record stores a Segment and a spilled result, and yields the Context from what it stores. When a compaction is due, where it cuts, what a Segment keeps, the Recap, a merge and the reading of an original are compaction's.
- The interfaces through which a compaction reaches the Record, `SegmentStore` and `EntryLog`, are declared by compaction, which consumes them.
- What only compaction needs of a Record's inside goes through `internal/recordlink`, as the calls of a store's writer do, so the Record gains no exported name for it.
- Every exported name keeps its name, and its package changes.

## Not chosen
- One package with its files named apart, as it was since 2026-11-02: a layer does one job ([DESIGNS → 10](../../DESIGNS.md#10-each-layer-does-one-job-and-each-default-can-be-replaced)), and the seam was already in the code, where 2 of the 21 files of compaction named the Record's type, with nothing to keep it.
- A package for read-back beside one for compaction: read-back reads what a compaction moved out and what a spill moved out, by one page size, and a package of its own would add a name and no job.
- Compaction in `core`: it reads the Record's log, which the core does not know.
- The name `compact`: `compact.CompactPolicy` says the word twice, and the glossary's term is Compaction.

## Consequences
The Record is read, saved and tested without compaction, and a change of compaction no longer touches the package a store is written against. The import path of each name of compaction changes once. A pass that removes what compaction does not need starts from a package that holds nothing else.
