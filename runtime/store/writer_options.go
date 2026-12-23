package store

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
)

// WriterOption configures CreateWriter and OpenWriter.
type WriterOption func(*writerConfig)

type writerConfig struct {
	guard       func() error
	checkHolder func(ctx context.Context, holder record.Claim, busy bool) error
	publish     func(core.Event)
	waited      bool
	idle        bool
	onlyRunning bool
}

// WithIdle tells CreateWriter or OpenWriter that nothing runs against the
// Record: it writes the Record's release in the same write as its Claim, so
// another Instance may claim it at once. Without it, a Record is busy until
// Release.
//
// It is for hosts that run Sessions on many Instances.
func WithIdle() WriterOption {
	return func(c *writerConfig) { c.idle = true }
}

// withPublisher has the Writer hand every Event it writes to publish, in the
// order of their numbers, once its write has succeeded, so publish is the one
// sender of the Record's Events on this Instance. It is called under the
// Writer's lock, which orders the writes, so it must not block, or call back
// into the Writer.
func withPublisher(publish func(core.Event)) WriterOption {
	return func(c *writerConfig) { c.publish = publish }
}

// withWaited tells OpenWriter that the caller waited for the Record's Writer to
// finish before it opened the Record, so the Claim says so.
func withWaited() WriterOption {
	return func(c *writerConfig) { c.waited = true }
}

// withGuard runs guard before every write. When it fails, the write is not
// made and the Writer stops: an Instance whose Liveness row may have expired
// must not write, since another Instance may hold the Record by now.
func withGuard(guard func() error) WriterOption {
	return func(c *writerConfig) { c.guard = guard }
}

// withHolderCheck has OpenWriter ask check before it claims a Record that
// another Instance holds, with that Claim and whether the holder is using the
// Session (busy, or a Run not ended). When check fails, OpenWriter returns its
// error and writes nothing.
func withHolderCheck(check func(ctx context.Context, holder record.Claim, busy bool) error) WriterOption {
	return func(c *writerConfig) { c.checkHolder = check }
}

// withOnlyRunning tells OpenWriter to return (nil, nil) without writing
// anything when the loaded Record has no open Run.
//
// It is for hosts that settle a crashed Instance's Session without starting
// a new Run.
func withOnlyRunning() WriterOption {
	return func(c *writerConfig) { c.onlyRunning = true }
}

// why is the reason of a Claim on a Record that its last holder was using, or
// not.
func (c writerConfig) why(busy bool) core.ClaimWhy {
	switch {
	case c.waited:
		return core.ClaimWhyWaited
	case busy:
		return core.ClaimWhyWriterGone
	default:
		return core.ClaimWhyIdle
	}
}

func newWriterConfig(options []WriterOption) writerConfig {
	var config writerConfig
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}
	return config
}
