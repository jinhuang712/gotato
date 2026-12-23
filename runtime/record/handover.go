package record

import (
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/internal/recordlink"
)

// The calls that only the writer of a Record, the compaction and the host
// need are not part of the record package's API: a library user who sees them could
// call them by mistake, and each is contract once exported. Package record sets
// them as function values in internal/recordlink and internal/hostlink, and each
// package that uses one asserts its type once.
func init() {
	// How a writer drives a Record, and how it rebuilds one.
	recordlink.StartWriting = startWriting
	recordlink.Attach = attach
	recordlink.TakeOver = takeOver
	recordlink.Reclaim = reclaim
	recordlink.Release = release
	recordlink.TakePending = takeEntries
	recordlink.Stored = stored
	recordlink.View = view
	recordlink.FromLoaded = fromLoaded

	// How package compaction reads back what a Record keeps.
	recordlink.HistoryAt = historyAt
	recordlink.CommittedIn = committedIn
	recordlink.CachedSpill = cachedSpill
	recordlink.CacheSpill = cacheSpill

	// What a host does with the log of a Session: it views, cuts and copies it.
	hostlink.ViewRecord = view
	hostlink.OpenRun = runningID
	hostlink.EntriesBefore = entriesBefore
	hostlink.EntriesAt = entriesAt
	hostlink.Clone = clone
	hostlink.CloneAt = cloneAt
	hostlink.Rewind = rewind

	// How a host sizes the tail of a warm copy and describes a live Session.
	hostlink.EstimateTokens = estimateTokens
	hostlink.ReportOf = reportOf
}
