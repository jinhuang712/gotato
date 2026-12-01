package store

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/recordlink"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// The calls a Record keeps for the writer that stores it. Package record hands
// them over through internal/recordlink as untyped values; their types are
// asserted here, once, when the package is loaded, so a drift between record
// and store fails the first program that imports both and not a write in the
// middle of a Run.
var (
	startWriting = recordlink.StartWriting.(func(*record.Record, string))
	attach       = recordlink.Attach.(func(*record.Record, string) (record.Claim, bool, models.RunID))
	takeOver     = recordlink.TakeOver.(func(*record.Record, string, core.ClaimWhy, models.RunID))
	reclaim      = recordlink.Reclaim.(func(*record.Record))
	release      = recordlink.Release.(func(*record.Record))
	takePending  = recordlink.TakePending.(func(*record.Record) ([]record.Entry, []core.Event, record.Header, error))
	stored       = recordlink.Stored.(func(*record.Record, uint64))

	viewRecord = recordlink.View.(func([]record.Entry) (*record.Record, error))
	fromLoaded = recordlink.FromLoaded.(func(record.Loaded) (*record.Record, error))
)
