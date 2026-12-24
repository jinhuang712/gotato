// Package processgroup runs a command with everything it starts as one group,
// which is ended as a whole.
package processgroup

import (
	"io"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// killGrace is how long a group has to end after each signal that asks or makes
// it to.
const killGrace = 2 * time.Second

// StopLimit is the longest that Stop takes: both signals of it.
const StopLimit = 2 * killGrace

// drainGrace is how long the last words of a group that ended may take to come
// through its pipes. They are there at once, unless a process outside the group
// still holds a pipe.
const drainGrace = time.Second

// Group is a command that runs, with every process it started and left in its
// group.
type Group struct {
	cmd     *exec.Cmd
	printed *printed
	// exited is closed once the command was waited for, whose error is then in
	// err, and gone once no process of the group is left.
	exited, gone chan struct{}
	err          error
	// stopping is held by the one that ends the group.
	stopping sync.Mutex
}

// Start starts cmd as the first of a group of its own, and waits for it. What the
// group prints goes to the writers of cmd as it comes, until PrintTo names another.
func Start(cmd *exec.Cmd) (*Group, error) {
	printed, err := readPrinted(cmd)
	if err != nil {
		return nil, err
	}
	cmd.SysProcAttr = attributes()
	err = cmd.Start()
	printed.started()
	if err != nil {
		return nil, err
	}
	g := &Group{cmd: cmd, printed: printed, exited: make(chan struct{}), gone: make(chan struct{})}
	go func() {
		g.err = cmd.Wait()
		close(g.exited)
		waitGone(g.PID())
		close(g.gone)
	}()
	return g, nil
}

// PID is the process ID of the command, which names the group.
func (g *Group) PID() int { return g.cmd.Process.Pid }

// Exited is closed once the command itself ended. Processes it started may go
// on, and what was printed may still be on its way (Silent).
func (g *Group) Exited() <-chan struct{} { return g.exited }

// Gone is closed once no process of the group is left.
func (g *Group) Gone() <-chan struct{} { return g.gone }

// Silent is closed once all that was printed is with its writer and nobody can
// print any more, neither in the group nor outside it. A file that the command
// writes to itself does not count.
func (g *Group) Silent() <-chan struct{} { return g.printed.silent }

// PrintTo gives what is printed from now on to another writer, and touches the
// writers of the command no more.
func (g *Group) PrintTo(to io.Writer) {
	g.printed.mu.Lock()
	defer g.printed.mu.Unlock()
	g.printed.moved = to
}

// Drain reads the last words of a group that ended, and reports whether it is
// silent. When it is not, a process outside the group still holds its output,
// which is dropped from then on.
func (g *Group) Drain() bool {
	late := time.NewTimer(drainGrace)
	defer late.Stop()
	select {
	case <-g.Silent():
		return true
	case <-late.C:
		g.PrintTo(io.Discard)
		return false
	}
}

// Err is what the wait for the command that Exited gave, as exec.Cmd.Wait has it.
func (g *Group) Err() error { return g.err }

// ExitCode is the exit code of the command that Exited, as contract.TaskInfo
// gives it.
func (g *Group) ExitCode() int {
	state := g.cmd.ProcessState
	if state == nil {
		return -1
	}
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return contract.SignalExitBase + int(status.Signal())
	}
	return state.ExitCode()
}

// Stop asks every process of the group to end, kills those that have not after
// killGrace, and reports whether all of them ended.
func (g *Group) Stop() bool { return g.end(terminate) || g.Kill() }

// Kill ends every process of the group at once, and reports whether all of them
// ended.
//
// [LIVENESS] one that cannot be killed, such as in a call of the system that does not return, holds nobody for longer than killGrace.
func (g *Group) Kill() bool { return g.end(kill) }

// end sends the group a signal and waits for it to end, for killGrace at most.
func (g *Group) end(signal func(pid int)) bool {
	g.stopping.Lock()
	defer g.stopping.Unlock()
	select {
	case <-g.gone:
		// [SECURITY] once the group is gone its number may be another's, which gets no signal.
		return true
	default:
	}
	signal(g.PID())
	deadline := time.NewTimer(killGrace)
	defer deadline.Stop()
	select {
	case <-g.gone:
		return true
	case <-deadline.C:
		return false
	}
}
