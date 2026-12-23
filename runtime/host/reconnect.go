package host

import (
	"math/rand/v2"
	"time"
)

// Reconnect tells a caller to send its next request for the Session through
// the load balancer, to any Instance, after waiting RetryAfterMS. When the
// Run has a RunID, its prompt is saved, and the caller continues the Session;
// otherwise nothing ran, and the caller sends the request again.
type Reconnect struct {
	RetryAfterMS int64 `json:"retry_after_ms"`
	// Why names the reason, such as "draining".
	Why string `json:"why,omitempty"`
}

// reconnectBase and reconnectJitter set how long a caller waits before it
// reconnects: the jitter keeps the callers of one Instance from all coming
// back at the same instant.
const (
	reconnectBase   = 500 * time.Millisecond
	reconnectJitter = time.Second
)

// reconnectWhyDraining is the reason of an Instance that drains.
const reconnectWhyDraining = "draining"

// NewReconnect returns the advice a stream that ends gives its client: to
// reconnect, through the load balancer to any Instance, after a wait of half a
// second to one and a half seconds, spread at random. why names the reason,
// such as "draining".
func NewReconnect(why string) *Reconnect {
	wait := reconnectBase + rand.N(reconnectJitter)
	return &Reconnect{RetryAfterMS: wait.Milliseconds(), Why: why}
}
