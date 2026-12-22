package window

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The states of a background task, in the order a card lists them.
const (
	taskRuns = iota
	taskDone
	taskStopped
	taskFailed
	taskStates
)

// taskWords name the states of a task.
var taskWords = [taskStates]string{"running", "done", "stopped", "failed"}

// taskRing is the ring that frames the icon of every state of a task.
const taskRing = `<circle cx="8" cy="8" r="5.7"/>`

// taskIcons are the icons of the states of a task.
var taskIcons = [taskStates]*ui.SVG{
	icon(taskRing + `<path d="M6.8 5.8v4.4L10.3 8z" fill="currentColor" stroke-width="0.8"/>`),
	icon(taskRing + `<path d="m5.7 8.2 1.6 1.6 3-3.4"/>`),
	icon(taskRing + `<rect x="6.3" y="6.3" width="3.4" height="3.4" rx="0.7" fill="currentColor" stroke="none"/>`),
	icon(taskRing + `<path d="M8 5.2v3.4M8 10.7v.1"/>`),
}

// signalBase is the exit code of a process that a signal ended, with the
// signal's number added.
const signalBase = 128

// stopSignals are the signals that someone sends to end a process: interrupt,
// kill and terminate.
var stopSignals = []int{2, 9, 15}

// taskStateOf is the state of a task: running, done with code 0, stopped when a
// signal that someone sends ended it, and failed with any other code.
func taskStateOf(t contract.TaskInfo) int {
	switch {
	case t.Running:
		return taskRuns
	case t.ExitCode == 0:
		return taskDone
	case slices.Contains(stopSignals, t.ExitCode-signalBase):
		return taskStopped
	default:
		return taskFailed
	}
}

// tasksRunning is how many background tasks of a conversation run. A binding
// that calls it follows the Daemon's tasks.
func (a *App) tasksRunning(session string) int {
	running := 0
	for _, t := range a.tasks.Get() {
		if t.Session == session && t.Running {
			running++
		}
	}
	return running
}

// tasksOf are the tasks of a conversation, running ones first with the one that
// started first on top, and then the ended ones with the last to end on top.
func tasksOf(all []contract.TaskInfo, session string) []contract.TaskInfo {
	mine := slices.DeleteFunc(slices.Clone(all), func(t contract.TaskInfo) bool { return t.Session != session })
	slices.SortStableFunc(mine, func(x, y contract.TaskInfo) int {
		switch {
		case x.Running && !y.Running:
			return -1
		case y.Running && !x.Running:
			return 1
		case x.Running:
			return x.StartedAt.Compare(y.StartedAt)
		default:
			return y.EndedAt.Compare(x.EndedAt)
		}
	})
	return mine
}

// taskSum counts the tasks in each state.
type taskSum [taskStates]int

// sumOf counts tasks by their state.
func sumOf(tasks []contract.TaskInfo) taskSum {
	var out taskSum
	for _, t := range tasks {
		out[taskStateOf(t)]++
	}
	return out
}

// tallies counts the states that a task is in, in the color inks gives each.
func (c taskSum) tallies(inks [taskStates]s.Color) []tally {
	var out []tally
	for state, n := range c {
		if n > 0 {
			out = append(out, tally{taskIcons[state], inks[state], n, taskWords[state]})
		}
	}
	return out
}

// total counts the tasks of every state.
func (c taskSum) total() int {
	n := 0
	for _, each := range c {
		n += each
	}
	return n
}

// words says every state a task is in, "2 running, 1 failed".
func (c taskSum) words() string { return wordsOf(c.tallies([taskStates]s.Color{})) }

// followTasks keeps the tasks of the open conversation, so that the cards read
// them again as they change. A task that stays in view after the person went
// back in the conversation is still one the Daemon lists.
func (a *App) followTasks() {
	a.tasksHere = ui.NewMemoFunc(func() []contract.TaskInfo { return tasksOf(a.tasks.Get(), a.convID()) }, slices.Equal)
}

// everySecond is the window's clock, set once a second for as long as the
// component calling it lasts: a running task's time counts on by it.
func (a *App) everySecond() ui.Reader[time.Time] {
	c := ui.Current()
	now := ui.NewSignal(a.cfg.Now())
	var cancel func()
	var tick func()
	tick = func() {
		now.Set(a.cfg.Now())
		cancel = c.After(time.Second, tick)
	}
	cancel = c.After(time.Second, tick)
	ui.OnCleanup(func() { cancel() })
	return now
}

// took writes how long a task ran, and "0s" under a second, which seconds
// writes as nothing.
func took(d time.Duration) string {
	if t := seconds(d); t != "" {
		return t
	}
	return "0s"
}

// taskTime is the time of a task as text: how long it has run, which counts on
// each second, or how long it took.
func (a *App) taskTime(t contract.TaskInfo) func() string {
	if !t.Running {
		text := took(t.EndedAt.Sub(t.StartedAt))
		return func() string { return text }
	}
	now := a.everySecond()
	return func() string { return took(now.Get().Sub(t.StartedAt)) }
}

// reloadTasks asks the Daemon for its background tasks.
func (a *App) reloadTasks() {
	if a.cfg.Backend == nil {
		return
	}
	go func() {
		tasks, err := a.cfg.Backend.Tasks(a.ctx)
		if err != nil {
			return
		}
		a.cfg.Post(func() { a.tasks.Set(tasks) })
	}()
}

// stopTask stops a background task and reads the tasks again.
func (a *App) stopTask(id string) {
	if a.cfg.Backend == nil {
		return
	}
	go func() {
		err := a.cfg.Backend.StopTask(a.ctx, id)
		a.cfg.Post(func() {
			if err != nil {
				a.problem.Set(problemOf("The background task could not be stopped", err))
			}
			a.reloadTasks()
		})
	}()
}
