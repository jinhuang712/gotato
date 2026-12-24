//go:build unix

package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"testing"
)

// Control+C ends an operation as it ends a Run: with the exit code 130,
// whatever error the end of its context came back as.
func TestControlCInterruptsAnOperation(t *testing.T) {
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	waits := operation{path: "wait", run: func(ctx context.Context, _ *input) error {
		if err := self.Signal(os.Interrupt); err != nil {
			return err
		}
		<-ctx.Done()
		return fmt.Errorf("reach the Daemon: %w", ctx.Err())
	}}
	err = (invocation{out: io.Discard}).operate(waits, nil)
	if exitCode(err) != exitInterrupted || err.Error() != errInterrupted.Error() {
		t.Errorf("the operation ended with %v and exit code %d, want the interrupt and %d", err, exitCode(err), exitInterrupted)
	}
}
