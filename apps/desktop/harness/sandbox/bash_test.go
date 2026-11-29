package sandbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/gotato"
)

// Stdout and stderr arrive together in order, and a zero exit adds no line.
func TestBashOutputOrder(t *testing.T) {
	s, _ := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "echo one; echo two >&2; echo three"})
	wantStatus(t, r, gotato.ToolResultStatusOK)
	if got := textOf(r); got != "one\ntwo\nthree\n" {
		t.Fatalf("text = %q", got)
	}
	if r.Metadata[contract.MetaExitCode] != "0" {
		t.Fatalf("metadata = %v", r.Metadata)
	}
}

// A non-zero exit is still status ok, with a last line naming the code.
func TestBashExitCode(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "pwd; exit 3"})
	wantStatus(t, r, gotato.ToolResultStatusOK)
	if got := textOf(r); got != ws+"\n[exit code 3]" {
		t.Fatalf("text = %q", got)
	}
	if r.Metadata[contract.MetaExitCode] != "3" {
		t.Fatalf("metadata = %v", r.Metadata)
	}
}

// A long output keeps its last lines and saves all of it to a file.
func TestBashCutsLongOutput(t *testing.T) {
	s, _ := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "seq 1 5000"})
	text := textOf(r)
	first, rest, _ := strings.Cut(text, "\n")
	prefix := "[Output cut: the last 2000 lines of 5000. All of it: "
	if !strings.HasPrefix(first, prefix) || !strings.HasPrefix(rest, "3001\n") || !strings.HasSuffix(rest, "\n5000\n") {
		t.Fatalf("cut wrong: %q ... %q", first, rest[:20])
	}
	saved := strings.TrimSuffix(strings.TrimPrefix(first, prefix), "]")
	if lines := strings.Count(readFile(t, saved), "\n"); lines != 5000 {
		t.Fatalf("saved file has %d lines", lines)
	}
}

// A long output is cut to 50 KiB at a line start.
func TestBashCutsWideOutput(t *testing.T) {
	s, _ := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "for i in $(seq 1 1000); do printf '%099d\\n' $i; done"})
	_, rest, _ := strings.Cut(textOf(r), "\n")
	if len(rest) > maxResultBytes || len(rest)%100 != 0 || !strings.HasSuffix(rest, "1000\n") {
		t.Fatalf("cut to %d bytes", len(rest))
	}
	wantContains(t, r, "[Output cut: the last 512 lines of 1000.")
}

// childPID reads the PID a command wrote to path, once it is there.
func childPID(t *testing.T, path string) int {
	t.Helper()
	var pid int
	poll(t, "the child PID", func() bool {
		b, err := os.ReadFile(path)
		if err != nil || !strings.HasSuffix(string(b), "\n") {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil
	})
	return pid
}

// waitGone waits until no process has pid.
func waitGone(t *testing.T, pid int) {
	t.Helper()
	poll(t, "the child to end", func() bool {
		return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
	})
}

// A timeout stops the whole group, a child process too, and keeps the output.
func TestBashTimeoutKillsChild(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "echo started; sleep 60 & echo $! > child.pid; wait", Timeout: 1})
	wantStatus(t, r, gotato.ToolResultStatusFailed)
	wantContains(t, r, "Timed out after 1 s.", "started")
	waitGone(t, childPID(t, filepath.Join(ws, "child.pid")))
}

// A canceled context stops the group and the call returns the context error.
func TestBashCancelKillsGroup(t *testing.T) {
	s, ws := newTestSandbox(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pidFile := filepath.Join(ws, "child.pid")
	go func() {
		childPID(t, pidFile)
		cancel()
	}()
	_, err := callWith(t, s, toolCall{ctx: ctx, id: contract.ToolBash, args: contract.BashArgs{Command: "sleep 60 & echo $! > child.pid; wait"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	waitGone(t, childPID(t, pidFile))
}

// Progress reaches the caller while the command still runs.
func TestBashProgressBeforeEnd(t *testing.T) {
	s, ws := newTestSandbox(t)
	var mu sync.Mutex
	var pieces []string
	progress := func(text string) {
		mu.Lock()
		defer mu.Unlock()
		pieces = append(pieces, text)
		if strings.Contains(strings.Join(pieces, ""), "first") {
			_ = os.WriteFile(filepath.Join(ws, "go-on"), nil, 0o644)
		}
	}
	r, err := callWith(t, s, toolCall{id: contract.ToolBash, progress: progress,
		args: contract.BashArgs{Command: "echo first; while [ ! -f go-on ]; do sleep 0.02; done; echo last", Timeout: 20}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, gotato.ToolResultStatusOK)
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(pieces, ""); got != "first\nlast\n" {
		t.Fatalf("progress = %q", got)
	}
}

// Progress pieces are at most 4 KiB each.
func TestBashProgressPieceSize(t *testing.T) {
	s, _ := newTestSandbox(t)
	var pieces []string
	progress := func(text string) { pieces = append(pieces, text) }
	_, err := callWith(t, s, toolCall{id: contract.ToolBash, args: contract.BashArgs{Command: "head -c 20000 /dev/zero | tr '\\0' x"}, progress: progress})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, piece := range pieces {
		if len(piece) > progressPieceBytes {
			t.Fatalf("piece of %d bytes", len(piece))
		}
		total += len(piece)
	}
	if total != 20000 {
		t.Fatalf("progress carried %d bytes", total)
	}
}
