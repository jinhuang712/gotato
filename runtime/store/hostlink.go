package store

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
)

// withoutBody is the core's view of an Event as subscribers see it, which the
// core keeps for the layers that store its Events (decision 048). The core hands
// it over through internal/hostlink as an untyped value; its type is asserted
// here, once, when the package is loaded.
var withoutBody = hostlink.WithoutBody.(func(core.Event) core.Event)

// The calls of a Writer that only the host makes are not part of this package's
// API, for the reason the core keeps its own (decision 048). They are handed to
// package host here, through internal/hostlink.
func init() {
	hostlink.WithGuard = withGuard
	hostlink.WithPublisher = withPublisher
	hostlink.LoadWriter = loadWriter
	hostlink.ClaimWhyOf = claimWhyOf
	hostlink.Claim = (*Writer).claim
	hostlink.ClaimIdle = (*Writer).claimIdle
	hostlink.WriteTimeout = writeTimeout
}
