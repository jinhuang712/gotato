package window

import (
	"context"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// taskList is the Daemon's background tasks, newest first.
type taskList struct {
	*ui.Signal[[]contract.TaskInfo]

	daemon *daemon
	convs  *conversations
	// problem says what the last stop could not do.
	problem *ui.Signal[string]
}

func newTaskList(d *daemon, convs *conversations, problem *ui.Signal[string]) *taskList {
	return &taskList{Signal: ui.NewSignalFunc([]contract.TaskInfo(nil), nil), daemon: d, convs: convs, problem: problem}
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

// reload asks the Daemon for its tasks.
func (l *taskList) reload() {
	if l.daemon.Backend == nil {
		return
	}
	ask(l.daemon, l.daemon.Tasks, func(tasks []contract.TaskInfo, err error) {
		if err == nil {
			l.Set(tasks)
		}
	})
}

// stop stops a task and reads them all again.
func (l *taskList) stop(id string) {
	if l.daemon.Backend == nil {
		return
	}
	tell(l.daemon, func(ctx context.Context) error {
		return l.daemon.StopTask(ctx, id)
	}, func(err error) {
		if err != nil {
			l.problem.Set(problemOf("The background task could not be stopped", err))
		}
		l.reload()
	})
}
