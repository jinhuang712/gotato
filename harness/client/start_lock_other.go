//go:build !unix

package client

import "context"

// acquireStartLock is a no-op where Unix flock is unavailable.
func acquireStartLock(_ context.Context, _ string) (func(), error) {
	return func() {}, nil
}
