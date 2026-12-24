package sandbox

import (
	"fmt"
	"os"
	"strings"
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
