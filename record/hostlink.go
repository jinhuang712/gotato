package record

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/internal/hostlink"
)

// The calls the core keeps for the layers that number and store its Events, and
// that lay out and size a request to inspect it
// (decision 048). The core hands them over through internal/hostlink as untyped
// values; their types are asserted here, once, when the package is loaded, so a
// drift between the core and the Record fails the first program that imports
// both and not a write in the middle of a Run.
var (
	withNumber  = hostlink.WithNumber.(func(gotato.Event, uint64) gotato.Event)
	withSession = hostlink.WithSession.(func(gotato.Event, core.SessionID) gotato.Event)
	withoutBody = hostlink.WithoutBody.(func(gotato.Event) gotato.Event)

	assembleRequest = hostlink.AssembleRequest.(func(gotato.ModelContext, []core.ToolSpec) (core.ModelRequest, string))
	estimateContext = hostlink.EstimateContext.(func(gotato.ModelContext, core.ModelRequest) gotato.ContextEstimate)
)
