package sandbox

import (
	"fmt"
	"slices"
	"strconv"
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/models"
)

// startGate lets background tasks start until the Sandbox is closed. The zero
// startGate is open.
type startGate struct {
	mu     sync.Mutex
	closed bool
	// starting counts the starts under way. It grows only under mu and before
	// closed is set.
	starting sync.WaitGroup
}

// enter begins a start, which the caller ends with done, or reports false when
// the gate is closed.
func (g *startGate) enter() (done func(), ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, false
	}
	g.starting.Add(1)
	return g.starting.Done, true
}

// close refuses every start from now on and waits for those under way.
func (g *startGate) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	g.starting.Wait()
}

// startBackground starts the command of req as a background task.
func (s *Sandbox) startBackground(req ExecRequest) models.ToolResult {
	if s.backend.background == nil {
		return tool.Failed("Background tasks are not supported by this execution backend.", nil)
	}
	done, ok := s.starts.enter()
	if !ok {
		// [LIVENESS] a closed Sandbox starts no task that nothing would stop.
		return tool.Failed("Background tasks are not available: the sandbox is closed.", nil)
	}
	defer done()
	scratch, err := s.commandScratchpad(req.Session)
	if err != nil {
		return tool.Failed(fmt.Sprintf("Cannot start the background task: %v.", err), nil)
	}
	started, err := s.backend.background.StartBackground(req.Session, req.Workspace, scratch, req.Command)
	if err != nil {
		return tool.Failed(fmt.Sprintf("Cannot start the background task: %v.", err), nil)
	}
	return startedResult(started)
}

// startedResult tells the model of the task that started.
func startedResult(started BackgroundStart) models.ToolResult {
	return tool.OK("Started "+started.text(), started.meta())
}

// text says how the task is called, where its output goes and how it is
// stopped, as far as the Executor says.
func (b BackgroundStart) text() string {
	text := "background task " + b.ID
	if b.PID > 0 {
		text += " (pid " + strconv.Itoa(b.PID) + ")"
	}
	text += "."
	if b.Log != "" {
		text += " Output: " + b.Log + "."
	}
	if b.StopHint != "" {
		text += " Stop it with: " + b.StopHint
	}
	return text
}

// meta is the metadata of a result that tells of the task.
func (b BackgroundStart) meta() map[string]string {
	meta := map[string]string{contract.MetaTaskID: b.ID}
	if b.PID > 0 {
		meta[contract.MetaPID] = strconv.Itoa(b.PID)
	}
	if b.Log != "" {
		meta[contract.MetaLog] = b.Log
	}
	return meta
}

// Tasks returns every background task, newest first.
func (s *Sandbox) Tasks() []contract.TaskInfo {
	if s.backend.background == nil {
		return nil
	}
	return s.backend.background.Tasks()
}

// task returns the background task id.
func (s *Sandbox) task(id string) (contract.TaskInfo, error) {
	tasks := s.Tasks()
	at := slices.IndexFunc(tasks, func(t contract.TaskInfo) bool { return t.ID == id })
	if at < 0 {
		return contract.TaskInfo{}, fmt.Errorf("%w: %s", errUnknownTask, id)
	}
	return tasks[at], nil
}

// Running returns how many background tasks still run.
func (s *Sandbox) Running() int {
	n := 0
	for _, t := range s.Tasks() {
		if t.Running {
			n++
		}
	}
	return n
}

// StopTask stops the background task id and waits for it to end, or fails when
// it does not. A task that already ended is left as it is.
func (s *Sandbox) StopTask(id string) error {
	if s.backend.background == nil {
		return fmt.Errorf("%w: %s", errUnknownTask, id)
	}
	return s.backend.background.StopTask(id)
}
