package contract

import "time"

const (
	// CodeOutputGone is the code of the error for the output of a task whose
	// log was removed.
	CodeOutputGone = "output_gone"
	// CodeOutputUnavailable is the code of the error for the output of a task
	// whose execution backend does not give it.
	CodeOutputUnavailable = "output_unavailable"
)

// MaxTaskOutputBytes is the most bytes of a task's output one TaskOutput covers.
const MaxTaskOutputBytes = 256 << 10

// SignalExitBase is added to the number of a signal to give the exit code of a
// command that the signal ended, as a shell does.
const SignalExitBase = 128

// TaskInfo is one background task.
type TaskInfo struct {
	ID        string    `json:"id"`
	Session   string    `json:"session"`
	Command   string    `json:"command"`
	PID       int       `json:"pid"`
	Log       string    `json:"log"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
	Running   bool      `json:"running"`
	// ExitCode is how a task that ended did: the code of its command,
	// SignalExitBase and the signal's number for one a signal ended, and -1 for
	// one that could not be waited for.
	ExitCode int `json:"exit_code"`
}

// TaskList is the answer of GET RouteTasks, newest first.
type TaskList struct {
	Tasks []TaskInfo `json:"tasks"`
}

// TaskOutput is a piece of what a background task wrote. It never splits a
// rune, and a byte that is not UTF-8 is U+FFFD in Text.
type TaskOutput struct {
	Text string `json:"text"`
	// From and Next are the range of bytes that Text stands for. The output
	// goes on at Next.
	From int64 `json:"from"`
	Next int64 `json:"next"`
	// Size is how many bytes the task wrote so far.
	Size int64 `json:"size"`
	// Running is true until the task ends, and ExitCode is its exit code then.
	// The output of a task that ended is whole.
	Running  bool `json:"running"`
	ExitCode int  `json:"exit_code"`
}
