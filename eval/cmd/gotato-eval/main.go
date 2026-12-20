// Command gotato-eval runs the evaluation tasks against an agent and reads
// the results.
//
//	gotato-eval run --suite smoke --model anthropic/claude-haiku-5-5 --max-cost 0.2 [--variant NAME]
//	gotato-eval report [--json] [--html page.html] eval/results/<run>
//	gotato-eval diff [--html page.html] <A> <B>
//	gotato-eval keep [--dir folder] eval/results/<run> <name>
//	gotato-eval list
//	gotato-eval cli --gotato PATH --case history
//	gotato-eval changed [-n] [--base BRANCH] [--on WIRE=PROVIDER/MODEL] --max-cost USD
//
// run plays each chosen task in a fresh copy of its files, checks it, takes
// its counts and readings, and appends one JSON line per trial to
// trials.jsonl in the run's folder, with the agent's raw output beside it.
// It starts no trial once the trials' cost reaches --max-cost, and records
// --variant, a name for what the run tries, in each trial. report prints a
// run as a table per task, each reading the median over the task's trials
// with its spread, and the run's total, and under --html also writes a page
// of each task's curves over the requests of its trials. diff compares two
// runs task by task, marks a reading whose spreads do not overlap, and fails
// when a task that passed in A passes no trial in B. keep writes a run's
// lines, stripped, to eval/baselines/<name>.jsonl, which report and diff
// read as they read a run's folder. list prints the tasks. changed reads the
// files a branch touched since its base and chooses what they run: the light
// part, 1 trial of each task, it plays with the newest baseline's model and
// prints beside that baseline; the heavy part, 3 trials of each, it prints
// as a proposal with its cost at the baseline's cost per trial. A change to
// the code of a model wire also plays the suite smoke on a model of that wire,
// the one --on names, with its own pair of runs in eval/runs.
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
  gotato-eval run (--suite S | --task ID) --model P/M --max-cost USD [--variant NAME] [flags]
  gotato-eval report [--json] [--html file] <run dir | kept file>
  gotato-eval diff [--html file] <A> <B>   (each a run dir or a kept file)
  gotato-eval keep [--dir folder] <run dir> <name>
  gotato-eval cli --gotato PATH --case history|keymap|recover|receipt|steer
  gotato-eval list [--tasks dir] [--extra-tasks dir]
  gotato-eval changed [-n] [--base branch] [--on wire=provider/model] --max-cost USD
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
	case "cli":
		return cliCommand(ctx, args[1:], os.Stdin, out)
	case "run":
		return runCommand(ctx, args[1:], out)
	case "report":
		return reportCommand(args[1:], out)
	case "diff":
		return diffCommand(args[1:], out)
	case "keep":
		return keepCommand(args[1:], out)
	case "list":
		return listCommand(args[1:], out)
	case "changed":
		return changedCommand(ctx, args[1:], out)
	}
	return errUsage
}
