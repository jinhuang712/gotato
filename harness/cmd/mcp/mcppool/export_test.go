package mcppool

import "time"

// WithGrace is cfg for a Pool that stops a server no Run held for grace.
func WithGrace(cfg Config, grace time.Duration) Config {
	cfg.grace = grace
	return cfg
}
