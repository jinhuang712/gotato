package sandbox

import (
	"context"
	"io"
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
	// Left is the background task that goes on with what the command left
	// running, or nil when it left nothing.
	Left *BackgroundStart
	// Outside reports whether a process that left the command on purpose, such as
	// a server in a session of its own, goes on. It is no task, and nothing it
	// prints is kept.
	Outside bool
}

// Executor runs the shell commands of the bash tool. The Sandbox has one of its
// own, which runs them on this machine.
type Executor interface {
	// Run runs one command and writes its stdout and stderr to out as they
	// come. When ctx ends it returns promptly with ctx.Err() once it began to
	// end the command; an Executor that is still ending it then implements
	// io.Closer, so Sandbox.Close waits for it.
	Run(ctx context.Context, req ExecRequest, out io.Writer) (ExecResult, error)
	// SharesFiles reports whether the commands work on the files of this
	// machine, under the same paths. When they do not, the Sandbox offers bash
	// alone, since read, write and edit would show the model other files.
	SharesFiles() bool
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
	// StartBackground starts a command as a task and returns at once. It is not
	// called once the Sandbox is being closed.
	StartBackground(session models.SessionID, workspace, scratchpad, command string) (BackgroundStart, error)
	// Tasks returns every task, newest first.
	Tasks() []contract.TaskInfo
	// StopTask stops a task and waits for it to end. It fails for one that does
	// not.
	StopTask(id string) error
	// ForgetSession stops the tasks of a Session, waits for them and drops
	// them. It fails when one does not end, since that one still writes.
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
