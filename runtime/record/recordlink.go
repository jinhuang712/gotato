package record

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/recordlink"
	"github.com/jinhuang712/gotato/models"
)

// The calls that only the writer of a Record needs are not methods of the
// record package's API: a library user who sees them could call them by
// mistake, and each is contract once exported. Package record sets them as
// function values in internal/recordlink, and package store asserts their types
// once. They are in three groups: how a writer drives a Record (startWriting,
// attach, takeOver, reclaim, release, takePending, stored), how it rebuilds
// one (view, fromLoaded), and how package compaction reads back what a Record
// keeps (historyAt, committedIn, cachedSpill, cacheSpill).
func init() {
	recordlink.StartWriting = func(s *Record, instance string) { s.startWriting(instance) }
	recordlink.Attach = func(s *Record, instance string) (Claim, bool, models.RunID) { return s.attach(instance) }
	recordlink.TakeOver = func(s *Record, instance string, why core.ClaimWhy, running models.RunID) {
		s.takeOver(instance, why, running)
	}
	recordlink.Reclaim = func(s *Record) { s.reclaim() }
	recordlink.Release = func(s *Record) { s.release() }
	recordlink.TakePending = func(s *Record) ([]Entry, []core.Event, Header, error) { return s.takePending() }
	recordlink.Stored = func(s *Record, seq uint64) { s.stored(seq) }

	recordlink.View = view
	recordlink.FromLoaded = fromLoaded

	recordlink.HistoryAt = historyAt
	recordlink.CommittedIn = committedIn
	recordlink.CachedSpill = func(s *Record, seq uint64) (string, bool) { return s.cachedSpill(seq) }
	recordlink.CacheSpill = func(s *Record, seq uint64, body string) { s.cacheSpill(seq, body) }
}
