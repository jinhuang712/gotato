package compaction

import (
	"github.com/jinhuang712/gotato/internal/recordlink"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// The calls a Record keeps for the compaction that reads back what it keeps:
// its history as it stood at a point of its log, and the bodies of its spilled
// results that a live Record holds in memory. Package record sets them in
// internal/recordlink, so they are not part of its API; their types are
// asserted here, once, when the package is loaded.
var (
	historyAt   = recordlink.HistoryAt.(func([]record.Entry, string, uint64) ([]record.Entry, error))
	committedIn = recordlink.CommittedIn.(func([]record.Entry, string, uint64) ([]models.Message, error))
	cachedSpill = recordlink.CachedSpill.(func(*record.Record, uint64) (string, bool))
	cacheSpill  = recordlink.CacheSpill.(func(*record.Record, uint64, string))
)
