package sandbox

import (
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// task is a background task of this machine with the process behind it.
type task struct {
	info     contract.TaskInfo
	cmdDone  chan struct{}
	abandon  chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

// stop ends t's process group unless it already ended. Concurrent callers wait
// for the single stop to finish, and once t.done closes no signal is ever sent
// to the old PID again.
func (t *task) stop() {
	t.stopOnce.Do(func() {
		select {
		case <-t.done:
		default:
			stopGroup(t.info.PID, t.cmdDone)
			close(t.abandon)
		}
	})
	drain := time.NewTimer(killGrace)
	defer drain.Stop()
	select {
	case <-t.done:
	case <-drain.C:
		// [LIVENESS] a process that cannot be killed or reaped does not hold Close or StopTask forever.
	}
}

// taskTable holds the background tasks of this machine, and the groups of
// canceled commands that are being ended. The zero taskTable is empty and open.
type taskTable struct {
	mu     sync.Mutex
	list   []*task
	closed bool
	// stopping counts the groups of canceled commands that are being ended.
	// It grows only under mu and before closed is set.
	stopping sync.WaitGroup
}

// follow lists the task info, whose running command is cmd, and follows it to
// its end.
func (tt *taskTable) follow(info contract.TaskInfo, cmd *exec.Cmd) {
	t := &task{info: info, cmdDone: make(chan struct{}), abandon: make(chan struct{}), done: make(chan struct{})}
	tt.mu.Lock()
	tt.list = append(tt.list, t)
	tt.mu.Unlock()
	go tt.settle(t, cmd)
}

// settle waits until cmd, the command of t, and its process group end, and
// records how it ended.
func (tt *taskTable) settle(t *task, cmd *exec.Cmd) {
	_ = cmd.Wait()
	code := exitCode(cmd)
	close(t.cmdDone)
	// [LIVENESS] the task lives as long as its process group, so a stop reaches every process of it and never a PID used again; stop abandons a group that cannot be killed.
	waitGroupGone(t.info.PID, t.abandon)
	tt.mu.Lock()
	t.info.Running, t.info.EndedAt, t.info.ExitCode = false, time.Now(), code
	tt.mu.Unlock()
	close(t.done)
}

// all returns every task, newest first.
func (tt *taskTable) all() []contract.TaskInfo {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	tasks := make([]contract.TaskInfo, 0, len(tt.list))
	for _, t := range slices.Backward(tt.list) {
		tasks = append(tasks, t.info)
	}
	return tasks
}

// find returns the task id, or nil.
func (tt *taskTable) find(id string) *task {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	if i := slices.IndexFunc(tt.list, func(t *task) bool { return t.info.ID == id }); i >= 0 {
		return tt.list[i]
	}
	return nil
}

// forget takes the tasks of session off the table, stops them and waits for
// them.
func (tt *taskTable) forget(session string) {
	tt.mu.Lock()
	var mine []*task
	tt.list = slices.DeleteFunc(tt.list, func(t *task) bool {
		if t.info.Session != session {
			return false
		}
		mine = append(mine, t)
		return true
	})
	tt.mu.Unlock()
	stopAll(mine)
}

// stopInBackground ends the process group pid leads without waiting for it,
// because a command that ignores SIGTERM outlasts the time the runtime waits
// for a canceled call. Close waits for it.
func (tt *taskTable) stopInBackground(pid int, done <-chan struct{}) {
	tt.mu.Lock()
	closed := tt.closed
	if !closed {
		tt.stopping.Go(func() { stopGroup(pid, done) })
	}
	tt.mu.Unlock()
	// [LIVENESS] a closed Sandbox no longer waits for a group, so the call ends it itself.
	if closed {
		stopGroup(pid, done)
	}
}

// close stops every task, and waits for them and for the groups of canceled
// commands.
func (tt *taskTable) close() {
	tt.mu.Lock()
	tt.closed = true
	tasks := slices.Clone(tt.list)
	tt.mu.Unlock()
	stopAll(tasks)
	tt.stopping.Wait()
}

// stopAll stops tasks at once and waits for them.
func stopAll(tasks []*task) {
	var wg sync.WaitGroup
	for _, t := range tasks {
		wg.Go(t.stop)
	}
	wg.Wait()
}
