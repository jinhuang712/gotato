package core

import (
	"context"
	"time"
)

// millis returns d in milliseconds, with its sub-millisecond part, as every
// ...MS field of an Event or a result carries it.
func millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// boundedContext derives a context from parent that ends after duration, or
// only when canceled when duration is not positive.
func boundedContext(parent context.Context, duration time.Duration) (context.Context, context.CancelFunc) {
	if duration > 0 {
		return context.WithTimeout(parent, duration)
	}
	return context.WithCancel(parent)
}
