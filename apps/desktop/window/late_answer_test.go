package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A list of tasks that was asked for before a task was stopped does not bring
// the task back, however late it comes.
func TestAnOldListBringsNoStoppedTaskBack(t *testing.T) {
	r := newLateRig(t, &fakeDaemon{tasks: []contract.TaskInfo{{ID: "t1", Session: "s1", Running: true}}})
	r.app.tasks.reload()
	old := <-r.posts
	r.daemon.count(func() int { r.daemon.tasks = nil; return 0 })
	r.app.tasks.stop("t1")
	r.take(func() bool { return r.app.tasks.Peek() != nil })
	old()
	if left := r.app.tasks.Peek(); len(left) != 0 {
		t.Errorf("the window lists %+v after the stop", left)
	}
}
