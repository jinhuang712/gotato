package record

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// The calls the core keeps for the layers that number and store its Events, and
// that lay out and size a request to inspect it
// (decision 048). The core hands them over through internal/hostlink as untyped
// values; their types are asserted here, once, when the package is loaded, so a
// drift between the core and the Record fails the first program that imports
// both and not a write in the middle of a Run.
var (
	withNumber  = hostlink.WithNumber.(func(core.Event, uint64) core.Event)
	withSession = hostlink.WithSession.(func(core.Event, models.SessionID) core.Event)
	withoutBody = hostlink.WithoutBody.(func(core.Event) core.Event)

	assembleRequest = hostlink.AssembleRequest.(func(core.ModelContext, []models.ToolSpec) (models.ModelRequest, string))
	estimateContext = hostlink.EstimateContext.(func(core.ModelContext, models.ModelRequest) []core.ContextPart)
	messagesBytes   = hostlink.MessagesBytes.(func([]models.Message) int)
	requestBytes    = hostlink.RequestBytes.(func(models.ModelRequest) int)

	cutOffNotice = hostlink.CutOffNotice.(func(models.Message, models.ErrorCode, bool) (models.Message, bool))
)
