package window

import (
	"reflect"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A task is running, done with code 0, stopped when a signal that someone
// sends ended it, and failed with any other code.
func TestTaskStates(t *testing.T) {
	for _, c := range []struct {
		task contract.TaskInfo
		want taskState
	}{
		{contract.TaskInfo{Running: true}, taskRuns},
		{contract.TaskInfo{Running: true, ExitCode: 1}, taskRuns},
		{contract.TaskInfo{}, taskDone},
		{contract.TaskInfo{ExitCode: 130}, taskStopped},
		{contract.TaskInfo{ExitCode: 137}, taskStopped},
		{contract.TaskInfo{ExitCode: 143}, taskStopped},
		{contract.TaskInfo{ExitCode: 1}, taskFailed},
		{contract.TaskInfo{ExitCode: 2}, taskFailed},
		{contract.TaskInfo{ExitCode: 127}, taskFailed},
		{contract.TaskInfo{ExitCode: 128}, taskFailed},
		{contract.TaskInfo{ExitCode: 139}, taskFailed},
		{contract.TaskInfo{ExitCode: 255}, taskFailed},
	} {
		if got := taskStateOf(c.task); got != c.want {
			t.Errorf("a task that runs: %v, ends with code %d, is in state %s, want %s", c.task.Running, c.task.ExitCode, taskWords[got], taskWords[c.want])
		}
	}
}

// The tasks of a conversation stand with the running ones first, the one that
// started first on top, and then the ended ones, the last to end on top. Those
// of another conversation are left out.
func TestTasksOrder(t *testing.T) {
	ago := func(d time.Duration) time.Time { return fixedNow.Add(-d) }
	all := []contract.TaskInfo{
		{ID: "ended-old", Session: "s1", StartedAt: ago(time.Hour), EndedAt: ago(50 * time.Minute)},
		{ID: "other", Session: "s2", Running: true, StartedAt: ago(time.Hour)},
		{ID: "run-new", Session: "s1", Running: true, StartedAt: ago(time.Minute)},
		{ID: "ended-new", Session: "s1", StartedAt: ago(30 * time.Minute), EndedAt: ago(5 * time.Minute), ExitCode: 1},
		{ID: "run-old", Session: "s1", Running: true, StartedAt: ago(10 * time.Minute)},
	}
	var got []string
	for _, task := range tasksOf(all, "s1") {
		got = append(got, task.ID)
	}
	if want := []string{"run-old", "run-new", "ended-new", "ended-old"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the tasks stand as %q, want %q", got, want)
	}
	if all[0].ID != "ended-old" {
		t.Error("ordering the tasks moved those the Daemon listed")
	}
}

// The states are counted in the order a card lists them, and one with no task
// is left out.
func TestTaskSum(t *testing.T) {
	sum := sumOf([]contract.TaskInfo{{Running: true}, {Running: true}, {ExitCode: 1}, {}, {ExitCode: 143}, {ExitCode: 143}})
	if want := (taskSum{2, 1, 2, 1}); sum != want {
		t.Errorf("the sum is %v, want %v", sum, want)
	}
	if got, want := wordsOf(sum.tallies([taskStates]s.Color{})), "2 running, 1 done, 2 stopped, 1 failed"; got != want {
		t.Errorf("the sum reads %q, want %q", got, want)
	}
	if got, want := wordsOf(taskSum{2, 0, 0, 1}.tallies([taskStates]s.Color{})), "2 running, 1 failed"; got != want {
		t.Errorf("the sum reads %q, want %q", got, want)
	}
	if sum.total() != 6 {
		t.Errorf("the total is %d, want 6", sum.total())
	}
}

// The medium card lists the tasks that run, at most three, and with none
// running the one that ended last.
func TestMediumTasks(t *testing.T) {
	run := func(id string) contract.TaskInfo { return contract.TaskInfo{ID: id, Running: true} }
	ended := func(id string) contract.TaskInfo { return contract.TaskInfo{ID: id} }
	ids := func(tasks []contract.TaskInfo) (out []string) {
		for _, task := range tasks {
			out = append(out, task.ID)
		}
		return out
	}
	for name, c := range map[string]struct {
		tasks []contract.TaskInfo
		want  []string
	}{
		"none":         {nil, nil},
		"one running":  {[]contract.TaskInfo{run("a"), ended("b")}, []string{"a"}},
		"five running": {[]contract.TaskInfo{run("a"), run("b"), run("c"), run("d"), run("e")}, []string{"a", "b", "c"}},
		"none running": {[]contract.TaskInfo{ended("a"), ended("b")}, []string{"a"}},
	} {
		if got := ids(mediumTasks(c.tasks)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: the medium card lists %q, want %q", name, got, c.want)
		}
	}
}

// A task that took less than a second took "0s".
func TestTook(t *testing.T) {
	for d, want := range map[time.Duration]string{-time.Second: "0s", 0: "0s", 400 * time.Millisecond: "0s", 4 * time.Second: "4s", 3 * time.Hour: "3h 00m"} {
		if got := took(d); got != want {
			t.Errorf("took(%v) = %q, want %q", d, got, want)
		}
	}
}
