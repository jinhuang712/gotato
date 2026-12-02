package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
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
	// killGrace is how long a stopped group has between SIGTERM and SIGKILL.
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
	ws, failure := t.s.prepare(use, &args)
	if failure != "" {
		return failedResult(failure, nil), nil
	}
	if strings.TrimSpace(args.Command) == "" {
		return failedResult("The command is empty. Give a shell command to run.", nil), nil
	}
	if args.Background {
		return t.s.startTask(use.SessionID, ws, args.Command), nil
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
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// run runs one command until it exits, its timeout passes or ctx ends.
func (s *Sandbox) run(ctx context.Context, session models.SessionID, ws string, args contract.BashArgs, progress models.ToolProgressFunc) (models.ToolResult, error) {
	scratch, err := s.makeScratchpad(session)
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot run the command: %v.", err), nil), nil
	}
	out := newOutput(scratch, progress)
	cmd := s.command(ws, scratch, args.Command)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = pipeGrace
	if err := cmd.Start(); err != nil {
		return failedResult(fmt.Sprintf("Cannot run the command: %v.", err), nil), nil
	}
	stopProgress := out.startProgress()
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	timeout := timeoutOf(args.Timeout)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var stopped string
	select {
	case <-done:
	case <-ctx.Done():
		stopped = "canceled"
		stopGroup(cmd.Process.Pid, done)
	case <-timer.C:
		stopped = "timeout"
		stopGroup(cmd.Process.Pid, done)
	}
	stopProgress()
	switch stopped {
	case "canceled":
		return models.ToolResult{}, ctx.Err()
	case "timeout":
		return failedResult(fmt.Sprintf("Timed out after %d s.\n%s", int(timeout/time.Second), out.text()), nil), nil
	}
	code := exitCode(cmd)
	text := out.text()
	if code != 0 {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += fmt.Sprintf("[exit code %d]", code)
	}
	return okResult(text, map[string]string{contract.MetaExitCode: strconv.Itoa(code)}), nil
}

// stopGroup ends the process group pid leads: SIGTERM, then SIGKILL after
// killGrace if done is still open. It returns once done is closed.
func stopGroup(pid int, done <-chan struct{}) {
	// [LIVENESS] the whole group is signaled, so a child the command started does not outlive it.
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-done:
		return
	case <-time.After(killGrace):
	}
	// [LIVENESS] a group that ignores SIGTERM is killed.
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	<-done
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

// errUnknownTask is returned by StopTask for an ID the Sandbox never started.
var errUnknownTask = errors.New("sandbox: unknown task")
