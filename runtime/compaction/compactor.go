package compaction

// Compactor is the frame of a compaction: it runs its parts in order and alone
// holds the guarantees. A part returns a value and never writes; the frame
// writes, one batch per store call (SegmentStore). Each nil part is its
// default, so the zero Compactor works, and a user replaces one part without
// copying the rest.
//
//	compaction.Compactor{CompactPolicy: compaction.CompactPolicy{WindowTokens: 200000}, Recap: compaction.ModelRecap{}}
//
// The parts, in the order the frame runs them: a Trigger says when a
// compaction is due, a Cutter where the kept tail starts, a Builder renders
// the closed Messages as a Segment, a RecapWriter writes the Recap that ends
// it (none by default), and a Picker says how many of the oldest Segments a
// merge replaces, whose Recap a MergeRecapWriter writes or code digests.
//
// Whatever a part returns, the frame keeps:
//   - Writes: one batch per store call. A part that fails, panics or breaks a
//     rule below drops the compaction (ErrBadPart, a compaction_failed Event),
//     not the Run. A part's argument is a copy.
//   - Guideline 2: the store lists every Segment in the Context, so none is
//     dropped or moved; the tail is stretch[cut:] as committed, less
//     reasoning (DropReasoning) and usage; the cut moves to a Turn boundary and
//     keeps a Run's last Turn; a merge replaces two or more of the first
//     Segments.
//   - What a Segment holds: the frame stamps Number, From, To, Source,
//     Merged and the Message IDs, appends the Recap escaped, and refuses a
//     tagged Part whose text holds a tag and a ref that names nothing the
//     Segment closed, so every item stays readable by read_segment(n).
//   - Bytes: a Context past half of core.Limits.MaxTranscriptBytes is compacted
//     and the tail holds a quarter of them at most, since that bound ends a Run.
//   - Per Turn: a Turn compacts at most once; what the Run staged is
//     flushed before the write, and a Run still past the ceiling after its
//     compaction ends with limit_exceeded.
//
// A Compactor is a value; the parts are shared by every compaction that uses
// it, so they hold no state a compaction changes.
type Compactor struct {
	// CompactPolicy holds the numbers: the window and the ceiling, the
	// Segments' budget, DropReasoning and the time zone.
	CompactPolicy

	// Trigger says when a compaction is due; nil is CeilingTrigger.
	Trigger Trigger
	// Cut says where the kept tail starts; nil is TailBudget.
	Cut Cutter
	// Builder renders the closed Messages as a Segment; nil is CodeSegments.
	Builder Builder
	// Recap writes the Recap that ends a Segment, and, when it is also a
	// MergeRecapWriter, the Recap of a merge. Nil means the Segment has none
	// and a merge's Recap is the digest built by code. A writer that fails
	// leaves the Segment without a Recap.
	Recap RecapWriter
	// Merge says how many of the oldest Segments a merge replaces; nil is
	// OldestToHalf.
	Merge Picker
	// ThroughCall words the Segments that CodeSegments and a merge write for a
	// model that runs read_result and read_segment through call, as
	// ReadBack.ThroughCall words their pages. host.Runner sets it by where it
	// puts the two for the Agent, whatever the profile holds. A Segment already
	// written keeps its words.
	ThroughCall bool

	// MaxTranscriptBytes is the bound of the Session's transcript
	// (core.Limits.MaxTranscriptBytes), which a compaction keeps the Context
	// from. 0 is the default bound. host.Runner sets it from the Agent's
	// Limits, whatever the profile holds; a program that installs AutoCompact
	// itself sets it as it sets the Limits.
	MaxTranscriptBytes uint64
}

func (c Compactor) trigger() Trigger {
	if c.Trigger == nil {
		return CeilingTrigger{}
	}
	return c.Trigger
}

func (c Compactor) cutter() Cutter {
	if c.Cut == nil {
		return TailBudget{}
	}
	return c.Cut
}

func (c Compactor) builder() Builder {
	if c.Builder == nil {
		return CodeSegments{}
	}
	return c.Builder
}

func (c Compactor) picker() Picker {
	if c.Merge == nil {
		return OldestToHalf{}
	}
	return c.Merge
}

// Validate checks what cannot work as set: its RecapWriter (a ModelRecap needs
// a Model, which a Runner fills from the Agent's). Compact and the
// AutoCompactor call it before they do anything, so a misconfiguration is an
// error at first use, not a Segment that quietly has no Recap.
func (c Compactor) Validate() error {
	if c.Recap == nil {
		return nil
	}
	var failure error
	if err := guardPanic("RecapWriter.Validate", func() { failure = c.Recap.Validate() }); err != nil {
		return err
	}
	return failure
}
