package http

import "time"

// StatusByCode shows the tests the table that maps each ErrorCode to a status.
var StatusByCode = statusOfCode

// WithFrameTimeout sets how long a client may take to read one frame.
func WithFrameTimeout(d time.Duration) Option {
	return func(h *Handler) { h.frameTimeout = d }
}
