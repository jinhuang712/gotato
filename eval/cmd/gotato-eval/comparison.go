package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/jinhuang712/gotato/eval/adapter"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/models/catalog"
)

// The two sides of a comparison: the change's base, and the change. Each is
// the variant of its run.
const (
	baseSide = "base"
	headSide = "head"
)

// comparison is the trials of tasks on one model, on the change's base and on
// the change.
type comparison struct {
	// wire is the wire the comparison is for; empty is that of the tasks the
	// triggers choose, on the baseline's model.
	wire  catalog.Wire
	model string
	rates catalog.Rates
	tasks []task.Task
	// base and head are the runs of the two sides, with no trial until they
	// are played.
	base, head *run
}

// label says what the comparison is, for the lines that print its plan and
// its result.
func (c comparison) label() string {
	if c.wire == "" {
		return "on the baseline's model " + c.model
	}
	return "on " + string(c.wire) + " with " + c.model
}

// runName is the name of the folder and of the record of a side: the wire is
// in it, but for the comparison on the baseline's model.
func (c comparison) runName(stamp, side string) string {
	if c.wire == "" {
		return stamp + "-" + side
	}
	return stamp + "-" + string(c.wire) + "-" + side
}

// runner plays the run of a side of c with the gotato at bin.
func (c comparison) runner(of *run, bin, side string) *runner {
	return &runner{
		adapter: &adapter.Gotato{Binary: bin}, run: of,
		env: baseEnv(bin, side, c.model, c.rates), checkLimit: checkLimit,
	}
}

// report prints the two sides beside each other, or the one that played alone.
// It fails when a task that passed on the base passes no trial of the change,
// and when a trial of the change got no answer: a change that stops the agent
// from starting must fail. A base may lack a provider that the change adds, so
// its silence is printed and no failure.
func (c comparison) report(out io.Writer) error {
	fmt.Fprintf(out, "\n%s\n", c.label())
	if err := c.base.noAnswers(); err != nil {
		fmt.Fprintf(out, "%s: %s\n", baseSide, err)
	}
	var silent error
	if err := c.head.noAnswers(); err != nil {
		silent = fmt.Errorf("%s: %w", headSide, err)
	}
	switch base, head := len(c.base.trials) > 0, len(c.head.trials) > 0; {
	case !base && !head:
		fmt.Fprintln(out, "not played")
		return silent
	case !base:
		fmt.Fprintf(out, "%s has no trial, so %s stands alone, recorded in %s\n", baseSide, headSide, c.head.record)
		return silent
	case !head:
		fmt.Fprintf(out, "%s has no trial, so %s stands alone, recorded in %s\n", headSide, baseSide, c.base.record)
		return silent
	}
	if err := printDiff(out, c.base, c.head); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nrecorded in %s and %s; commit them with the change\n", c.base.record, c.head.record)
	return errors.Join(silent, lostPasses(c.base, c.head))
}
