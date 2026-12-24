// Command gotato-eval runs the evaluation tasks against an agent and reads the
// results. Called with no command, it lists what it can do.
//
// run plays each chosen task in a fresh copy of its files, checks it, takes its
// counts and readings, and appends one JSON line per trial to trials.jsonl in
// the run's folder, with the agent's raw output beside it. A trial of a task of
// the repository is also recorded in eval/runs, stripped. changed does the same
// on the two sides of a branch. The other commands read what they left: a run's
// folder, a record, or a baseline that keep wrote, each a file of the same
// lines.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, stop := untilStopped()
	err := dispatch(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gotato-eval:", err)
		os.Exit(1)
	}
}

// untilStopped is the context of the command, which every signal that stops the
// command ends: Ctrl+C, a request to end, and the end of its terminal.
//
// [LIVENESS] each program leads a group of its own, so a signal that ended the command alone would leave an agent on a paid model.
func untilStopped() (context.Context, context.CancelFunc) {
	stops := []os.Signal{os.Interrupt, syscall.SIGTERM}
	// Under nohup the hangup is ignored, and a Notify for it would end that.
	if !signal.Ignored(syscall.SIGHUP) {
		stops = append(stops, syscall.SIGHUP)
	}
	return signal.NotifyContext(context.Background(), stops...)
}
