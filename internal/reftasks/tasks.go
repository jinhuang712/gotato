package reftasks

import (
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// Task is one task of the reference workload that GOALS.md measures: the
// history a Session starts with, the prompts sent to it, the Tools it offers,
// and a fake Model that plays it the same way every time. Each prompt is one
// Run on the same Session. Package internal/workload drives the tasks through
// a Runner, with the fake Model in CI or a real one in the live run.
type Task struct {
	// Name identifies the task in reports.
	Name string
	// Instruction is the Agent's instruction.
	Instruction string
	// History is committed to the Session before the first prompt.
	History []models.Message
	// Prompts are sent in order, each as one Run on the same Session.
	Prompts []string
	// Tools are the Tools the Agent offers. They keep no state.
	Tools []models.Tool
	// ToolSets are the ToolSets the Agent installs, such as the ones of the
	// tool_search task. They keep no state.
	ToolSets []profile.ToolSet
	// Model plays the task. It keeps no state and no copy of the requests,
	// so one value serves concurrent plays. It is nil for a task that only a
	// real Model plays (LiveLongSession, IdleReturn), whose report has a
	// workload.LiveReport.
	Model models.Model
	// Limits replaces core.DefaultLimits when it is not nil.
	Limits *core.Limits
	// Window is the window, in tokens, the task is played with, 0 for a task
	// that is not about the window. The driver gives the Model that window,
	// so the Runner takes its default ceiling from it. It counts every request
	// to a fake Model against it, and refuses one over it as the provider
	// would (workload.WindowReport). A real Model whose own window is smaller
	// keeps its own.
	Window int
	// Pause is how long the driver leaves the Session idle before the last
	// prompt. A play with a Pause gets a history that starts with text of its
	// own, so no other Session keeps its prompt cache warm.
	Pause time.Duration
	// CompactInPause compacts the Session halfway through the Pause.
	CompactInPause bool
	// Recap turns the Agent's model Recap on for the task (M3).
	Recap bool
	// Check reports whether a play reached the task's goal, from the final
	// text of each Run in order. It holds for any Model that does the task,
	// so the live run uses it too.
	Check func(answers []string) error
}

// ReferenceTasks returns the reference workload: a short lookup, a 10-Turn
// conversation, a tool error and its recovery, a support case the model works
// through in several Turns, a Session with Tools behind pick and call, and a lookup in Sessions that already hold 10,
// 100 and 1,000 messages.
func ReferenceTasks() []Task {
	tasks := []Task{
		LookupTask(),
		ConversationTask(),
		ToolErrorTask(),
		SupportCaseTask(),
		ToolSearchTask(),
	}
	for _, size := range []int{10, 100, 1000} {
		tasks = append(tasks, HistoryTask(size))
	}
	return tasks
}
