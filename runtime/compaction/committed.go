package compaction

import (
	"context"
	"errors"
	"math"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// committedMessages reads back the Messages that the Entries of source, which
// names its Session, committed, in order, as they were: this is how a Segment's
// originals are read once the Context holds only its rendering. A Message the
// log holds twice is returned once, and one that a rewind left behind is not
// returned. A spilled result says whose log holds its body.
//
// complete is false when the range cannot be read in full: it starts at 0 (the
// Segment did not record where its Messages are), the Record is gone, or the
// Entries at the start of the range were removed, which a team does when it
// prunes the log before a Checkpoint. What was left is still returned.
func committedMessages(ctx context.Context, log EntryLog, source core.SegmentSource) (messages []models.Message, complete bool, err error) {
	id, from, to := string(source.SessionID), source.FromNumber, source.ToNumber
	if from == 0 || to < from {
		return nil, false, nil
	}
	entries, err := log.Log(ctx, id, from-1, int(min(to-from+1, math.MaxInt32)))
	if errors.Is(err, record.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	complete = len(entries) > 0 && entries[0].Seq == from
	messages, err = committedIn(entries, id, source.RecordEpoch, to)
	if err != nil {
		return nil, false, err
	}
	return messages, complete, nil
}
