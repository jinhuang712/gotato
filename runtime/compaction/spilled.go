package compaction

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// SpilledBody returns the full text of a spilled result of rec: from the cache
// of the live Record, or else read from the Entry at spilled.Seq in log, the store of
// the Record (or of spilled.SessionID, when the result was inherited from a
// parent). pruned is true when the Entry is no longer there, which a team does
// when it prunes the log or deletes the parent. A body read is cached, within
// the bytes of bodies a live Record keeps once they are stored.
func SpilledBody(ctx context.Context, rec *record.Record, log EntryLog, spilled models.SpilledResult) (body string, pruned bool, err error) {
	if from := string(spilled.SessionID); from != "" && from != rec.ID() {
		// An Entry of another Record (a fork's parent): its position means
		// nothing in this Record's cache.
		if same, err := sameRecord(ctx, log, from, spilled.RecordEpoch); err != nil || !same {
			return "", err == nil, err
		}
		return readSpilled(ctx, log, from, spilled.Seq)
	}
	if body, ok := cachedSpill(rec, spilled.Seq); ok {
		return body, false, nil
	}
	body, pruned, err = readSpilled(ctx, log, rec.ID(), spilled.Seq)
	if err != nil || pruned {
		return "", pruned, err
	}
	cacheSpill(rec, spilled.Seq, body)
	return body, false, nil
}

// findSpilledOf finds the spilled result of a Tool call that a Segment of rec
// closed over: in the Record's own log first, then in the log of each
// source Session of its Segments, newest Segment first, within the Entries the
// Segment covers (a fork inherits Segments whose Entries are its parent's). The
// result names that Session in SessionID, so SpilledBody reads it there.
func findSpilledOf(ctx context.Context, rec *record.Record, log EntryLog, call models.ToolCallID) (spilled models.SpilledResult, ok bool, err error) {
	spilled, ok, err = findSpilled(ctx, log, rec.ID(), call, 0)
	if err != nil || ok {
		return spilled, ok, err
	}
	segments := rec.Segments()
	for _, segment := range slices.Backward(segments) {
		for _, source := range segmentSources(segment) {
			spilled, ok, err = findInSource(ctx, rec, log, source, call)
			if err != nil || ok {
				return spilled, ok, err
			}
		}
	}
	return models.SpilledResult{}, false, nil
}

// segmentSources lists the sources of segment to search, newest first: its
// own source, or the sources of the Segments it merged.
func segmentSources(segment core.Segment) []core.SegmentSource {
	sources := []core.SegmentSource{segment.Source}
	if len(segment.Merged) > 0 {
		sources = sources[:0]
		for _, merged := range slices.Backward(segment.Merged) {
			sources = append(sources, merged.Source)
		}
	}
	return sources
}

// findInSource finds the spilled result of call in the log of the Session that
// source names, within the Entries it covers. ok is false, with no error, when
// source is rec, is another Record now, or holds no such result.
func findInSource(ctx context.Context, rec *record.Record, log EntryLog, source core.SegmentSource, call models.ToolCallID) (spilled models.SpilledResult, ok bool, err error) {
	from := string(source.SessionID)
	if from == "" || from == rec.ID() {
		return models.SpilledResult{}, false, nil
	}
	if same, err := sameRecord(ctx, log, from, source.RecordEpoch); err != nil {
		return models.SpilledResult{}, false, err
	} else if !same {
		return models.SpilledResult{}, false, nil
	}
	spilled, ok, err = findSpilled(ctx, log, from, call, source.ToNumber)
	if err != nil && !errors.Is(err, record.ErrNotFound) {
		return models.SpilledResult{}, false, err
	}
	if ok {
		spilled.SessionID, spilled.RecordEpoch = source.SessionID, source.RecordEpoch
		return spilled, true, nil
	}
	return models.SpilledResult{}, false, nil
}

// findSpilled searches the log of Record id for the latest spilled result of
// call, among the Entries up to maxSeq (all of them when it is 0) that no
// rewind had left behind by then.
func findSpilled(ctx context.Context, log EntryLog, id string, call models.ToolCallID, maxSeq uint64) (spilled models.SpilledResult, ok bool, err error) {
	entries, err := log.Log(ctx, id, 0, 0)
	if err != nil {
		return models.SpilledResult{}, false, err
	}
	if maxSeq == 0 {
		maxSeq = math.MaxUint64
	}
	history, err := historyAt(entries, id, maxSeq)
	if err != nil {
		return models.SpilledResult{}, false, err
	}
	for _, entry := range slices.Backward(history) {
		if entry.Kind != core.EventKindToolResultSpilled {
			continue
		}
		event, err := entry.Event(models.SessionID(id))
		if err != nil {
			return models.SpilledResult{}, false, err
		}
		if e, isSpilled := event.(core.ToolResultSpilled); isSpilled && e.CallID == call {
			return models.SpilledResult{Seq: entry.Seq, Bytes: e.Bytes}, true, nil
		}
	}
	return models.SpilledResult{}, false, nil
}

// readSpilled reads the body of the tool_result_spilled Entry at seq of Record
// id from log. pruned is true when the Entry is not there.
func readSpilled(ctx context.Context, log EntryLog, id string, seq uint64) (body string, pruned bool, err error) {
	if seq == 0 {
		return "", true, nil
	}
	entries, err := log.Log(ctx, id, seq-1, 1)
	if err != nil {
		return "", false, err
	}
	if len(entries) == 0 || entries[0].Seq != seq {
		return "", true, nil
	}
	if entries[0].Kind != core.EventKindToolResultSpilled {
		return "", false, fmt.Errorf("compaction: entry %d of %s is a %s Entry, not a tool_result_spilled one", seq, id, entries[0].Kind)
	}
	event, err := entries[0].Event(models.SessionID(id))
	if err != nil {
		return "", false, err
	}
	spilled, ok := event.(core.ToolResultSpilled)
	if !ok {
		return "", false, fmt.Errorf("compaction: entry %d of %s does not hold a tool_result_spilled Event", seq, id)
	}
	return spilled.Body, false, nil
}
