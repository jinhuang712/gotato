package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	// killGrace is how long a stopped group has between SIGTERM and SIGKILL,
	// where the system has signals.
	killGrace = 2 * time.Second
	// pipeGrace is how long a command's output is still read after the shell
	// exits, while a process it left behind holds the output open.
	pipeGrace = time.Second
	// signalExitBase is added to a signal's number to give the exit code of a
	// command it ended, as a shell does.
	signalExitBase = 128
	// taskIDBytes is how many random bytes name a background task.
	taskIDBytes = 4
)

// localShell is the Executor of this machine: its shell, with the commands and
// the background tasks in process groups of their own.
type localShell struct {
	// shell is the path of the shell.
	shell string
	// commandDir is Config.CommandDir, and folders is Config.Folders.
	commandDir string
	folders    func(workspace string) []string
	// trackLimit is the most files of one folder whose changes a command
	// tracks.
	trackLimit int
	tasks      taskTable
}

var (
	_ Executor           = (*localShell)(nil)
	_ BackgroundExecutor = (*localShell)(nil)
	_ TaskOutputReader   = (*localShell)(nil)
	_ io.Closer          = (*localShell)(nil)
)

func newLocalShell(cfg Config) *localShell {
	return &localShell{shell: findShell(), commandDir: cfg.CommandDir, folders: cfg.Folders, trackLimit: trackLimit}
}

// findShell returns bash, or sh when no bash is found.
func findShell() string {
	if path, err := exec.LookPath("bash"); err == nil {
		return path
	}
	return "sh"
}

// SharesFiles implements Executor.
func (l *localShell) SharesFiles() bool { return true }

// command builds the shell command that runs line in ws, in its own process
// group, with the Daemon's environment, the path of the Scratchpad and no
// stdin.
func (l *localShell) command(ws, scratch, line string) *exec.Cmd {
	cmd := exec.Command(l.shell, "-c", line)
	cmd.Dir = ws
	// [CONTRACT] Environ, not os.Environ, so that PWD names the workspace and not the Daemon's own folder.
	cmd.Env = append(cmd.Environ(), contract.ScratchpadEnv+"="+scratch)
	if l.commandDir != "" {
		cmd.Env = append(cmd.Env, "PATH="+os.Getenv("PATH")+string(os.PathListSeparator)+l.commandDir)
	}
	cmd.SysProcAttr = groupAttr()
	return cmd
}

// Run implements Executor. Its result names the files the command changed in
// the workspace and in the folders a named Workspace binds.
func (l *localShell) Run(ctx context.Context, req ExecRequest, out io.Writer) (ExecResult, error) {
	cmd := l.command(req.Workspace, req.Scratchpad, req.Command)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = pipeGrace
	watched := watchFolders(l.watchedFolders(req.Workspace), l.trackLimit)
	if err := cmd.Start(); err != nil {
		return ExecResult{}, err
	}
	timedOut, err := l.wait(ctx, cmd, req.Timeout)
	if err != nil {
		// [LIMITATION] the changed files are left out: the command may still be ending, and a walk of a large folder would not fit in the runtime's grace.
		return ExecResult{}, err
	}
	res := ExecResult{TimedOut: timedOut, Changed: watched.changed()}
	if !timedOut {
		res.ExitCode = exitCode(cmd)
	}
	return res, nil
}

// watchedFolders are the folders to walk for a command in ws: the workspace and
// the folders bound to it.
func (l *localShell) watchedFolders(ws string) []folder {
	paths := []string{ws}
	if l.folders != nil {
		for _, dir := range l.folders(ws) {
			if abs, err := filepath.Abs(dir); err == nil {
				paths = append(paths, abs)
			}
		}
	}
	return distinctFolders(paths)
}

// wait waits until cmd exits or its timeout passes, which it reports, or until
// ctx ends. A canceled command may still be ending when it returns.
func (l *localShell) wait(ctx context.Context, cmd *exec.Cmd, timeout time.Duration) (timedOut bool, err error) {
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return false, nil
	case <-ctx.Done():
		l.tasks.stopInBackground(cmd.Process.Pid, done)
		return false, ctx.Err()
	case <-timer.C:
		stopGroup(cmd.Process.Pid, done)
		return true, nil
	}
}

// exitCode is the exit code of a command that ended, 128 plus the signal for
// one a signal ended. It is -1 for one that could not be waited for.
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

// StartBackground implements BackgroundExecutor. The task's output goes to a
// log in the Scratchpad.
func (l *localShell) StartBackground(session models.SessionID, workspace, scratchpad, command string) (BackgroundStart, error) {
	id := newTaskID()
	log := filepath.Join(scratchpad, id+".log")
	f, err := os.Create(log)
	if err != nil {
		return BackgroundStart{}, fmt.Errorf("create the task log: %w", err)
	}
	cmd := l.command(workspace, scratchpad, command)
	cmd.Stdout, cmd.Stderr = f, f
	err = cmd.Start()
	_ = f.Close()
	if err != nil {
		_ = os.Remove(log)
		return BackgroundStart{}, err
	}
	pid := cmd.Process.Pid
	l.tasks.follow(contract.TaskInfo{
		ID: id, Session: string(session), Command: command, PID: pid, Log: log, StartedAt: time.Now(), Running: true,
	}, cmd)
	return BackgroundStart{ID: id, PID: pid, Log: log, StopHint: stopHint(strconv.Itoa(pid))}, nil
}

// newTaskID returns a fresh random task ID.
func newTaskID() string {
	b := make([]byte, taskIDBytes)
	_, _ = rand.Read(b)
	return "task-" + hex.EncodeToString(b)
}

// Tasks implements BackgroundExecutor.
func (l *localShell) Tasks() []contract.TaskInfo { return l.tasks.all() }

// StopTask implements BackgroundExecutor. A task that already ended is left as
// it is.
func (l *localShell) StopTask(id string) error {
	t := l.tasks.find(id)
	if t == nil {
		return fmt.Errorf("%w: %s", errUnknownTask, id)
	}
	t.stop()
	return nil
}

// ForgetSession implements BackgroundExecutor.
func (l *localShell) ForgetSession(session models.SessionID) error {
	l.tasks.forget(string(session))
	return nil
}

// ReadTaskOutput implements TaskOutputReader.
func (l *localShell) ReadTaskOutput(_ context.Context, id string, from int64, limit int) (TaskBytes, error) {
	t := l.tasks.find(id)
	if t == nil {
		return TaskBytes{}, fmt.Errorf("%w: %s", errUnknownTask, id)
	}
	return readLog(t.info.Log, from, limit)
}

// Close stops every background task and waits for them, and for the commands
// of canceled calls to end.
func (l *localShell) Close() error {
	l.tasks.close()
	return nil
}
