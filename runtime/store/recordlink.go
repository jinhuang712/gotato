package store

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/recordlink"
	"github.com/jinhuang712/gotato/runtime/record"
)

// The calls a Record keeps for the writer that stores it. Package record hands
// them over through internal/recordlink as untyped values; their types are
// asserted here, once, when the package is loaded, so a drift between record
// and store fails the first program that imports both and not a write in the
// middle of a Run.
var (
	startWriting = recordlink.StartWriting.(func(*record.Record, string, func(context.Context)))
	takeOver     = recordlink.TakeOver.(func(*record.Record, string, core.ClaimWhy, func(context.Context)))
	release      = recordlink.Release.(func(*record.Record))
	takePending  = recordlink.TakePending.(func(*record.Record) ([]record.Entry, []core.Event, record.Header, error))
	stored       = recordlink.Stored.(func(*record.Record, uint64))

	viewRecord = recordlink.View.(func([]record.Entry) (*record.Record, error))
	fromLoaded = recordlink.FromLoaded.(func(record.Loaded) (*record.Record, error))
)
