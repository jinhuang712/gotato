//go:build unix

package sandbox

import (
	"context"
	"errors"
	"path/filepath"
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
