package store

import "time"

// Option configures NewMemoryStore and NewFileStore.
type Option func(*storeConfig)

type storeConfig struct {
	now func() time.Time
}

// WithClock sets the clock that times Liveness rows, in place of the
// machine's. A test that moves a clock by hand moves the time a row expires by,
// so it never sleeps to see one expire.
func WithClock(now func() time.Time) Option {
	return func(c *storeConfig) { c.now = now }
}

func newStoreConfig(options []Option) storeConfig {
	var config storeConfig
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}
	if config.now == nil {
		config.now = time.Now
	}
	return config
}
