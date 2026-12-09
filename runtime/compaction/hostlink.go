package compaction

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// The calls the core keeps for the layers that size a request (decision 048),
// and the estimate of Messages that package record hands the host. They come
// through internal/hostlink as untyped values; their types are asserted here,
// once, when the package is loaded, so a drift between the core, the Record
// and the compaction fails the first program that imports them and not a
// compaction in the middle of a Run.
var (
	estimateContext = hostlink.EstimateContext.(func(core.ModelContext, models.ModelRequest) []core.ContextPart)
	messagesBytes   = hostlink.MessagesBytes.(func([]models.Message) int)
	requestBytes    = hostlink.RequestBytes.(func(models.ModelRequest) int)

	estimateTokens = hostlink.EstimateTokens.(func([]models.Message) int)
)
