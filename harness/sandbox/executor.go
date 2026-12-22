package sandbox

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// ExecRequest describes one foreground shell command invocation.
type ExecRequest struct {
	// Session is the Session whose call started the command.
	Session models.SessionID
	// Workspace is the Session's workspace as Config.Workspace returned it.
	Workspace string
	// Scratchpad is the Session's local Scratchpad directory when configured,
	// or empty when the Executor manages its own scratchpad. The Executor is
	// responsible for exposing $GOTATO_SCRATCHPAD to the command.
	Scratchpad string
	// Command is the shell command string to run.
	Command string
	// Timeout bounds the execution of the command.
	Timeout time.Duration
}

// ExecResult reports the settled outcome of one Executor.Run call.
type ExecResult struct {
	// ExitCode is the command's exit status (128 + signal when signaled).
	ExitCode int
	// TimedOut reports whether the command ended because ExecRequest.Timeout elapsed.
	TimedOut bool
	// Changed lists files the command created, modified, or deleted in the workspace.
	Changed []contract.ChangedFile
	// ChangedMore counts additional changed files beyond Changed when already truncated.
	ChangedMore int
	// Observed reports whether the Executor tracked file changes for this run.
	// When false, an empty Changed slice means changes were not observed rather
	// than that none occurred.
	Observed bool
}

// Executor runs foreground shell commands for the bash tool.
//
// Implementations write combined stdout and stderr to out as bytes arrive.
// When ctx is canceled, Run should return promptly with ctx.Err() after
// initiating command termination; if asynchronous cleanup continues in the
// background, the Executor may also implement io.Closer so Sandbox.Close
// waits for it.
type Executor interface {
	Run(ctx context.Context, req ExecRequest, out io.Writer) (ExecResult, error)
}

// BackgroundStart describes a background task started by a BackgroundExecutor.
type BackgroundStart struct {
	// ID uniquely names the task for StopTask.
	ID string
	// PID is optional and non-zero only when backed by a host OS process.
	PID int
	// Log is where stdout and stderr are written (for example a path or
	// "$GOTATO_SCRATCHPAD/<id>.log").
	Log string
	// StopHint is an optional command or instruction telling the model how to
	// stop the task; empty omits the stop-hint sentence.
	StopHint string
}

// BackgroundExecutor is an optional interface an Executor may implement to
// support bash calls with background=true.
type BackgroundExecutor interface {
	StartBackground(session models.SessionID, workspace, scratchpad, command string) (BackgroundStart, error)
	Tasks() []Task
	Running() int
	StopTask(id string) error
	ForgetSession(session models.SessionID) error
}

// TaskOutputReader is an optional interface a BackgroundExecutor may implement
// so a Client can read what a task wrote. ReadTaskOutput returns at most limit
// bytes from the byte from on; a negative from counts back from the end and
// stops at the start. It fails with an error that wraps fs.ErrNotExist when the
// output is gone.
type TaskOutputReader interface {
	ReadTaskOutput(ctx context.Context, id string, from int64, limit int) (TaskBytes, error)
}

// TaskBytes is a piece of a background task's output.
type TaskBytes struct {
	// Data are the bytes from the offset From on.
	Data []byte
	// From is the offset of the first byte of Data.
	From int64
	// Size is how many bytes the task wrote so far.
	Size int64
}

// OutputSpiller is an optional interface an Executor may implement so oversized
// bash outputs are saved on the same filesystem where the Executor runs.
// Name is a content-addressed filename such as "output-<hash>.log".
// The returned ref is shown to the model (for example "$GOTATO_SCRATCHPAD/output-<hash>.log").
type OutputSpiller interface {
	SpillOutput(ctx context.Context, session models.SessionID, name string, data []byte) (ref string, err error)
}

// outputSpillFunc saves oversized command output and returns the reference shown to the model.
type outputSpillFunc func(name string, data []byte) (string, error)

