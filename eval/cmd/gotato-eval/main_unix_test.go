//go:build unix

package main

import (
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// Whatever stops the command ends the context its programs run under.
func TestEverySignalThatStopsTheCommandEndsItsContext(t *testing.T) {
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		ctx, stop := untilStopped()
		if err := syscall.Kill(os.Getpid(), signal); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(testkit.HangLimit):
			t.Errorf("%s does not end the context", signal)
		}
		stop()
	}
}
