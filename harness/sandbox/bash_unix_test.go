//go:build unix

package sandbox

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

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
	wantStatus(t, r, models.ToolResultStatusFailed)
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

// A canceled command that ignores SIGTERM gives back what it printed before
// its group is killed, and Close returns only once the group is gone.
func TestBashCancelReturnsOutputBeforeTheKill(t *testing.T) {
	s, ws := newTestSandbox(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pidFile := filepath.Join(ws, "shell.pid")
	go func() {
		childPID(t, pidFile)
		cancel()
	}()
	r, err := callWith(t, s, toolCall{ctx: ctx, id: contract.ToolBash, args: contract.BashArgs{Command: "trap '' TERM; echo printed; echo $$ > shell.pid; while :; do sleep 0.1; done"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	wantContains(t, r, "printed")
	pid := childPID(t, pidFile)
	if err := syscall.Kill(pid, 0); err != nil {
		t.Errorf("the shell was gone when the call returned: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the shell runs on after Close: %v", err)
	}
}

// Running the exact "Stop it with:" command from a background bash call kills
// both the wrapper shell and any child process it spawned.
func TestBackgroundTaskStopHintKillsChildProcessGroup(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "sleep 60 & echo $! > child.pid; wait", Background: true})
	wantStatus(t, r, models.ToolResultStatusOK)
	child := childPID(t, filepath.Join(ws, "child.pid"))
	_, cmd, ok := strings.Cut(textOf(r), "Stop it with: ")
	if !ok || !strings.HasPrefix(cmd, "kill -- -") {
		t.Fatalf("stop hint = %q, want kill -- -<pid>", textOf(r))
	}
	stop := call(t, s, contract.ToolBash, contract.BashArgs{Command: cmd})
	wantStatus(t, stop, models.ToolResultStatusOK)
	waitGone(t, child)
	poll(t, "background task stops", func() bool { return s.Running() == 0 })
}
