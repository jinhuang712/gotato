package window

import (
	"context"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// taskList is the Daemon's background tasks, newest first.
type taskList struct {
	*mirror[[]contract.TaskInfo]

	convs *conversations
	// problem says what the last stop could not do.
	problem *ui.Signal[string]
}

func newTaskList(d *daemon, convs *conversations, problem *ui.Signal[string]) *taskList {
	// [LIMITATION] a list that could not be read stays as it was, and is asked for again with the next notice.
	tasks := newMirror(d, always(Backend.Tasks), func(error) {})
	return &taskList{mirror: tasks, convs: convs, problem: problem}
}

// running is how many tasks of a conversation run. A binding that calls it
// follows the Daemon's tasks.
func (l *taskList) running(session string) int {
	running := 0
	for _, t := range l.Get() {
		if t.Session == session && t.Running {
			running++
		}
	}
	return running
}

// here is the tasks of the open conversation, in the order a card lists them.
// A binding that calls it follows both.
func (l *taskList) here() []contract.TaskInfo { return tasksOf(l.Get(), l.convs.currentID()) }

// stop stops a task.
func (l *taskList) stop(id string) {
	l.change(change[[]contract.TaskInfo]{key: id, send: func(daemon Backend, ctx context.Context) error {
		return daemon.StopTask(ctx, id)
	}}, func(err error) {
		if err != nil {
			l.problem.Set(problemOf("The background task could not be stopped", err))
		}
	})
}
