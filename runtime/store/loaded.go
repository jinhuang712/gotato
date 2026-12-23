package store

import (
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
)

// loadedFrom returns what Load returns of entries: the facts from the last
// Checkpoint on, in order, and the segment_closed Entries before that
// Checkpoint, which the Checkpoint may list. It is the whole of what a Store
// reads of an Entry.
func loadedFrom(entries []record.Entry) (facts, segments []record.Entry) {
	start := 0
	for i, entry := range slices.Backward(entries) {
		if entry.IsCheckpoint() {
			start = i
			break
		}
	}
	for _, entry := range entries[:start] {
		if entry.Kind == core.EventKindSegmentClosed {
			segments = append(segments, entry)
		}
	}
	for _, entry := range entries[start:] {
		if entry.Layer == record.LayerFact {
			facts = append(facts, entry)
		}
	}
	return facts, segments
}
