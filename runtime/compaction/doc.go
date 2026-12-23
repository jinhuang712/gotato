// Package compaction shrinks a Session's history and reads back what it moved
// out of the Context. It works on a record.Record, or on any Transcript that is
// a SegmentStore, and the Record never imports it.
//
// History shrinks only through compaction, an explicit and recorded step that
// closes everything since the last Checkpoint into a Segment and keeps a tail as
// it was. By default the Segment is built by code: the user's words and each
// Run's final reply word for word, refs for what is left out, and a Recap if a
// RecapWriter is set. The Messages it closes stay in the store.
//
// A Compactor is the frame of that step. It runs its parts in order (a Trigger,
// a Cutter, a Builder, a RecapWriter and a Picker, each with a default a user
// can replace) over a SegmentStore, and alone holds the guarantees: a part that
// fails, panics or breaks a rule drops the compaction and never the Run, and no
// part can rewrite a Segment or skip its Checkpoint.
//
// Compaction can be invoked directly (Compact) or run by AutoCompact, a
// core.TurnPreparer, before any model call: past a ceiling in tokens, which the
// model's window gives by default, and once when the provider refuses a request
// as too long. The Segments have a budget too, a part of the ceiling. When they
// pass it, a merge replaces the oldest with one merged Segment, which opens the
// Context.
//
// ReadBack (core.WithReadBack) is the other half: it offers the two tools that
// read back what compaction and the spill moved out of the Context.
// read_segment lets the model read any Segment, a merged one's originals
// included. read_result returns one Tool Result or Message by its ref (package
// ref), also one that was spilled into the Record, where the Context holds a
// preview and the model reads the rest page by page. Originals says where they
// are (OriginalsOf), and ReadBack owns the one page size the spill, the preview
// and both tools use.
//
//	live, _ := core.NewSession(ctx,
//	    core.WithModel(m),
//	    core.WithInstruction(agentsMD),
//	    core.WithTranscript(rec),
//	    core.WithExtension(compaction.AutoCompact(rec, compaction.Compactor{CompactPolicy: compaction.CompactPolicy{CeilingTokens: 60000}})),
//	    core.WithReadBack(compaction.ReadBack{Originals: compaction.OriginalsOf(rec, st)}),
//	)
package compaction
