package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/jinhuang712/gotato/models/catalog"
)

// minTrials is the fewest trials of a side, since diff marks a reading only
// with that many on each side.
const minTrials = minMarked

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

// parseChangedFlags reads the flags of changed.
func parseChangedFlags(args []string, out io.Writer) (changedFlags, error) {
	f := changedFlags{trials: changeTrials, on: map[catalog.Wire]string{}}
	fs := flag.NewFlagSet("changed", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&f.base, "base", "", "the branch the work was forked from (default the base the worktree tool recorded)")
	fs.Func("task", "play this task, the one the change means to move; repeat it for more", func(id string) error {
		f.tasks = append(f.tasks, id)
		return nil
	})
	fs.Func("on", "the model of a wire, as <wire>=<provider>/<model>, that a change of the wire's code plays on; repeat it for more", f.setOn)
	fs.IntVar(&f.trials, "trials", f.trials, "trials of each task on each side")
	fs.Float64Var(&f.maxCost, "max-cost", 0, "start no trial once both sides' trials cost this many US dollars (required unless -n)")
	fs.BoolVar(&f.dryRun, "n", false, "print the plan and play nothing")
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	switch {
	case fs.NArg() > 0:
		return f, fmt.Errorf("changed: unexpected %q", fs.Arg(0))
	case f.trials < minTrials:
		return f, fmt.Errorf("--trials must be at least %d, since a reading is marked only with that many on each side", minTrials)
	case !f.dryRun && f.maxCost <= 0:
		return f, errors.New("--max-cost is required, in US dollars")
	}
	return f, nil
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

// changeTrials is the trials of each task on each side by default, so a
// reading is told apart from noise.
const changeTrials = 3
