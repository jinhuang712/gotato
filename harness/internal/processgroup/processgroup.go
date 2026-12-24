// Package processgroup runs a command with everything it starts as one group,
// which is ended as a whole.
package processgroup

import (
	"os/exec"
	"sync"
	"syscall"
	"time"
)

const (
	// killGrace is how long a group has to end after each signal that asks or
	// makes it to.
	killGrace = 2 * time.Second
	// signalExitBase is added to a signal's number to give the exit code of a
	// command it ended, as a shell does.
	signalExitBase = 128
)

// Group is a command that runs, with every process it started and left in its
// group.
type Group struct {
	cmd *exec.Cmd
	// exited is closed once the command was waited for, whose error is then in
	// err, and gone once no process of the group is left.
	exited, gone chan struct{}
	err          error
	// stopping is held by the one that ends the group.
	stopping sync.Mutex
}

// Start starts cmd as the first of a group of its own, and waits for it.
func Start(cmd *exec.Cmd) (*Group, error) {
	cmd.SysProcAttr = attributes()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	g := &Group{cmd: cmd, exited: make(chan struct{}), gone: make(chan struct{})}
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
// on.
func (g *Group) Exited() <-chan struct{} { return g.exited }

// Gone is closed once no process of the group is left.
func (g *Group) Gone() <-chan struct{} { return g.gone }

// Err is what the wait for the command that Exited gave, as exec.Cmd.Wait has it.
func (g *Group) Err() error { return g.err }

// ExitCode is the exit code of the command that Exited, 128 plus the signal for
// one a signal ended. It is -1 for one that could not be waited for.
func (g *Group) ExitCode() int {
	state := g.cmd.ProcessState
	if state == nil {
		return -1
	}
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return signalExitBase + int(status.Signal())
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