// runExecutor executes one foreground bash call through a custom Executor.
func (s *Sandbox) runExecutor(ctx context.Context, session models.SessionID, ws string, args contract.BashArgs, progress models.ToolProgressFunc) (models.ToolResult, error) {
	scratch, err := s.optionalScratchpad(session)
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot run the command: %v.", err), nil), nil
	}
	out := newOutputWithSpill(scratch, s.outputSpiller(ctx, session), progress)
	defer out.discard()
	stopProgress := out.startProgress()
	timeout := timeoutOf(args.Timeout)
	res, runErr := s.cfg.Executor.Run(ctx, ExecRequest{
		Session:    session,
		Workspace:  ws,
		Scratchpad: scratch,
		Command:    args.Command,
		Timeout:    timeout,
	}, out)
	stopProgress()
	if ctx.Err() != nil {
		return printedSoFar(out), ctx.Err()
	}
	meta := executorChangedMeta(res)
	if res.TimedOut {
		return failedResult(fmt.Sprintf("Timed out after %d s.\n%s", int(timeout/time.Second), out.text()), meta), nil
	}
	if runErr != nil {
		return failedResult(fmt.Sprintf("Cannot run the command: %v.", runErr), meta), nil
	}
	return formatExecOutput(out.text(), res.ExitCode, meta), nil
}

// startBackgroundExecutor delegates a background bash call to a custom Executor.
func (s *Sandbox) startBackgroundExecutor(session models.SessionID, ws, command string) models.ToolResult {
	s.mu.Lock()
	closed := s.closed
	if !closed {
		s.starting.Add(1)
	}
	s.mu.Unlock()
	// [LIVENESS] a closed Sandbox starts no task that nothing would stop.
	if closed {
		return failedResult("Background tasks are not available: the sandbox is closed.", nil)
	}
	defer s.starting.Done()
	bg, ok := s.cfg.Executor.(BackgroundExecutor)
	if !ok {
		return failedResult("Background tasks are not supported by this execution backend.", nil)
	}
	scratch, err := s.optionalScratchpad(session)
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot start the background task: %v.", err), nil)
	}
	started, err := bg.StartBackground(session, ws, scratch, command)
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot start the background task: %v.", err), nil)
	}
	return formatBackgroundStart(started)
}

func (s *Sandbox) optionalScratchpad(session models.SessionID) (string, error) {
	if s.cfg.ScratchDir == "" {
		return "", nil
	}
	return s.MakeScratchpad(session)
}

func (s *Sandbox) outputSpiller(ctx context.Context, session models.SessionID) outputSpillFunc {
	spiller, ok := s.cfg.Executor.(OutputSpiller)
	if !ok {
		return nil
	}
	return func(name string, data []byte) (string, error) {
		return spiller.SpillOutput(ctx, session, name, data)
	}
}

func executorChangedMeta(res ExecResult) map[string]string {
	meta := map[string]string{}
	if !res.Observed || len(res.Changed) == 0 {
		return meta
	}
	addChanged(meta, res.Changed)
	if res.ChangedMore > 0 {
		existing, _ := strconv.Atoi(meta[contract.MetaChangedMore])
		meta[contract.MetaChangedMore] = strconv.Itoa(existing + res.ChangedMore)
	}
	return meta
}

func formatExecOutput(text string, code int, meta map[string]string) models.ToolResult {
	if code != 0 {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += fmt.Sprintf("[exit code %d]", code)
	}
	meta[contract.MetaExitCode] = strconv.Itoa(code)
	return okResult(text, meta)
}

func formatBackgroundStart(started BackgroundStart) models.ToolResult {
	meta := map[string]string{contract.MetaTaskID: started.ID}
	var b strings.Builder
	b.WriteString("Started background task ")
	b.WriteString(started.ID)
	if started.PID > 0 {
		pid := strconv.Itoa(started.PID)
		meta[contract.MetaPID] = pid
		b.WriteString(" (pid ")
		b.WriteString(pid)
		b.WriteByte(')')
	}
	b.WriteByte('.')
	if started.Log != "" {
		meta[contract.MetaLog] = started.Log
		b.WriteString(" Output: ")
		b.WriteString(started.Log)
		b.WriteByte('.')
	}
	if started.StopHint != "" {
		b.WriteString(" Stop it with: ")
		b.WriteString(started.StopHint)
	}
	return okResult(b.String(), meta)
}
