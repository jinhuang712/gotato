package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/processgroup"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// startTask starts command as a background task and returns its ID.
func startTask(t *testing.T, s *Sandbox, command string) string {
	t.Helper()
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: command, Background: true})
	wantStatus(t, r, models.ToolResultStatusOK)
	id, pid, log := r.Metadata[contract.MetaTaskID], r.Metadata[contract.MetaPID], r.Metadata[contract.MetaLog]
	want := fmt.Sprintf("Started background task %s (pid %s). Output: %s. Stop it with: %s", id, pid, log, processgroup.StopCommand(s.Tasks()[0].PID))
	if textOf(r) != want {
		t.Fatalf("text = %q, want %q", textOf(r), want)
	}
	return id
}

// A background task shows in Tasks, writes its log, and stops on StopTask.
func TestBackgroundTaskStops(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	id := startTask(t, s, "echo hello; sleep 60")
	tasks := s.Tasks()
	if len(tasks) != 1 || tasks[0].ID != id || !tasks[0].Running || tasks[0].Session != string(testSession) || s.Running() != 1 {
		t.Fatalf("tasks = %+v", tasks)
	}
	testkit.Eventually(t, "the log", func() bool {
		b, _ := os.ReadFile(tasks[0].Log)
		return strings.Contains(string(b), "hello")
	})
	if err := s.StopTask(id); err != nil {
		t.Fatalf("StopTask: %v", err)
	}
	if s.Running() != 0 {
		t.Fatal("task still running")
	}
	got := s.Tasks()[0]
	if got.Running || got.EndedAt.IsZero() {
		t.Fatalf("task = %+v", got)
	}
	if err := s.StopTask("nope"); err == nil {
		t.Fatal("StopTask of an unknown task succeeded")
	}
}

// Tasks lists the newest first, a task that exits records its code, and
// Close stops the rest.
func TestBackgroundTasksClose(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	first := startTask(t, s, "exit 4")
	second := startTask(t, s, "sleep 60")
	third := startTask(t, s, "sleep 60")
	tasks := s.Tasks()
	if len(tasks) != 3 || tasks[0].ID != third || tasks[1].ID != second || tasks[2].ID != first {
		t.Fatalf("order = %+v", tasks)
	}
	testkit.Eventually(t, "the first task to end", func() bool { return s.Running() == 2 })
	if code := s.Tasks()[2].ExitCode; code != 4 {
		t.Fatalf("exit code = %d", code)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if s.Running() != 0 {
		t.Fatal("Close left tasks running")
	}
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "true", Background: true})
	wantStatus(t, r, models.ToolResultStatusFailed)
}

// lasting are processes that no signal ends while held is set, such as those of
// another person or in a call of the system that does not return.
type lasting struct {
	*processgroup.Group

	held atomic.Bool
}

func (l *lasting) Stop() bool { return !l.held.Load() && l.Group.Stop() }

// A task that does not end is not said to have: it stays in the list, and the
// Scratchpad it writes to stays with it.
func TestATaskThatDoesNotEndKeepsItsScratchpad(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	scratch, err := s.MakeScratchpad(testSession)
	if err != nil {
		t.Fatal(err)
	}
	shell, ok := s.backend.background.(*localShell)
	if !ok {
		t.Fatalf("the background tasks run in a %T, want a *localShell", s.backend.background)
	}
	info, log, err := shell.newTask(testSession, "sleep 60", scratch)
	if err != nil {
		t.Fatal(err)
	}
	group, err := processgroup.Start(exec.Command("sleep", "60"))
	if err != nil {
		t.Fatal(err)
	}
	processes := &lasting{Group: group}
	processes.held.Store(true)
	shell.tasks.add(info, processes, log)
	if err := s.Forget(testSession); !models.IsCode(err, models.CodeInvalidState) {
		t.Errorf("Forget = %v though a process of the task is left, want it refused as invalid_state", err)
	}
	if _, err := os.Stat(info.Log); err != nil || s.Running() != 1 {
		t.Errorf("the log is gone (%v) or the task is, %d run", err, s.Running())
	}
	processes.held.Store(false)
	if err := s.StopTask(info.ID); err != nil {
		t.Errorf("StopTask once it can end: %v", err)
	}
	if err := s.Forget(testSession); err != nil || len(s.Tasks()) != 0 {
		t.Errorf("Forget = %v with %d tasks left", err, len(s.Tasks()))
	}
}
