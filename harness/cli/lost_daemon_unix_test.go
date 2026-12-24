//go:build unix

package cli

import (
	"context"
	"io"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
)

// endOf waits for the command to end, and is the error it ends with.
func endOf(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(waitLimit):
		t.Fatal("the command still waits for a Run whose Daemon is gone")
		return nil
	}
}

// A command whose Daemon is killed during its Run starts another, which ends
// the Run, and says so.
func TestAKilledDaemonEndsTheCommand(t *testing.T) {
	hold := newHolding()
	home := keptSetup(t, hold)
	// [LIVENESS] the provider's server waits for its handlers, so a held reply is let go before it closes.
	t.Cleanup(hold.free)
	done := make(chan error, 1)
	go func() {
		_, _, err := invoke(t.Context(), "", "--model", model, "wait for me")
		done <- err
	}()
	select {
	case <-hold.arrived:
	case <-time.After(waitLimit):
		t.Fatal("the request never reached the provider")
	}
	sockets := contract.Sockets(local.DirsOf(home).Run)
	if len(sockets) != 1 {
		t.Fatalf("the sockets are %q, want that of the one Daemon", sockets)
	}
	if err := syscall.Kill(pidOfSocket(t, sockets[0]), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := endOf(t, done); err == nil || exitCode(err) != 1 || !strings.Contains(err.Error(), "the Run ended as") {
		t.Errorf("the command ended with %v and exit code %d, want how the Run ended and 1", err, exitCode(err))
	}
}

// A command on a harness that nobody can replace ends when that is gone.
func TestAHarnessThatIsGoneEndsTheCommand(t *testing.T) {
	hold := newHolding()
	home := t.TempDir()
	fakeProviderIn(t, hold.ServeHTTP, home)
	t.Cleanup(hold.free)
	c, closeHarness, err := serve(local.Config{GlobalDir: local.DirsOf(home).Global})
	if err != nil {
		t.Fatal(err)
	}
	session, err := c.NewSession(t.Context(), contract.NewSession{})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		render := (&options{format: formatJSONL}).renderer(io.Discard)
		done <- follow(context.WithoutCancel(t.Context()), c, session.ID, conversation{prompts: []string{"wait for me"}, model: model, render: render})
	}()
	select {
	case <-hold.arrived:
	case <-time.After(waitLimit):
		t.Fatal("the request never reached the provider")
	}
	if err := closeHarness(); err != nil {
		t.Fatal(err)
	}
	if err := endOf(t, done); err == nil || exitCode(err) != 1 {
		t.Errorf("the command ended with %v and exit code %d, want an error and 1", err, exitCode(err))
	}
}
