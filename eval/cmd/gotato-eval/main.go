// Command gotato-eval runs the evaluation tasks against an agent and reads
// the results.
//
//	gotato-eval run --suite smoke --model anthropic/claude-haiku-5-5 --max-cost 0.2
//	gotato-eval report [--json] [--html page.html] eval/results/<run>
//	gotato-eval list
//
// run plays each chosen task in a fresh copy of its files, checks it, takes
// its counts and readings, and appends one JSON line per trial to
// trials.jsonl in the run's folder, with the agent's raw output beside it.
// It starts no trial once the trials' cost reaches --max-cost. report prints
// a run as a table per task with totals, and under --html also writes a page
// of each task's curves over the requests of its trials; list prints the
// tasks.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
)

// usage is what the command prints when it is given no subcommand it knows.
const usage = `usage:
  gotato-eval run (--suite S | --task ID) --model P/M --max-cost USD [flags]
  gotato-eval report [--json] [--html file] <run dir>
  gotato-eval list [--tasks dir] [--extra-tasks dir]
Run "gotato-eval run -h" for the flags of run`

// errUsage is a command line the command does not understand.
var errUsage = errors.New(usage)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := dispatch(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gotato-eval:", err)
		os.Exit(1)
	}
}

// dispatch runs the subcommand args name.
func dispatch(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "run":
		return runCommand(ctx, args[1:], out)
	case "report":
		return reportCommand(args[1:], out)
	case "list":
		return listCommand(args[1:], out)
	}
	return errUsage
}
