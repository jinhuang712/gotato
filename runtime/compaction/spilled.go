package compaction

import (
	"context"
	"fmt"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// isSpilled reports whether message stands for a Tool Result with a preview of
// its text.
func isSpilled(message models.Message) bool {
	return message.ToolResult != nil && message.ToolResult.Spilled != nil
}

// SpilledBody returns the full text of a spilled result of rec: from the cache
// of the live Record, or else read from the Entry at spilled.Seq in log, the
// store of the Record (or of spilled.SessionID, when the result was inherited from a
// parent). pruned is true when the Entry is no longer there, which a team does
// when it prunes the log or deletes the parent. A body read is cached, within
// the bytes of bodies a live Record keeps once they are stored.
func SpilledBody(ctx context.Context, rec *record.Record, log EntryLog, spilled models.SpilledResult) (body string, pruned bool, err error) {
	if from := string(spilled.SessionID); from != "" && (from != rec.ID() || !ownEpoch(rec, spilled)) {
		// An Entry of another Record (a fork's parent, or the one a Document
		// was taken of): its position means nothing in this Record's cache.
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

// ownEpoch reports whether spilled names no other epoch than rec's: a Record
// made of a Document keeps the ID and has a log of its own.
func ownEpoch(rec *record.Record, spilled models.SpilledResult) bool {
	return spilled.RecordEpoch == "" || spilled.RecordEpoch == rec.RecordEpoch()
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
