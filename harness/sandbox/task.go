package sandbox

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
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

// startTask starts command in ws as a background task of session.
func (s *Sandbox) startTask(session models.SessionID, ws, command string) models.ToolResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	// [LIVENESS] a closed Sandbox starts no task that nothing would stop.
	if s.closed {
		return failedResult("Background tasks are not available: the sandbox is closed.", nil)
	}
	id, err := newTaskID()
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot start the background task: %v.", err), nil)
	}
	scratch, err := s.MakeScratchpad(session)
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot create the task log: %v.", err), nil)
	}
	log := filepath.Join(scratch, id+".log")
	f, err := os.Create(log)
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot create the task log: %v.", err), nil)
	}
	cmd := s.command(ws, scratch, command)
	cmd.Stdout, cmd.Stderr = f, f
	err = cmd.Start()
	_ = f.Close()
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot start the background task: %v.", err), nil)
	}
	t := &task{
		cmdDone: make(chan struct{}),
		abandon: make(chan struct{}),
		done:    make(chan struct{}),
		info: Task{
			ID: id, Session: session, Command: command, PID: cmd.Process.Pid, Log: log, StartedAt: time.Now(), Running: true,
		},
	}
	s.tasks = append(s.tasks, t)
	go func() {
		_ = cmd.Wait()
		code := exitCode(cmd)
		close(t.cmdDone)
		// [LIVENESS] keep the task alive while descendants still occupy its
		// process group, so StopTask/Close can terminate them without risking
		// signaling a reused PID after the group has emptied, unless stop
		// abandons an unkillable group past the SIGKILL drain deadline.
		waitGroupGone(t.info.PID, t.abandon)
		s.mu.Lock()
		t.info.Running, t.info.EndedAt, t.info.ExitCode = false, time.Now(), code
		s.mu.Unlock()
		close(t.done)
	}()
	pid := strconv.Itoa(t.info.PID)
	text := fmt.Sprintf("Started background task %s (pid %s). Output: %s. Stop it with: %s", id, pid, log, stopHint(s.system, pid))
	return okResult(text, map[string]string{contract.MetaTaskID: id, contract.MetaPID: pid, contract.MetaLog: log})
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
	s.mu.Lock()
	defer s.mu.Unlock()
	tasks := make([]Task, 0, len(s.tasks))
	for _, t := range slices.Backward(s.tasks) {
		tasks = append(tasks, t.info)
	}
	return tasks
}

// Running returns how many background tasks still run.
func (s *Sandbox) Running() int {
	if bg, ok := s.cfg.Executor.(BackgroundExecutor); ok {
		return bg.Running()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, t := range s.tasks {
		if t.info.Running {
			n++
		}
	}
	return n
}

// StopTask stops the background task id and waits for it to end. A task that
// already ended is left as it is.
func (s *Sandbox) StopTask(id string) error {
	if bg, ok := s.cfg.Executor.(BackgroundExecutor); ok {
		return bg.StopTask(id)
	}
	s.mu.Lock()
	var found *task
	for _, t := range s.tasks {
		if t.info.ID == id {
			found = t
		}
	}
	s.mu.Unlock()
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
	s.mu.Lock()
	s.closed = true
	tasks := slices.Clone(s.tasks)
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, t := range tasks {
		wg.Go(t.stop)
	}
	wg.Wait()
	s.starting.Wait()
	s.stopping.Wait()
	if closer, ok := s.cfg.Executor.(io.Closer); ok {
		return errors.Join(closer.Close())
	}
	return nil
}
