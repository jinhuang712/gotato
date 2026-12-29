package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/eval/adapter"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/models/catalog"
)

// errNoCap is a call that may spend money and states no cap.
var errNoCap = errors.New("--max-cost is required, in US dollars")

// runFlags are the flags of run.
type runFlags struct {
	taskFolders

	suite, task, model, effort string
	variant                    string
	trials                     int
	maxCost                    float64
	out, gotato                string
	noSubagents                bool
	dryRun                     bool
}

// bindRun is run: it checks the model's rates, picks the tasks, and plays their
// trials, or prints them under --dry-run. It fails when a trial gets no answer
// from the model.
func bindRun(fs *flag.FlagSet) action {
	var f runFlags
	f.bind(fs)
	return func(ctx context.Context, _ []string, out io.Writer) error {
		if err := f.check(); err != nil {
			return err
		}
		rates, err := ratesOf(catalog.Embedded(), f.model)
		if err != nil {
			return err
		}
		root := currentRepo()
		tasks, err := f.chooseTasks(root)
		if err != nil {
			return err
		}
		if f.dryRun {
			f.printTrials(out, tasks)
			return nil
		}
		r, err := f.newRunner(ctx, root, tasks, rates)
		if err != nil {
			return err
		}
		return f.play(ctx, r, tasks, out)
	}
}

// bind declares the flags of run.
func (f *runFlags) bind(fs *flag.FlagSet) {
	f.taskFolders.bind(fs)
	fs.StringVar(&f.suite, "suite", "", "run the tasks of this suite")
	fs.StringVar(&f.task, "task", "", "run the task of this `ID`")
	fs.StringVar(&f.model, "model", "", "the model, as `provider/model`")
	fs.StringVar(&f.effort, "effort", "", "the model's effort; empty is the agent's default")
	fs.StringVar(&f.variant, "variant", "", "a `name` for what this run tries, kept in each trial")
	fs.IntVar(&f.trials, "trials", 1, "trials of each task")
	fs.Float64Var(&f.maxCost, "max-cost", 0, "start no trial estimated to take the cost of the trials past this many US dollars (required)")
	fs.StringVar(&f.out, "out", "", "the run's `folder`, which holds no run yet (default eval/results/<time> of the repository)")
	fs.StringVar(&f.gotato, "gotato", "", "`path` to a built gotato executable")
	fs.BoolVar(&f.noSubagents, "no-subagents", false, "pass --no-subagents to gotato for ablation runs")
	fs.BoolVar(&f.dryRun, "dry-run", false, "print the trials and run none")
}

// check reports flags that run cannot play with.
func (f *runFlags) check() error {
	switch {
	case f.maxCost <= 0:
		return errNoCap
	case f.model == "":
		return errors.New("--model is required")
	case (f.suite == "") == (f.task == ""):
		return errors.New("name either --suite or --task")
	case f.trials < 1:
		return errors.New("--trials must be at least 1")
	}
	return nil
}

// play plays every trial of tasks with r and says what the run cost and where
// it is.
func (f *runFlags) play(ctx context.Context, r *runner, tasks []task.Task, out io.Writer) error {
	fmt.Fprintf(out, "run %s, recorded in %s\n", r.run.path, cmp.Or(r.run.record, "nothing"))
	if err := newPool(f.maxCost, out, &costs{}).play(ctx, slotsOf(tasks, f.trials, r)); err != nil {
		return err
	}
	fmt.Fprintf(out, "%d trials, %s, in %s\n", len(r.run.trials), cost(r.run.spent()), filepath.Join(r.run.path, trialsFile))
	return r.run.noAnswers()
}

// chooseTasks loads the tasks of the flags' folders and keeps the ones the
// flags name.
func (f *runFlags) chooseTasks(root repo) ([]task.Task, error) {
	all, err := f.load(root)
	if err != nil {
		return nil, err
	}
	chosen := pick(all, []string{f.suite}, []string{f.task})
	if len(chosen) == 0 {
		return nil, fmt.Errorf("no task is named %q or in the suite %q", f.task, f.suite)
	}
	return chosen, nil
}

// printTrials prints the trials a run would play.
func (f *runFlags) printTrials(out io.Writer, tasks []task.Task) {
	n := 0
	for _, t := range tasks {
		for i := 1; i <= f.trials; i++ {
			n++
			fmt.Fprintf(out, "%s #%d  model=%s effort=%s variant=%s limit=%ds\n",
				t.ID, i, f.model, cmp.Or(f.effort, "-"), cmp.Or(f.variant, "-"), t.LimitSeconds)
		}
	}
	fmt.Fprintf(out, "%d trials, started under a cap of $%.2f\n", n, f.maxCost)
}

// newRunner is the runner of the flags' run, in the folder they name or in one
// named by the time. It builds gotato into the folder unless they name one.
func (f *runFlags) newRunner(ctx context.Context, root repo, tasks []task.Task, rates catalog.Rates) (*runner, error) {
	dir := f.out
	if dir == "" {
		results, err := root.folder("", resultsDir)
		if err != nil {
			return nil, fmt.Errorf("the run's folder: %w", err)
		}
		dir = filepath.Join(results, runStamp())
	}
	played := newRun(root, dir, tasks)
	if err := played.isNew(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, err
	}
	bin := f.gotato
	if bin == "" {
		harness, err := root.folder("", harnessDir)
		if err != nil {
			return nil, fmt.Errorf("the harness to build: %w", err)
		}
		if bin, err = adapter.BuildGotato(ctx, harness, dir); err != nil {
			return nil, err
		}
	}
	env := baseEnv(bin, f.variant, f.model, rates)
	env.Effort = f.effort
	return &runner{
		adapter: &adapter.Gotato{Binary: bin, NoSubagents: f.noSubagents},
		run:     played, env: env, checkLimit: checkLimit,
	}, nil
}
