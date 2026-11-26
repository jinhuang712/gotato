package store

import (
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/internal/hostlink"
)

// withoutBody is the core's view of an Event as subscribers see it, which the
// core keeps for the layers that store its Events (decision 048). The core hands
// it over through internal/hostlink as an untyped value; its type is asserted
// here, once, when the package is loaded.
var withoutBody = hostlink.WithoutBody.(func(gotato.Event) gotato.Event)
