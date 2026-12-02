# 043. Compaction moves content out of the Context and never makes it unreadable

Decided: 2026-11-02

## The problem
A compaction closes a Segment that leaves out Tool Results and a Run's other text, so their facts survive only in the Recap, which is off by default. No line of a Segment names one Tool Result or one Message, so the model cannot ask for one item, and after many merges a detail has no path back except reading whole Segments blind.

## The choice
Whatever leaves the Context at a compaction or a merge leaves a reference to its original, and the original stays readable by that reference. A Tool Result and a Message in a Segment, and every line of a merge's digest or Recap, carry a reference in the form `read_result` takes, and one read tool resolves it from the Record, page by page, on any Instance. Reasoning gets no reference.

## Not chosen
- A second, deeper compaction layer: nothing yet shows what is large.
- Keeping the Tool Results in the Segment: the Segment grows with them and the compaction gains nothing.
- Lowering the spill page so every result is spilled: each read costs a model round, the largest part of a Run's time.
- A reference only to a whole Segment: the model cannot pick the one item it needs.
- Reading reasoning back: it is provider-specific and nothing needs it.

## Consequences
A compaction stays an append and a Segment is still written once ([034](034-a-segment-is-written-once.md)), and a reference is a position in the Record, so it is the same on every Instance. The cost is bytes for each reference in a Segment, and a reference into pruned Entries reads as removed. How well a detail survives many merges is not measured.
