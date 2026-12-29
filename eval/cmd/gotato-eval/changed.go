package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/jinhuang712/gotato/models/catalog"
)

// changeTrials is the trials of each task on each side by default, so a
// reading is told apart from noise.
const changeTrials = 3

// changedFlags are the flags of changed.
type changedFlags struct {
	base    string
	tasks   []string
	trials  int
	maxCost float64
	dryRun  bool
	// on is the model --on names for each wire.
	on map[catalog.Wire]string
}

// newChangedFlags are the flags of changed with none given.
func newChangedFlags() changedFlags {
	return changedFlags{trials: changeTrials, on: map[catalog.Wire]string{}}
}

// bindChanged is changed: it plays the tasks a change moves on the change's base
// and on the change, the two sides' trials in turn with the newest baseline's
// model, and prints the two side by side. The tasks are the ones --task names,
// or else the ones the files the branch touched choose. A change to the code of
// a wire also plays the suite smoke on a model of that wire, the one --on names.
// It fails when a task that passed on the base passes no trial of the change,
// and when a trial of the change gets no answer from the model.
func bindChanged(fs *flag.FlagSet) action {
	f := newChangedFlags()
	f.bind(fs)
	return func(ctx context.Context, _ []string, out io.Writer) error {
		if err := f.check(); err != nil {
			return err
		}
		root := currentRepo()
		if root == "" {
			return errOutside
		}
		p := changePlan{repo: root, stamp: runStamp(), trials: f.trials, catalog: catalog.Embedded()}
		if err := p.prepare(ctx, f, out); err != nil || len(p.comparisons) == 0 || f.dryRun {
			return err
		}
		return p.play(ctx, f.maxCost, out)
	}
}

// bind declares the flags of changed.
func (f *changedFlags) bind(fs *flag.FlagSet) {
	fs.StringVar(&f.base, "base", "", "the `branch` the work was forked from (default the base the worktree tool recorded)")
	fs.Func("task", "play the task of this `ID`, the one the change means to move; repeat it for more", func(id string) error {
		f.tasks = append(f.tasks, id)
		return nil
	})
	fs.Func("on", "the model of a wire, as `wire=provider/model`, that a change of the wire's code plays on; repeat it for more", f.setOn)
	fs.IntVar(&f.trials, "trials", f.trials, "trials of each task on each side")
	fs.Float64Var(&f.maxCost, "max-cost", 0, "start no trial estimated to take the cost of both sides' trials past this many US dollars (required unless -n)")
	fs.BoolVar(&f.dryRun, "n", false, "print the plan and play nothing")
}

// check reports flags that changed cannot play with.
func (f *changedFlags) check() error {
	switch {
	case f.trials < minMarked:
		return fmt.Errorf("--trials must be at least %d, since a reading is marked only with that many on each side", minMarked)
	case !f.dryRun && f.maxCost <= 0:
		return errNoCap
	}
	return nil
}

// setOn records an --on.
func (f *changedFlags) setOn(value string) error {
	w, model, err := parseOn(catalog.Embedded(), value)
	if err != nil {
		return err
	}
	if _, dup := f.on[w]; dup {
		return fmt.Errorf("--on names a model of %s twice", w)
	}
	f.on[w] = model
	return nil
}
