package sandbox

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/jinhuang712/gotato/harness/internal/processgroup"
)

// endGrace is how long what a command started may take to end after its shell
// did, while its output is still read. The last part of a pipe or a program that
// cleans up takes a fraction of it, and a server started with & takes longer.
const endGrace = time.Second

// foreground is a command that a call waits for.
type foreground struct {
	shell   *localShell
	req     ExecRequest
	started time.Time
	group   *processgroup.Group
	printed *outlet
}

// start starts the command of req, which prints to out.
func (l *localShell) start(req ExecRequest, out io.Writer) (*foreground, error) {
	printed, print, err := newOutlet(out)
	if err != nil {
		return nil, err
	}
	cmd := l.command(req.Workspace, req.Scratchpad, req.Command)
	cmd.Stdout, cmd.Stderr = print, print
	started := time.Now()
	group, err := processgroup.Start(cmd)
	_ = print.Close()
	if err != nil {
		printed.close()
		return nil, err
	}
	return &foreground{shell: l, req: req, started: started, group: group, printed: printed}, nil
}

// end stops the command and reads what it still printed.
func (f *foreground) end() {
	f.group.Stop()
	f.printed.drain()
}

// wait waits until the shell of the command exits or its timeout passes, which
// it reports, or until ctx ends. A canceled command may still be ending when it
// returns.
func (f *foreground) wait(ctx context.Context) (timedOut bool, err error) {
	timer := time.NewTimer(f.req.Timeout)
	defer timer.Stop()
	select {
	case <-f.group.Exited():
		return false, nil
	case <-ctx.Done():
		f.shell.tasks.stopInBackground(f.end)
		return false, ctx.Err()
	case <-timer.C:
		f.end()
		return true, nil
	}
}

// settle waits until all that the shell started has ended with it, for endGrace
// at most, and returns what goes on as a background task, or nil.
func (f *foreground) settle(ctx context.Context) (*BackgroundStart, error) {
	timer := time.NewTimer(endGrace)
	defer timer.Stop()
	gone, ended := f.group.Gone(), f.printed.ended
	for gone != nil || ended != nil {
		select {
		case <-gone:
			gone = nil
		case <-ended:
			ended = nil
		case <-ctx.Done():
			f.shell.tasks.stopInBackground(f.end)
			return nil, ctx.Err()
		case <-timer.C:
			if gone != nil {
				return f.handOver(), nil
			}
			// What still holds the output left the group of the command on purpose.
			f.printed.close()
			return nil, nil
		}
	}
	return nil, nil
}

// handOver makes the processes the shell left behind a background task, whose
// log takes what they print from now on. It ends them, and returns nil, when the
// Sandbox is closed.
func (f *foreground) handOver() *BackgroundStart {
	info, log, err := newTask(f.req.Session, f.req.Command, f.req.Scratchpad)
	info.StartedAt = f.started
	if err != nil {
		f.printed.turn(io.Discard)
	} else {
		f.printed.turn(log)
		go func() {
			<-f.printed.ended
			_ = log.Close()
		}()
	}
	if !f.shell.tasks.add(info, f.group) {
		f.end()
		_ = os.Remove(info.Log)
		return nil
	}
	left := startOf(info, f.group)
	select {
	case <-f.printed.ended:
		// They print elsewhere, so the log stays empty.
		left.Log = ""
	default:
	}
	return &left
}
