package store

import "github.com/jinhuang712/gotato/core"

// WriterOption configures CreateWriter and OpenWriter.
type WriterOption func(*writerConfig)

type writerConfig struct {
	guard   func() error
	publish func(core.Event)
	idle    bool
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

// withGuard runs guard before every write. When it fails, the write is not
// made and the Writer stops: an Instance whose Liveness row may have expired
// must not write, since another Instance may hold the Record by now.
func withGuard(guard func() error) WriterOption {
	return func(c *writerConfig) { c.guard = guard }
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
