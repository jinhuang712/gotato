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
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := dispatch(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gotato-eval:", err)
		os.Exit(1)
	}
}
