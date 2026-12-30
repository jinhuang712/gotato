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
	// commandDir is Config.CommandDir.
	commandDir string
	// work tells which changes of a command are named.
	work work
	// track tells the files that a command changed.
	track tracker
	// logLimit is the most bytes the log of a background task takes.
	logLimit int
	// lastWords is how long a canceled call waits for the end of its output.
	lastWords time.Duration
	tasks     taskTable
}

var (
	_ Executor           = (*localShell)(nil)
	_ BackgroundExecutor = (*localShell)(nil)
	_ TaskOutputReader   = (*localShell)(nil)
	_ io.Closer          = (*localShell)(nil)
)

func newLocalShell(cfg Config) *localShell {
	return &localShell{shell: findShell(), commandDir: cfg.CommandDir, work: workOf(cfg), track: tracker{limit: trackLimit}, logLimit: maxSavedOutputBytes, lastWords: lastWords}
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
	folders := l.work.folders(req.Workspace)
	skip := func(dir string) bool { return l.work.leavesOut(dir, func() []string { return folders }) }
	watched := l.track.watch(folders, skip)
	f, err := l.start(req, out)
	if err != nil {
		return ExecResult{}, err
	}
	res, err := f.wait(ctx)
	if err != nil {
		// [LIMITATION] the changed files are left out: the command may still be ending, and a walk of a large folder would not fit in the runtime's grace.
		return ExecResult{}, err
	}
	res.Changed = watched.changed()
	return res, nil
}

// StartBackground implements BackgroundExecutor. The task's output goes to a
// log in the Scratchpad.
//
// [LIMITATION] the task prints to the Daemon, which writes the log: Close ends the task, and one that a killed Daemon leaves goes on without a log until its next line, which may end it.
func (l *localShell) StartBackground(session models.SessionID, workspace, scratchpad, command string) (BackgroundStart, error) {
	info, log, err := l.newTask(session, command, scratchpad)
	if err != nil {
		return BackgroundStart{}, err
	}
	cmd := l.command(workspace, scratchpad, command)
	cmd.Stdout, cmd.Stderr = log, log
	group, err := processgroup.Start(cmd)
	if err == nil {
		if l.tasks.add(info, group, log) {
			return startOf(info, group), nil
		}
		group.Stop()
		group.Drain()
		err = errClosed
	}
	log.discard()
	return BackgroundStart{}, err
}

// newTask returns a task of session with a fresh ID, and its log, which it
// creates in scratchpad. A task whose log cannot be created names none.
func (l *localShell) newTask(session models.SessionID, command, scratchpad string) (contract.TaskInfo, *taskLog, error) {
	random := make([]byte, taskIDBytes)
	_, _ = rand.Read(random)
	info := contract.TaskInfo{ID: "task-" + hex.EncodeToString(random), Session: string(session), Command: command, StartedAt: time.Now()}
	file, err := os.Create(filepath.Join(scratchpad, info.ID+".log"))
	if err != nil {
		return info, nil, fmt.Errorf("create the task log: %w", err)
	}
	info.Log = file.Name()
	return info, &taskLog{file: file, limit: l.logLimit}, nil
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
