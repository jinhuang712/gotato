//go:build unix

package main

import (
	"context"
	"os"
	"os/signal"
	"strings"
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

// nohup starts the command with the end of its terminal ignored, and it stays
// so: the command goes on until another signal stops it.
func TestUnderNohupTheEndOfTheTerminalStopsNothing(t *testing.T) {
	signal.Ignore(syscall.SIGHUP)
	defer func() {
		// Only a Notify ends an Ignore; Reset does not.
		again := make(chan os.Signal, 1)
		signal.Notify(again, syscall.SIGHUP)
		signal.Stop(again)
	}()
	ctx, stop := untilStopped()
	defer stop()
	for _, signal := range []syscall.Signal{syscall.SIGHUP, syscall.SIGTERM} {
		if err := syscall.Kill(os.Getpid(), signal); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-ctx.Done():
	case <-time.After(testkit.HangLimit):
		t.Fatal("no signal ends the context")
	}
	if cause := context.Cause(ctx); !strings.Contains(cause.Error(), syscall.SIGTERM.String()) {
		t.Errorf("the context ended for %q, want %q", cause, syscall.SIGTERM)
	}
}
