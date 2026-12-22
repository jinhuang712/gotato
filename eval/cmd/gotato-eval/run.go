package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jinhuang712/gotato/eval/adapter"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/models/catalog"
)

// runFlags are the flags of run.
type runFlags struct {
	suite, task, model, effort string
	variant                    string
	trials                     int
	maxCost                    float64
	tasks, extraTasks, out     string
	gotato                     string
	noSubagents                bool
	dryRun                     bool
}

// parseRunFlags reads the flags of run and checks the ones it needs.
func parseRunFlags(args []string, out io.Writer) (runFlags, error) {
	var f runFlags
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&f.suite, "suite", "", "run the tasks of this suite")
	fs.StringVar(&f.task, "task", "", "run this task")
	fs.StringVar(&f.model, "model", "", "the model, as <provider>/<model>")
	fs.StringVar(&f.effort, "effort", "", "the model's effort; empty is the agent's default")
	fs.StringVar(&f.variant, "variant", "", "a name for what this run tries, kept in each trial")
	fs.IntVar(&f.trials, "trials", 1, "trials of each task")
	fs.Float64Var(&f.maxCost, "max-cost", 0, "start no trial once the trials cost this many US dollars (required)")
	fs.StringVar(&f.tasks, "tasks", "", "the folder of tasks (default eval/tasks of the repository)")
	fs.StringVar(&f.extraTasks, "extra-tasks", "", "a folder of more tasks, in the same form")
	fs.StringVar(&f.out, "out", "", "the run's folder (default eval/results/<time> of the repository)")
	fs.StringVar(&f.gotato, "gotato", "", "path to a built gotato executable")
	fs.BoolVar(&f.noSubagents, "no-subagents", false, "pass --no-subagents to gotato for ablation runs")
	fs.BoolVar(&f.dryRun, "dry-run", false, "print the trials and run none")
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	switch {
	case f.maxCost <= 0:
		return f, errors.New("--max-cost is required, in US dollars")
	case f.model == "":
		return f, errors.New("--model is required")
	case (f.suite == "") == (f.task == ""):
		return f, errors.New("name either --suite or --task")
	case f.trials < 1:
		return f, errors.New("--trials must be at least 1")
	}
	return f, nil
}

// runCommand is run: it checks the model's rates, picks the tasks, and plays
// their trials, or prints them under --dry-run.
func runCommand(ctx context.Context, args []string, out io.Writer) error {
	f, err := parseRunFlags(args, out)
	if err != nil {
		return err
	}
	rates, err := ratesOf(catalog.Embedded(), f.model)
	if err != nil {
		return err
	}
	root := repoRoot()
	tasks, err := chooseTasks(f, root)
	if err != nil {
		return err
	}
	if f.dryRun {
		printTrials(out, tasks, f)
		return nil
	}
	r, err := f.newRunner(ctx, root, tasks, rates, out)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "run %s, recorded in %s\n", r.dir, orDefault(r.record, "nothing"))
	return r.runAll(ctx, tasks)
}

// ratesOf returns the catalog's rates of a "<provider>/<model>".
func ratesOf(cat catalog.Catalog, model string) (catalog.Rates, error) {
	rates := ratesOrNone(cat, model)
	if rates == nil {
		return catalog.Rates{}, fmt.Errorf("the model %s has no rates in the catalog, so its cost cannot be capped", model)
	}
	return *rates, nil
}

// chooseTasks loads the tasks of the flags' folders and keeps the ones the
// flags name.
func chooseTasks(f runFlags, root string) ([]task.Task, error) {
	dirs := []string{orDefault(f.tasks, filepath.Join(root, "eval", "tasks"))}
	if f.extraTasks != "" {
		dirs = append(dirs, f.extraTasks)
	}
	all, err := task.LoadAll(dirs...)
	if err != nil {
		return nil, err
	}
	var chosen []task.Task
	for _, t := range all {
		if t.ID == f.task || (f.suite != "" && t.InSuite(f.suite)) {
			chosen = append(chosen, t)
		}
	}
	if len(chosen) == 0 {
		return nil, fmt.Errorf("no task is named %q or in the suite %q", f.task, f.suite)
	}
	return chosen, nil
}

// printTrials prints the trials a run would play.
func printTrials(out io.Writer, tasks []task.Task, f runFlags) {
	n := 0
	for _, t := range tasks {
		for i := 1; i <= f.trials; i++ {
			n++
			fmt.Fprintf(out, "%s #%d  model=%s effort=%s variant=%s limit=%ds\n",
				t.ID, i, f.model, orDefault(f.effort, "-"), orDefault(f.variant, "-"), t.LimitSeconds)
		}
	}
	fmt.Fprintf(out, "%d trials, at most $%.2f\n", n, f.maxCost)
}

// newRunner makes the run's folder, the gotato adapter, and the record path
// for shared tasks. It builds gotato into the folder unless the flags name one.
func (f runFlags) newRunner(ctx context.Context, root string, tasks []task.Task, rates catalog.Rates, out io.Writer) (*runner, error) {
	dir := orDefault(f.out, filepath.Join(root, "eval", "results", time.Now().Format("20060102-150405")))
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, err
	}
	bin := f.gotato
	if bin == "" {
		if root == "" {
			return nil, errors.New("use --gotato to specify a built executable outside the repository")
		}
		var err error
		if bin, err = adapter.BuildGotato(ctx, filepath.Join(root, "harness"), dir); err != nil {
			return nil, err
		}
	}
	r := &runner{
		adapter: &adapter.Gotato{Binary: bin, NoSubagents: f.noSubagents}, dir: dir, model: f.model, effort: f.effort,
		trials: f.trials, maxCost: f.maxCost, env: baseEnv(bin, f.variant, rates), log: out,
		checkLimit: checkLimit, grace: limitGrace,
	}
	r.configureRecord(root, tasks)
	return r, nil
}

// configureRecord sets r.shared and r.record when at least one task belongs to
// the repository's shared eval/tasks directory.
func (r *runner) configureRecord(root string, tasks []task.Task) {
	if root == "" {
		return
	}
	shared := filepath.Join(root, "eval", "tasks")
	r.shared = shared
	if hasSharedTask(tasks, shared) {
		r.record = filepath.Join(root, runsDir, filepath.Base(r.dir)+".jsonl")
	}
}

// hasSharedTask reports whether any task in tasks lives under shared.
func hasSharedTask(tasks []task.Task, shared string) bool {
	for _, t := range tasks {
		if filepath.Dir(t.Dir()) == shared {
			return true
		}
	}
	return false
}

// orDefault is s, or def when s is empty.
func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
