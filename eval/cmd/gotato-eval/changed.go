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

// The two sides of a comparison: the change's base, and the change.
const (
	baseSide = "base"
	headSide = "head"
)

// costPerTrial is the cost of one trial of each task the baseline holds, and
// of an average trial for a task it does not hold.
func costPerTrial(baseline runReport) (byTask map[string]float64, average float64) {
	byTask = map[string]float64{}
	for _, s := range baseline.Tasks {
		if s.CostUSD != nil && s.Trials > 0 {
			byTask[s.Task] = *s.CostUSD / float64(s.Trials)
		}
	}
	if t := baseline.Total; t.CostUSD != nil && t.Trials > 0 {
		average = *t.CostUSD / float64(t.Trials)
	}
	return byTask, average
}

// estimate is what trials of each of tasks would cost at the baseline's cost
// per trial.
func estimate(baseline runReport, tasks []task.Task, trials int) float64 {
	byTask, average := costPerTrial(baseline)
	sum := 0.0
	for _, t := range tasks {
		cost, ok := byTask[t.ID]
		if !ok {
			cost = average
		}
		sum += cost * float64(trials)
	}
	return sum
}

// newestBaseline is the kept file of dir whose name sorts last; a kept name
// starts with its date.
func newestBaseline(dir string) (string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", fmt.Errorf("no baseline is kept in %s", dir)
	}
	slices.Sort(files)
	return files[len(files)-1], nil
}

// changedCommand is changed: it plays the tasks a change moves on the
// change's base and on the change, the two sides' trials in turn with the
// newest baseline's model, and prints the two side by side. The tasks are
// the ones --task names, or else the ones the files the branch touched
// choose. A change to the code of a wire also plays the suite smoke on a
// model of that wire, the one --on names. It fails when a task that passed
// on the base passes no trial of the change.
func changedCommand(ctx context.Context, args []string, out io.Writer) error {
	f, err := parseChangedFlags(args, out)
	if err != nil {
		return err
	}
	root := repoRoot()
	if root == "" {
		return errors.New("changed: not inside the repository")
	}
	p, err := planChange(root, f, out)
	if err != nil || len(p.plays) == 0 || f.dryRun {
		return err
	}
	return playBoth(ctx, p, f.maxCost, out)
}

// changePlan is what changed plays, and against what.
type changePlan struct {
	// root is the repository's root, and fork the commit the change was
	// forked from, which the base side is built from.
	root, fork string
	trials     int
	// plays are the models the change is played on, each with its tasks.
	plays []play
	// skipped are the lines for the touched wires that have no model.
	skipped []string
	// baseline is the newest kept run, which gives the model and the cost
	// per trial.
	baseline side
	model    string
}

// planChange finds the change's fork and what it plays, and prints the plays
// with their cost at the baseline's cost per trial.
func planChange(root string, f changedFlags, out io.Writer) (changePlan, error) {
	files, base, err := changedFiles(root, f.base)
	if err != nil {
		return changePlan{}, err
	}
	fork, err := git(root, "merge-base", base, "HEAD")
	if err != nil {
		return changePlan{}, err
	}
	all, err := task.LoadAll(filepath.Join(root, "eval", "tasks"))
	if err != nil {
		return changePlan{}, err
	}
	p := changePlan{root: root, fork: fork, trials: f.trials}
	sel, err := chooseChange(out, all, files, f.tasks)
	if err != nil || len(sel.tasks)+len(sel.wires) == 0 {
		return p, err
	}
	if err = p.readBaseline(); err != nil {
		return p, err
	}
	p.addPlays(all, sel, f.on)
	p.print(out, base)
	return p, nil
}

// readBaseline reads the newest kept run, and the one model it names.
func (p *changePlan) readBaseline() (err error) {
	kept, err := newestBaseline(filepath.Join(p.root, "eval", "baselines"))
	if err != nil {
		return err
	}
	if p.baseline, err = readSide(kept); err != nil {
		return err
	}
	if p.model = envValue(p.baseline.lines, modelField); p.model == notReported || strings.Contains(p.model, ",") {
		return fmt.Errorf("changed: the baseline %s names no single model: %s", kept, p.model)
	}
	return nil
}

// addPlays makes the plays of sel: the suite wireSuite on the model of each
// wire it touches, and its other tasks on the baseline's model.
func (p *changePlan) addPlays(all []task.Task, sel selection, on map[catalog.Wire]string) {
	cat := catalog.Embedded()
	plays, skipped := wirePlays(cat, sel.wires, on, p.model, pick(all, []string{wireSuite}, nil))
	rest := sel.tasks
	for _, pl := range plays {
		// [LIMITATION] a suite with no task plays nothing, and says nothing.
		if len(pl.tasks) == 0 {
			continue
		}
		p.plays = append(p.plays, pl)
		if pl.model == p.model {
			rest = without(rest, pl.tasks)
		}
	}
	if len(rest) > 0 {
		p.plays = append(p.plays, play{model: p.model, tasks: rest, rates: ratesOrNone(cat, p.model)})
	}
	p.skipped = skipped
}

// without is tasks less those of played, so a task a wire's play already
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

// cost is what both sides of pl cost at the baseline's cost per trial.
func (p changePlan) cost(pl play) float64 {
	return 2 * estimate(p.baseline.report, pl.tasks, p.trials)
}

// print says what changed plays: each play with its tasks and cost, each
// touched wire that has no model, and the total.
func (p changePlan) print(out io.Writer, base string) {
	fmt.Fprintf(out, "%s: %s at %s, against %s: this tree; %d trials of each task on each side\n",
		baseSide, base, shortCommit(p.fork), headSide, p.trials)
	total := 0.0
	for _, pl := range p.plays {
		note := ""
		if strings.HasPrefix(pl.model, provider.ChatGPT+"/") {
			note = "; the model draws on the person's plan, and its cost is read at the API's rates"
		} else if pl.rates == nil {
			note = "; the model has no rates in the catalog, so it does not play"
		}
		fmt.Fprintf(out, "%s: tasks %s, about $%.4f%s\n", pl.label(), ids(pl.tasks), p.cost(pl), note)
		total += p.cost(pl)
	}
	for _, line := range p.skipped {
		fmt.Fprintln(out, line)
	}
	if len(p.plays) > 1 {
		fmt.Fprintf(out, "in all, about $%.4f\n", total)
	}
}

// ids is the tasks' ids, joined.
func ids(tasks []task.Task) string {
	names := make([]string, len(tasks))
	for i, t := range tasks {
		names[i] = t.ID
	}
	return strings.Join(names, ", ")
}
