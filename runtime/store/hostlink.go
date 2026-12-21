package store

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
)

// withoutBody is the core's view of an Event as subscribers see it, which the
// core keeps for the layers that store its Events (decision 048). The core hands
// it over through internal/hostlink as an untyped value; its type is asserted
// here, once, when the package is loaded.
var withoutBody = hostlink.WithoutBody.(func(core.Event) core.Event)

// The calls of a Writer that only the host makes are not part of this
// package's API, for the reason the core keeps its own (decision 048): the
// options that tie a Writer to its Instance (withGuard, withHolderCheck,
// withPublisher, withWaited), the publisher set later (setPublisher), the
// claim again on a warm copy (resume), and the bound of one write
// (writeTimeout). They are handed to package host through internal/hostlink.
func init() {
	hostlink.WithGuard = withGuard
	hostlink.WithHolderCheck = withHolderCheck
	hostlink.WithPublisher = withPublisher
	hostlink.WithWaited = withWaited
	hostlink.WithOnlyRunning = withOnlyRunning
	hostlink.SetPublisher = func(w *Writer, publish func(core.Event)) { w.setPublisher(publish) }
	hostlink.Resume = func(ctx context.Context, w *Writer) error { return w.resume(ctx) }
	hostlink.WriteTimeout = writeTimeout
}
