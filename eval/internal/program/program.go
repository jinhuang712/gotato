// Package program starts the programs an evaluation runs, and ends each of them
// with its process group: the agent's code runs under a trial and under its
// check, and may never end by itself.
package program

import (
	"context"
	"os"
	"os/exec"
	"time"
)

// Program is a program that leads a process group of its own. Its Run and its
// Wait return once the program has ended, and leave nothing of its group
// running. A signal that ends the evaluation does not reach the group, so what
// may end it must end ctx.
//
// [LIMITATION] what the program started in a group of its own is not reached: gotato does that for its commands, and ends them when it is interrupted but not when it is killed.
type Program struct{ *exec.Cmd }

// New is the program at path with args. Once ctx ends it is interrupted, so
// that it can close what it holds, and it is killed when it has not ended after
// grace, which is above 0.
func New(ctx context.Context, grace time.Duration, path string, args ...string) Program {
	cmd := exec.CommandContext(ctx, path, args...)
	leadGroup(cmd)
	// [LIVENESS] a program that ignores the interrupt, or whose output another process holds open, is waited for no longer than grace.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = grace
	return Program{cmd}
}

// Run starts the program and waits for it, as Wait does.
func (p Program) Run() error {
	if err := p.Start(); err != nil {
		return err
	}
	return p.Wait()
}

// Wait waits until the program has ended, and ends what it left running.
func (p Program) Wait() error {
	err := p.Cmd.Wait()
	// [LIVENESS] an endless program that this one started would go on using the machine that measures the next trial.
	killGroup(p.Process.Pid)
	return err
}
