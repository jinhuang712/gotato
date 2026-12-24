package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
)

// changePlan is what changed plays, and against what.
type changePlan struct {
	repo repo
	// base is the branch the change was forked from, and fork the commit,
	// which the base side is built from.
	base, fork string
	// stamp is the start of the name of every run of the plan.
	stamp   string
	trials  int
	catalog catalog.Catalog
	// model is the newest baseline's model, and costs what its trials cost.
	model string
	costs *costs
	// comparisons are what is played, and skipped the lines for what the change
	// touches and no model can play.
	comparisons []comparison
	skipped     []string
}

// prepare finds the change's fork and what it plays, and prints the comparisons
// with their cost, estimated from the baseline's.
func (p *changePlan) prepare(ctx context.Context, f changedFlags, out io.Writer) error {
	files, base, err := changedFiles(ctx, p.repo, f.base)
	if err != nil {
		return err
	}
	p.base = base
	if p.fork, err = git(ctx, p.repo, "merge-base", base, "HEAD"); err != nil {
		return err
	}
	all, err := task.LoadAll(p.repo.path(tasksDir))
	if err != nil {
		return err
	}
	sel, err := chooseChange(out, all, files, f.tasks)
	if err != nil || len(sel.tasks)+len(sel.wires) == 0 {
		return err
	}
	if err := p.readBaseline(); err != nil {
		return err
	}
	p.addComparisons(sel, pick(all, []string{wireSuite}, nil), f.on)
	p.print(out)
	return nil
}

// readBaseline takes the model and the costs of the newest kept run.
func (p *changePlan) readBaseline() error {
	kept, err := newestBaseline(p.repo.path(baselinesDir))
	if err != nil {
		return err
	}
	models := kept.models()
	if len(models) != 1 {
		return fmt.Errorf("the baseline %s names no single model: %q", kept.path, models)
	}
	p.model, p.costs = models[0], costsOf(kept)
	return nil
}

// newestBaseline is the run kept in dir whose trials were played last, each
// trial stating when.
func newestBaseline(dir string) (*run, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*"+runExt))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no baseline is kept in %s", dir)
	}
	runs := make([]*run, len(files))
	for i, file := range files {
		if runs[i], err = readRun(file); err != nil {
			return nil, err
		}
	}
	return slices.MaxFunc(runs, func(a, b *run) int { return a.lastPlayed().Compare(b.lastPlayed()) }), nil
}

// addComparisons plans what sel plays: smoke, the tasks of wireSuite, for each
// touched wire on the model --on names, or else on the baseline's when it is on
// that wire; and the other tasks on the baseline's model.
func (p *changePlan) addComparisons(sel selection, smoke []task.Task, on map[catalog.Wire]string) {
	baseWire, _ := wireOfModel(p.catalog, p.model)
	rest := sel.tasks
	for _, w := range allWires {
		if !slices.Contains(sel.wires, w) {
			continue
		}
		model, named := on[w]
		if !named && w == baseWire {
			model = p.model
		}
		if model == "" {
			p.skipped = append(p.skipped, fmt.Sprintf("%s: not played, no model of this wire; name one with --on %s=<provider>/<model>", w, w))
			continue
		}
		p.compare(w, model, smoke)
		if model == p.model {
			rest = without(rest, smoke)
		}
	}
	p.compare("", p.model, rest)
}

// compare plans tasks on model, or says why they are not played.
func (p *changePlan) compare(w catalog.Wire, model string, tasks []task.Task) {
	// [LIMITATION] a suite with no task plays nothing, and says nothing.
	if len(tasks) == 0 {
		return
	}
	c := comparison{wire: w, model: model, tasks: tasks}
	rates, err := ratesOf(p.catalog, model)
	if err != nil {
		p.skipped = append(p.skipped, fmt.Sprintf("%s: not played, %s", c.label(), err))
		return
	}
	c.rates = rates
	c.base, c.head = p.newRun(c, baseSide), p.newRun(c, headSide)
	p.comparisons = append(p.comparisons, c)
}

// newRun is the run of a side of c.
func (p *changePlan) newRun(c comparison, side string) *run {
	return newRun(p.repo, p.repo.path(resultsDir, c.runName(p.stamp, side)), c.tasks)
}

// without is tasks less those of played, so a task a wire's comparison already
// plays on the baseline's model is not played twice.
func without(tasks, played []task.Task) []task.Task {
	var kept []task.Task
	for _, t := range tasks {
		if !slices.ContainsFunc(played, func(o task.Task) bool { return o.ID == t.ID }) {
			kept = append(kept, t)
		}
	}
	return kept
}

// cost is what both sides of c cost at the baseline's cost per trial, taken at
// the rates of c's model.
func (p *changePlan) cost(c comparison) float64 {
	oneSide := 0.0
	for _, t := range c.tasks {
		oneSide += p.costs.estimate(t.ID, pricedModel{name: c.model, rates: c.rates}) * float64(p.trials)
	}
	return 2 * oneSide
}

// print says what changed plays: each comparison with its tasks and cost, each
// thing it skips, and the total.
func (p *changePlan) print(out io.Writer) {
	fmt.Fprintf(out, "%s: %s at %s, against %s: this tree; %d trials of each task on each side\n",
		baseSide, p.base, shortCommit(p.fork), headSide, p.trials)
	total := 0.0
	for _, c := range p.comparisons {
		note := ""
		if strings.HasPrefix(c.model, provider.ChatGPT+"/") {
			note = "; the model draws on the person's plan, and its cost is read at the API's rates"
		}
		fmt.Fprintf(out, "%s: tasks %s, about %s%s\n", c.label(), ids(c.tasks), cost(p.cost(c)), note)
		total += p.cost(c)
	}
	for _, line := range p.skipped {
		fmt.Fprintln(out, line)
	}
	if len(p.comparisons) > 1 {
		fmt.Fprintf(out, "in all, about %s\n", cost(total))
	}
}

// play builds gotato on each side, plays each trial of each comparison on the
// base and on the change, starting the two together when the machine and
// maxCost, which holds for all of them, allow, and reports each comparison.
func (p *changePlan) play(ctx context.Context, maxCost float64, out io.Writer) error {
	baseBin, err := p.buildSide(ctx, baseSide)
	if err != nil {
		return err
	}
	headBin, err := p.buildSide(ctx, headSide)
	if err != nil {
		return err
	}
	var all []slot
	for _, c := range p.comparisons {
		all = append(all, slotsOf(c.tasks, p.trials, c.runner(c.base, baseBin, baseSide), c.runner(c.head, headBin, headSide))...)
	}
	played := newPool(maxCost, out, p.costs).play(ctx, all)
	if played != nil && !errors.Is(played, errCostCap) {
		return played
	}
	failures := []error{played}
	for _, c := range p.comparisons {
		failures = append(failures, c.report(out))
	}
	return errors.Join(failures...)
}
