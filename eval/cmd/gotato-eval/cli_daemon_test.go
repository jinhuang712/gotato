//go:build unix

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// stubDaemon is a daemon in a home of its own whose executable is a script.
func stubDaemon(t *testing.T, script string) *cliDaemon {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "gotato")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := &cliDaemon{bin: bin, modelURL: "http://127.0.0.1:0"}
	t.Cleanup(func() { _ = os.RemoveAll(d.home) })
	if err := d.makeHome(); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCLICommandRunsInThePrivateHome(t *testing.T) {
	t.Setenv("GOTATO_EVAL_OUTSIDE", "leaked")
	d := stubDaemon(t, `pwd; echo "$HOME"; echo "[$GOTATO_EVAL_OUTSIDE]"; cat; printf '%s' "$1" > answer.txt`)
	res := d.run(t.Context(), "typed\n", "the answer")
	if want := d.workspace + "\n" + d.home + "\n[]\ntyped\n"; res.Exit != 0 || res.Stdout != want {
		t.Fatalf("exit %d, printed %q, want %q", res.Exit, res.Stdout, want)
	}
	if !d.hasAnswer("the answer") || d.hasAnswer("the") {
		t.Error("the answer file was not compared whole")
	}
	if cmd := d.command(t.Context(), "status"); !slices.Equal(cmd.Args, []string{"gotato", "status"}) {
		t.Errorf("the command is named %q", cmd.Args)
	}
}

func TestCLICommandReportsHowItEnded(t *testing.T) {
	failed := stubDaemon(t, "echo broken >&2; exit 3").run(t.Context(), "")
	if failed.Exit != 3 || failed.Stderr != "broken\n" {
		t.Errorf("a failed command gave %+v", failed)
	}
	missing := &cliDaemon{bin: filepath.Join(t.TempDir(), "absent")}
	if res := missing.run(t.Context(), ""); res.Exit != 1 || res.Stderr != "could not execute CLI command" {
		t.Errorf("a missing executable gave %+v", res)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if res := stubDaemon(t, "exec sleep 10").run(ctx, ""); res.Exit != cliTimeoutExit {
		t.Errorf("a command past its time gave %+v", res)
	}
}

func TestCLIOutputKeepsOnlyItsLimit(t *testing.T) {
	var out cliOutput
	chunk := []byte(strings.Repeat("x", cliOutputLimit-1))
	for range 2 {
		if n, err := out.Write(chunk); n != len(chunk) || err != nil {
			t.Fatalf("wrote %d of %d: %v", n, len(chunk), err)
		}
	}
	if out.buffer.Len() != cliOutputLimit {
		t.Errorf("kept %d bytes, want %d", out.buffer.Len(), cliOutputLimit)
	}
}
