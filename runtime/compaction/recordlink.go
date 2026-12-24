package compaction

import (
	"github.com/jinhuang712/gotato/internal/recordlink"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// The calls a Record keeps for the compaction that reads back what it keeps:
// the Messages that a stretch of its log committed, and the bodies of its spilled
// results that a live Record holds in memory. Package record sets them in
// internal/recordlink, so they are not part of its API; their types are
// asserted here, once, when the package is loaded.
var (
	committedIn = recordlink.CommittedIn.(func(entries []record.Entry, id, epoch string, end uint64) ([]models.Message, error))
	cachedSpill = recordlink.CachedSpill.(func(*record.Record, uint64) (string, bool))
	cacheSpill  = recordlink.CacheSpill.(func(*record.Record, uint64, string))
)
