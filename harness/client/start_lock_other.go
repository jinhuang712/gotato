//go:build !unix

package client

import (
	"context"
	"time"
)

type startLock struct{}

// acquireStartLock is a no-op where Unix flock is unavailable.
func acquireStartLock(_ context.Context, _ string) (*startLock, error) {
	return &startLock{}, nil
}

func (*startLock) release()                                  {}
func (*startLock) record(int, string)                        {}
func (*startLock) clear()                                    {}
func (*startLock) pending(string) (int, time.Duration, bool) { return 0, 0, false }
func processAlive(int) bool                                  { return false }
