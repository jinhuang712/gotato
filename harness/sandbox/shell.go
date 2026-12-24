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
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/processgroup"
	"github.com/jinhuang712/gotato/models"
)

// taskIDBytes is how many random bytes name a background task.
const taskIDBytes = 4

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
func (*localShell) SharesFiles() bool { return true }

// command builds the shell command that runs line in ws, with the Daemon's environment, the path of the Scratchpad and no
// stdin.
func (l *localShell) command(ws, scratch, line string) *exec.Cmd {
	cmd := exec.Command(l.shell, "-c", line)
	cmd.Dir = ws
	// [CONTRACT] Environ, not os.Environ, so that PWD names the workspace and not the Daemon's own folder.
	cmd.Env = append(cmd.Environ(), contract.ScratchpadEnv+"="+scratch)
	if l.commandDir != "" {
		cmd.Env = append(cmd.Env, "PATH="+os.Getenv("PATH")+string(os.PathListSeparator)+l.commandDir)
	}
	return cmd
}

// Run implements Executor. Its result names the files the command changed in
// the workspace and in the folders a named Workspace binds.
func (l *localShell) Run(ctx context.Context, req ExecRequest, out io.Writer) (ExecResult, error) {
	watched := watchFolders(l.watchedFolders(req.Workspace), l.trackLimit)
	f, err := l.start(req, out)
	if err != nil {
		return ExecResult{}, err
	}
	timedOut, err := f.wait(ctx)
	res := ExecResult{TimedOut: timedOut}
	if err == nil && !timedOut {
		res.ExitCode = f.group.ExitCode()
		res.Left, err = f.settle(ctx)
	}
	if err != nil {
		// [LIMITATION] the changed files are left out: the command may still be ending, and a walk of a large folder would not fit in the runtime's grace.
		return ExecResult{}, err
	}
	res.Changed = watched.changed()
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

// StartBackground implements BackgroundExecutor. The task's output goes to a
// log in the Scratchpad.
func (l *localShell) StartBackground(session models.SessionID, workspace, scratchpad, command string) (BackgroundStart, error) {
	info, log, err := newTask(session, command, scratchpad)
	if err != nil {
		return BackgroundStart{}, err
	}
	cmd := l.command(workspace, scratchpad, command)
	cmd.Stdout, cmd.Stderr = log, log
	group, err := processgroup.Start(cmd)
	_ = log.Close()
	if err == nil && !l.tasks.add(info, group) {
		group.Stop()
		err = errClosed
	}
	if err != nil {
		_ = os.Remove(info.Log)
		return BackgroundStart{}, err
	}
	return startOf(info, group), nil
}

// newTask returns a task of session with a fresh ID, and its log, which it
// creates in scratchpad. A task whose log cannot be created names none.
func newTask(session models.SessionID, command, scratchpad string) (contract.TaskInfo, *os.File, error) {
	random := make([]byte, taskIDBytes)
	_, _ = rand.Read(random)
	info := contract.TaskInfo{ID: "task-" + hex.EncodeToString(random), Session: string(session), Command: command, StartedAt: time.Now()}
	log, err := os.Create(filepath.Join(scratchpad, info.ID+".log"))
	if err != nil {
		return info, nil, fmt.Errorf("create the task log: %w", err)
	}
	info.Log = log.Name()
	return info, log, nil
}

// startOf is what the model is told of the task info, whose processes are group.
func startOf(info contract.TaskInfo, group *processgroup.Group) BackgroundStart {
	return BackgroundStart{ID: info.ID, PID: group.PID(), Log: info.Log, StopHint: processgroup.StopCommand(group.PID())}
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
	return t.stop()
}

// ForgetSession implements BackgroundExecutor.
func (l *localShell) ForgetSession(session models.SessionID) error {
	return l.tasks.forget(string(session))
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
	return l.tasks.close()
}
