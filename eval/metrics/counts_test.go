package metrics_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/eval/trace"
)

// taskWithCounts writes a task whose task.json names the given counts, and
// loads it.
func taskWithCounts(t *testing.T, counts string) task.Task {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "t")
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec := `{"id":"t","purpose":"p","suites":["s"],"limit_seconds":1,"prompts":["go"],"counts":` + counts + `}`
	if err := os.WriteFile(filepath.Join(dir, "task.json"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "check.sh"), []byte("exit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tk, err := task.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

// A count takes the calls of its tool whose raw arguments match its pattern
// and whose status is its own, "refused" being a call that never ran.
func TestCountsMatchToolArgumentsAndStatus(t *testing.T) {
	tk := taskWithCounts(t, `[
		{"name":"edits","tool":"edit"},
		{"name":"refused","tool":"edit","status":"refused"},
		{"name":"scratch","args":"GOTATO_SCRATCHPAD"},
		{"name":"failed_bash","tool":"bash","status":"failed"}
	]`)
	no, yes := false, true
	calls := []trace.Call{
		{Tool: "edit", Status: trace.StatusFailed, Executed: &no, Arguments: `{}`},
		{Tool: "edit", Status: trace.StatusOK, Executed: &yes, Arguments: `{}`},
		{Tool: "bash", Status: trace.StatusFailed, Executed: &yes, Arguments: `{"command":"ls $GOTATO_SCRATCHPAD"}`},
	}
	got := metrics.Counts(calls, tk.Counts)
	want := map[string]int{"edits": 2, "refused": 1, "scratch": 1, "failed_bash": 1}
	for name, n := range want {
		if got[name] != n {
			t.Errorf("%s = %d, want %d", name, got[name], n)
		}
	}
}
