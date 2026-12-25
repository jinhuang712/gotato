package sandbox

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// processes are what runs of a task: a processgroup.Group, whose methods these
// are, or in a test one that does not end.
type processes interface {
	PID() int
	Stop() bool
	Gone() <-chan struct{}
	Drain() bool
	ExitCode() int
}

// task is a background task of this machine with the processes behind it. It
// lives as long as one of them does.
type task struct {
	info  contract.TaskInfo
	group processes
	// log takes what the group prints. It is nil when none could be made.
	log *taskLog
	// settled is closed once info says how the task ended.
	settled chan struct{}
}

// stop ends t, unless it already ended, or says that it goes on.
func (t *task) stop() error {
	if !t.group.Stop() {
		return models.ErrorOf(models.CodeInvalidState, fmt.Sprintf("a process of %s (pid %d) does not end", t.info.ID, t.info.PID))
	}
	<-t.settled
	return nil
}

// taskTable holds the background tasks of this machine, and counts the canceled
// commands that are being ended. The zero taskTable is empty and open.
type taskTable struct {
	mu     sync.Mutex
	list   []*task
	closed bool
	// stopping counts the canceled commands that are being ended. It grows only
	// under mu and before closed is set.
	stopping sync.WaitGroup
}

// add lists the running group, which prints to log, as the task info and
// follows it to its end, or reports false once the table is closed.
func (tt *taskTable) add(info contract.TaskInfo, group processes, log *taskLog) bool {
	info.PID, info.Running = group.PID(), true
	t := &task{info: info, group: group, log: log, settled: make(chan struct{})}
	tt.mu.Lock()
	defer tt.mu.Unlock()
	// [LIVENESS] a closed table stops nothing more, so a task it took now would outlive the Daemon.
	if tt.closed {
		return false
	}
	tt.list = append(tt.list, t)
	go tt.settle(t)
	return true
}

// settle waits until t ends and its log is whole, and records how it ended.
// What a process outside the group of t prints after that is in no log.
func (tt *taskTable) settle(t *task) {
	<-t.group.Gone()
	ended := time.Now()
	t.group.Drain()
	t.log.close()
	tt.mu.Lock()
	t.info.Running, t.info.EndedAt, t.info.ExitCode = false, ended, t.group.ExitCode()
	tt.mu.Unlock()
	close(t.settled)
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

// forget stops the tasks of session and takes them off the table. One that does
// not end stays on it.
func (tt *taskTable) forget(session string) error {
	tt.mu.Lock()
	var mine []*task
	for _, t := range tt.list {
		if t.info.Session == session {
			mine = append(mine, t)
		}
	}
	tt.mu.Unlock()
	err := stopAll(mine)
	tt.mu.Lock()
	defer tt.mu.Unlock()
	tt.list = slices.DeleteFunc(tt.list, func(t *task) bool { return t.info.Session == session && !t.info.Running })
	return err
}

// stopInBackground calls end, which ends a canceled command, without waiting
// for it, because a command that ignores SIGTERM outlasts the time the runtime
// waits for a canceled call. Close waits for it.
func (tt *taskTable) stopInBackground(end func()) {
	tt.mu.Lock()
	closed := tt.closed
	if !closed {
		tt.stopping.Go(end)
	}
	tt.mu.Unlock()
	// [LIVENESS] a closed Sandbox no longer waits for a command, so the call ends it itself.
	if closed {
		end()
	}
}

// close stops every task, and waits for them and for the canceled commands.
func (tt *taskTable) close() error {
	tt.mu.Lock()
	tt.closed = true
	tasks := slices.Clone(tt.list)
	tt.mu.Unlock()
	err := stopAll(tasks)
	tt.stopping.Wait()
	return err
}

// stopAll stops tasks at once and waits for them.
func stopAll(tasks []*task) error {
	failed := make([]error, len(tasks))
	var wg sync.WaitGroup
	for i, t := range tasks {
		wg.Go(func() { failed[i] = t.stop() })
	}
	wg.Wait()
	return errors.Join(failed...)
}
