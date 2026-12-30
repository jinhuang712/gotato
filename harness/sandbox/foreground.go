package sandbox

import (
	"context"
	"io"
	"time"

	"github.com/jinhuang712/gotato/harness/internal/processgroup"
)

// endGrace is how long what a command started may take to end after its shell
// did, while its output is still read. The last part of a pipe or a program that
// cleans up takes a fraction of it, and a server started with & takes longer.
const endGrace = time.Second

// lastWords is how long a canceled call waits for what its command still prints.
// Most commands end within milliseconds of the signal, and one that does not
// holds up a stop by no more than this. It is within the time that the runtime
// waits for a canceled call.
const lastWords = 200 * time.Millisecond

// foreground is a command that a call waits for.
type foreground struct {
	shell   *localShell
	req     ExecRequest
	started time.Time
	group   *processgroup.Group
}

// start starts the command of req, which prints to out.
func (l *localShell) start(req ExecRequest, out io.Writer) (*foreground, error) {
	cmd := l.command(req.Workspace, req.Scratchpad, req.Command)
	cmd.Stdout, cmd.Stderr = out, out
	started := time.Now()
	group, err := processgroup.Start(cmd)
	if err != nil {
		return nil, err
	}
	return &foreground{shell: l, req: req, started: started, group: group}, nil
}

// end stops the command and reads what it still printed. It reports whether a
// process that left the command goes on.
func (f *foreground) end() (outside bool) {
	ended := f.group.Stop()
	silent := f.group.Drain()
	return ended && !silent
}

// cancel ends the canceled command in the background, and returns once all that
// it printed is read, or after lastWords.
func (f *foreground) cancel() {
	f.shell.tasks.stopInBackground(func() { f.end() })
	late := time.NewTimer(f.shell.lastWords)
	defer late.Stop()
	select {
	case <-f.group.Silent():
	case <-late.C:
	}
}

// wait waits until the command settled or its timeout passes, or until ctx ends.
// A canceled command may still be ending when it returns.
func (f *foreground) wait(ctx context.Context) (ExecResult, error) {
	timer := time.NewTimer(f.req.Timeout)
	defer timer.Stop()
	select {
	case <-f.group.Exited():
		return f.settle(ctx)
	case <-ctx.Done():
		f.cancel()
		return ExecResult{}, ctx.Err()
	case <-timer.C:
		return ExecResult{TimedOut: true, Outside: f.end()}, nil
	}
}

// settle waits until all that the shell started has ended with it, for endGrace
// at most. What goes on in the group of the command is a background task then.
func (f *foreground) settle(ctx context.Context) (ExecResult, error) {
	res := ExecResult{ExitCode: f.group.ExitCode()}
	timer := time.NewTimer(endGrace)
	defer timer.Stop()
	gone, silent := f.group.Gone(), f.group.Silent()
	for gone != nil || silent != nil {
		select {
		case <-gone:
			gone = nil
		case <-silent:
			silent = nil
		case <-ctx.Done():
			f.cancel()
			return ExecResult{}, ctx.Err()
		case <-timer.C:
			if gone != nil {
				res.Left = f.handOver()
				return res, nil
			}
			// What still holds the output left the group of the command on purpose, so it is not ended.
			f.group.PrintTo(io.Discard)
			res.Outside = true
			return res, nil
		}
	}
	return res, nil
}

// handOver makes the processes the shell left behind a background task, whose
// log takes what they print from now on. It ends them, and returns nil, when the
// Sandbox is closed.
func (f *foreground) handOver() *BackgroundStart {
	info, log, err := f.shell.newTask(f.req.Session, f.req.Command, f.req.Scratchpad)
	info.StartedAt = f.started
	if err != nil {
		f.group.PrintTo(io.Discard)
	} else {
		f.group.PrintTo(log)
	}
	if !f.shell.tasks.add(info, f.group, log) {
		f.end()
		log.discard()
		return nil
	}
	left := startOf(info, f.group)
	select {
	case <-f.group.Silent():
		// They print elsewhere, so the log stays empty.
		left.Log = ""
	default:
	}
	return &left
}
