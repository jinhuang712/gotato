package sandbox

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	// defaultTimeout is how long a command runs when the call names no timeout.
	defaultTimeout = 120 * time.Second
	// maxTimeout is the longest a command may run.
	maxTimeout = 3600 * time.Second
	// killGrace is how long a stopped group has between SIGTERM and SIGKILL,
	// where the system has signals.
	killGrace = 2 * time.Second
	// pipeGrace is how long a command's output is still read after the shell
	// exits, while a process it left behind holds the output open.
	pipeGrace = time.Second
	// signalExitBase is added to a signal's number to give the exit code of a
	// command it ended, as a shell does.
	signalExitBase = 128
)

// bashTool is the bash tool.
type bashTool struct{ s *Sandbox }

// Spec describes bash.
func (t bashTool) Spec() models.ToolSpec { return cloneSpec(t.s.specs[3]) }

// Execute runs one command in the workspace, or starts it as a background
// task.
func (t bashTool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	var args contract.BashArgs
	ws, failure := t.s.prepareExec(use, &args)
	if failure != "" {
		return failedResult(failure, nil), nil
	}
	if strings.TrimSpace(args.Command) == "" {
		return failedResult("The command is empty. Give a shell command to run.", nil), nil
	}
	if args.Background {
		if t.s.cfg.Executor != nil {
			return t.s.startBackgroundExecutor(use.SessionID, ws, args.Command), nil
		}
		return t.s.startTask(use.SessionID, ws, args.Command), nil
	}
	if t.s.cfg.Executor != nil {
		return t.s.runExecutor(ctx, use.SessionID, ws, args, progress)
	}
	return t.s.run(ctx, use.SessionID, ws, args, progress)
}

// timeoutOf is the timeout a call asks for, within the bounds.
func timeoutOf(seconds int) time.Duration {
	if seconds <= 0 {
		return defaultTimeout
	}
	return min(time.Duration(seconds)*time.Second, maxTimeout)
}

// command builds the shell command that runs line in ws, in its own process
// group, with the Daemon's environment, the path of the Scratchpad and no
// stdin.
func (s *Sandbox) command(ws, scratch, line string) *exec.Cmd {
	cmd := exec.Command(s.shell, "-c", line)
	cmd.Dir = ws
	// [CONTRACT] Environ, not os.Environ, so that PWD names the workspace and not the Daemon's own folder.
	cmd.Env = append(cmd.Environ(), contract.ScratchpadEnv+"="+scratch)
	if s.cfg.CommandDir != "" {
		cmd.Env = append(cmd.Env, "PATH="+os.Getenv("PATH")+string(os.PathListSeparator)+s.cfg.CommandDir)
	}
	cmd.SysProcAttr = groupAttr()
	return cmd
}

// How a command that did not exit by itself was stopped.
const (
	stopCanceled = "canceled"
	stopTimeout  = "timeout"
)

// run runs one command until it exits, its timeout passes or ctx ends. Its
// result names the files the command changed in the workspace and in the
// folders a named Workspace binds. When ctx ends
// it returns at once, with what the command printed so far and ctx's error.
func (s *Sandbox) run(ctx context.Context, session models.SessionID, ws string, args contract.BashArgs, progress models.ToolProgressFunc) (models.ToolResult, error) {
	scratch, err := s.MakeScratchpad(session)
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot run the command: %v.", err), nil), nil
	}
	out := newOutput(scratch, progress)
	defer out.discard()
	cmd := s.command(ws, scratch, args.Command)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = pipeGrace
	tracking := s.startTracking(ws)
	if err := cmd.Start(); err != nil {
		return failedResult(fmt.Sprintf("Cannot run the command: %v.", err), nil), nil
	}
	stopProgress := out.startProgress()
	timeout := timeoutOf(args.Timeout)
	stopped := s.waitCommand(ctx, cmd, timeout)
	stopProgress()
	if stopped == stopCanceled {
		// [LIMITATION] the changed files are left out: the command may still be ending, and a walk of a large folder would not fit in the runtime's grace.
		return printedSoFar(out), ctx.Err()
	}
	meta := map[string]string{}
	tracking.report(meta)
	if stopped == stopTimeout {
		return failedResult(fmt.Sprintf("Timed out after %d s.\n%s", int(timeout/time.Second), out.text()), meta), nil
	}
	code := exitCode(cmd)
	return formatExecOutput(out.text(), code, meta), nil
}

// printedSoFar is the result of a canceled command: its output, or no content
// when it printed nothing.
func printedSoFar(out *output) models.ToolResult {
	text := out.text()
	if text == "" {
		return models.ToolResult{}
	}
	return failedResult(text, nil)
}

// waitCommand waits until cmd exits, its timeout passes or ctx ends, and
// says how it was stopped, or "" when it exited. A canceled command may still
// be ending when it returns.
func (s *Sandbox) waitCommand(ctx context.Context, cmd *exec.Cmd, timeout time.Duration) string {
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return ""
	case <-ctx.Done():
		s.stopInBackground(cmd.Process.Pid, done)
		return stopCanceled
	case <-timer.C:
		stopGroup(cmd.Process.Pid, done)
		return stopTimeout
	}
}

// stopInBackground ends the process group pid leads without waiting for it,
// because a command that ignores SIGTERM outlasts the time the runtime waits
// for a canceled call. Close waits for it.
func (s *Sandbox) stopInBackground(pid int, done <-chan struct{}) {
	s.mu.Lock()
	closed := s.closed
	if !closed {
		s.stopping.Go(func() { stopGroup(pid, done) })
	}
	s.mu.Unlock()
	// [LIVENESS] a closed Sandbox no longer waits for a group, so the call ends it itself.
	if closed {
		stopGroup(pid, done)
	}
}

// exitCode is the exit code of a command that ended, 128 plus the signal for
// one a signal ended.
func exitCode(cmd *exec.Cmd) int {
	state := cmd.ProcessState
	if state == nil {
		return -1
	}
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return signalExitBase + int(status.Signal())
	}
	return state.ExitCode()
}

// errUnknownTask is returned for the ID of a task the Sandbox never started.
var errUnknownTask = models.ErrorOf(models.CodeNotFound, "sandbox: unknown task")
