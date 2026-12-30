package http

import (
	"net/http"
	"time"

	"github.com/jinhuang712/gotato/core"
)

// StatusByCode shows the tests the table that maps each ErrorCode to a status.
var StatusByCode = statusOfCode

// WithFrameTimeout sets how long a client may take to read one frame.
func WithFrameTimeout(d time.Duration) Option {
	return func(h *Handler) { h.frameTimeout = d }
}

// EndWhileHeld sends event to w as one that others follow, and ends the stream
// before any did.
func EndWhileHeld(w http.ResponseWriter, event core.Event) error {
	out := (&Handler{keepAlive: time.Hour, frameTimeout: time.Hour}).newEventStream(w)
	out.start()
	defer out.end()
	return out.eventBefore(event)
}
