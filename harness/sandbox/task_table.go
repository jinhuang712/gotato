package sandbox

import (
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// taskTable holds the background tasks of a Sandbox and what its Close waits
// for: the tasks, the starts of a BackgroundExecutor under way, and the groups
// of canceled commands being ended. The zero taskTable is empty and open.
type taskTable struct {
	mu     sync.Mutex
	list   []*task
	closed bool
	// starting tracks in-flight BackgroundExecutor starts so Close waits before closing Executor.
	starting sync.WaitGroup
	// stopping counts the groups of canceled commands that are being ended.
	// It grows only under mu and before closed is set.
	stopping sync.WaitGroup
}

// start lists the task launch starts and follows its command to its end, or
// returns why there is none. launch runs under mu, so close either refuses a
// task or stops it.
func (tt *taskTable) start(launch func() (t *task, cmd *exec.Cmd, failure string)) (t *task, failure string) {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	// [LIVENESS] a closed Sandbox starts no task that nothing would stop.
	if tt.closed {
		return nil, tasksClosed
	}
	t, cmd, failure := launch()
	if failure != "" {
		return nil, failure
	}
	tt.list = append(tt.list, t)
	go tt.settle(t, cmd)
	return t, ""
}

// settle waits until cmd, the command of t, and its process group end, and
// records how it ended.
func (tt *taskTable) settle(t *task, cmd *exec.Cmd) {
	_ = cmd.Wait()
	code := exitCode(cmd)
	close(t.cmdDone)
	// [LIVENESS] keep the task alive while descendants still occupy its
	// process group, so StopTask/Close can terminate them without risking
	// signaling a reused PID after the group has emptied, unless stop
	// abandons an unkillable group past the SIGKILL drain deadline.
	waitGroupGone(t.info.PID, t.abandon)
	tt.mu.Lock()
	t.info.Running, t.info.EndedAt, t.info.ExitCode = false, time.Now(), code
	tt.mu.Unlock()
	close(t.done)
}

// all returns every task, newest first.
func (tt *taskTable) all() []Task {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	tasks := make([]Task, 0, len(tt.list))
	for _, t := range slices.Backward(tt.list) {
		tasks = append(tasks, t.info)
	}
	return tasks
}

// running returns how many tasks still run.
func (tt *taskTable) running() int {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	n := 0
	for _, t := range tt.list {
		if t.info.Running {
			n++
		}
	}
	return n
}

// addRunningSessions adds to active the Session of each task that still runs.
func (tt *taskTable) addRunningSessions(active map[string]bool) {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	for _, t := range tt.list {
		if t.info.Running {
			active[string(t.info.Session)] = true
		}
	}
}

// find returns the task id, or nil.
func (tt *taskTable) find(id string) *task {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	var found *task
	for _, t := range tt.list {
		if t.info.ID == id {
			found = t
		}
	}
	return found
}

// forget takes the tasks of session off the table, stops them and waits for
// them.
func (tt *taskTable) forget(session models.SessionID) {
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

// beginStart counts a start of a BackgroundExecutor, which the caller ends
// with starting.Done, or returns false when the table is closed.
func (tt *taskTable) beginStart() bool {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	if tt.closed {
		return false
	}
	tt.starting.Add(1)
	return true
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

// close refuses what would start from now on, stops every task, and waits for
// them, for the starts under way and for the groups of canceled commands.
func (tt *taskTable) close() {
	tt.mu.Lock()
	tt.closed = true
	tasks := slices.Clone(tt.list)
	tt.mu.Unlock()
	stopAll(tasks)
	tt.starting.Wait()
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
