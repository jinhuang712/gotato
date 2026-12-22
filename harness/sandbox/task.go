package sandbox

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// taskIDBytes is how many random bytes name a background task.
const taskIDBytes = 4

// Task is one background task a bash call started.
type Task struct {
	// ID names the task.
	ID string
	// Session is the Session whose call started it.
	Session models.SessionID
	// Command is the shell command it runs.
	Command string
	// PID is the process ID of its shell, which leads its process group.
	PID int
	// Log is the file its stdout and stderr go to.
	Log string
	// StartedAt and EndedAt are when it started and ended; EndedAt is zero
	// while it runs.
	StartedAt, EndedAt time.Time
	// Running is true until its shell exits.
	Running bool
	// ExitCode is the exit code of its shell once it ended, 128 plus the
	// signal when a signal ended it.
	ExitCode int
}

// task is a Task with the process behind it.
type task struct {
	info     Task
	cmdDone  chan struct{}
	abandon  chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

// tasksClosed is the answer of a call that asks for a background task once the
// Sandbox is closed.
const tasksClosed = "Background tasks are not available: the sandbox is closed."

// startTask starts command in ws as a background task of session.
func (s *Sandbox) startTask(session models.SessionID, ws, command string) models.ToolResult {
	t, failure := s.tasks.start(func() (*task, *exec.Cmd, string) { return s.launchTask(session, ws, command) })
	if failure != "" {
		return failedResult(failure, nil)
	}
	id, log, pid := t.info.ID, t.info.Log, strconv.Itoa(t.info.PID)
	text := fmt.Sprintf("Started background task %s (pid %s). Output: %s. Stop it with: %s", id, pid, log, stopHint(s.system, pid))
	return okResult(text, map[string]string{contract.MetaTaskID: id, contract.MetaPID: pid, contract.MetaLog: log})
}

// launchTask starts command in ws with its output going to a log in the
// Scratchpad of session, and returns the task and its running command, or why
// it did not start.
func (s *Sandbox) launchTask(session models.SessionID, ws, command string) (t *task, cmd *exec.Cmd, failure string) {
	id, err := newTaskID()
	if err != nil {
		return nil, nil, fmt.Sprintf("Cannot start the background task: %v.", err)
	}
	scratch, err := s.MakeScratchpad(session)
	if err != nil {
		return nil, nil, fmt.Sprintf("Cannot create the task log: %v.", err)
	}
	log := filepath.Join(scratch, id+".log")
	f, err := os.Create(log)
	if err != nil {
		return nil, nil, fmt.Sprintf("Cannot create the task log: %v.", err)
	}
	cmd = s.command(ws, scratch, command)
	cmd.Stdout, cmd.Stderr = f, f
	err = cmd.Start()
	_ = f.Close()
	if err != nil {
		return nil, nil, fmt.Sprintf("Cannot start the background task: %v.", err)
	}
	return &task{
		cmdDone: make(chan struct{}),
		abandon: make(chan struct{}),
		done:    make(chan struct{}),
		info: Task{
			ID: id, Session: session, Command: command, PID: cmd.Process.Pid, Log: log, StartedAt: time.Now(), Running: true,
		},
	}, cmd, ""
}

// stopHint returns the shell command that stops the background task's whole
// process group on system.
func stopHint(system, pid string) string {
	if system == "windows" {
		return "taskkill /T /F /PID " + pid
	}
	return "kill -- -" + pid
}

// newTaskID returns a fresh random task ID.
func newTaskID() (string, error) {
	b := make([]byte, taskIDBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make a task id: %w", err)
	}
	return "task-" + hex.EncodeToString(b), nil
}

// Tasks returns every background task, newest first.
func (s *Sandbox) Tasks() []Task {
	if bg, ok := s.cfg.Executor.(BackgroundExecutor); ok {
		return bg.Tasks()
	}
	return s.tasks.all()
}

// Running returns how many background tasks still run.
func (s *Sandbox) Running() int {
	if bg, ok := s.cfg.Executor.(BackgroundExecutor); ok {
		return bg.Running()
	}
	return s.tasks.running()
}

// StopTask stops the background task id and waits for it to end. A task that
// already ended is left as it is.
func (s *Sandbox) StopTask(id string) error {
	if bg, ok := s.cfg.Executor.(BackgroundExecutor); ok {
		return bg.StopTask(id)
	}
	found := s.tasks.find(id)
	if found == nil {
		return fmt.Errorf("%w: %s", errUnknownTask, id)
	}
	found.stop()
	return nil
}

// stop ends t's process group unless it already ended. Concurrent callers wait
// for the single stop to finish, and once t.done closes no signal is ever sent
// to the old PID again. Both post-SIGKILL waits are bounded so an unkillable
// or unreaped descendant cannot hang Close or StopTask forever.
func (t *task) stop() {
	select {
	case <-t.done:
		return
	default:
	}
	t.stopOnce.Do(func() {
		select {
		case <-t.done:
		default:
			stopGroup(t.info.PID, t.cmdDone)
			close(t.abandon)
		}
	})
	drain := time.NewTimer(killGrace)
	defer drain.Stop()
	select {
	case <-t.done:
	case <-drain.C:
		// [LIVENESS] an unkillable or unreaped descendant cannot hang Close or StopTask forever.
	}
}

// Close stops every background task and waits for them, and for the commands
// of canceled calls to end. If Executor implements io.Closer, Close closes it
// too. The Sandbox starts no background task after it.
func (s *Sandbox) Close() error {
	s.tasks.close()
	if closer, ok := s.cfg.Executor.(io.Closer); ok {
		return errors.Join(closer.Close())
	}
	return nil
}
