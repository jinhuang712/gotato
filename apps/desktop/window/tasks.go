package window

import (
	"slices"
	"syscall"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// taskState is how a background task stands, in the order a card lists them.
type taskState int

const (
	taskRuns taskState = iota
	taskDone
	taskStopped
	taskFailed
	taskStates
)

// taskWords name the states of a task.
var taskWords = [taskStates]string{taskRuns: "running", taskDone: "done", taskStopped: "stopped", taskFailed: "failed"}

// taskIcons are the icons of the states of a task, each in the same ring.
var taskIcons = [taskStates]*ui.SVG{
	taskRuns:    icon(`<circle cx="8" cy="8" r="5.6"/><path d="M6.8 5.8v4.4L10.3 8z" fill="currentColor" stroke-width="0.8"/>`),
	taskDone:    iconDone,
	taskStopped: iconHalted,
	taskFailed:  iconAlert,
}

// signalBase is the exit code of a process that a signal ended, with the
// signal's number added.
const signalBase = 128

// stopSignals are the signals that someone sends to end a process.
var stopSignals = []syscall.Signal{syscall.SIGINT, syscall.SIGKILL, syscall.SIGTERM}

// taskStateOf is the state of a task: running, done with code 0, stopped when a
// signal that someone sends ended it, and failed with any other code.
func taskStateOf(t contract.TaskInfo) taskState {
	switch {
	case t.Running:
		return taskRuns
	case t.ExitCode == 0:
		return taskDone
	case slices.Contains(stopSignals, syscall.Signal(t.ExitCode-signalBase)):
		return taskStopped
	default:
		return taskFailed
	}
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
