package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/eval/adapter"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/models/catalog"
)

// trigger is a set of files and the suites a change of one of them plays,
// as the table "What a change runs" of docs/harness/specs/eval.md says.
type trigger struct {
	// paths are prefixes of a file's path from the repository's root.
	paths []string
	// suites are the suites whose readings the change moves.
	suites []string
}

// triggers are the files whose change shows in what the model sees or does.
// Any other file plays no trial: its Tier 0 tests cover it.
var triggers = []trigger{
	// The tools of a machine, their descriptions and the cutting of their output.
	{paths: []string{"harness/sandbox/"}, suites: []string{"smoke", "edit"}},
	// The protocol tools and the instruction.
	{paths: []string{"harness/protocol/", "harness/registry/instruction.go"}, suites: []string{"smoke"}},
	// How the rules and skills of a folder are found and loaded.
	{paths: []string{"harness/registry/"}, suites: []string{"configuration"}},
	// The Context, compaction and caching.
	{
		paths: []string{
			"core/context", "core/segment", "core/spill",
			"runtime/record/compact", "runtime/record/auto_compact", "runtime/record/context",
			"runtime/record/segment", "runtime/record/read_segment",
			"runtime/host/compact", "models/wire/cachekey",
		},
		suites: []string{"context"},
	},
}

// tasksDir is the folder of the tasks, from the repository's root; a changed
// task is played itself.
const tasksDir = "eval/tasks/"

// The two sides of a comparison: the change's base, and the change.
const (
	baseSide = "base"
	headSide = "head"
)

// minTrials is the fewest trials of a side, since diff marks a reading only
// with that many on each side.
const minTrials = minMarked

// choice is what a set of changed files plays.
type choice struct {
	// suites are the suites the files choose, each named once.
	suites []string
	// tasks are the ids of the changed tasks.
	tasks []string
	// files are the changed files that chose something, a task's by its
	// folder.
	files []string
}

// choose reads what files play. A changed task's files are named by its
// folder, once.
func choose(files []string) choice {
	var c choice
	for _, f := range files {
		if runsNothing(f) || !c.add(f) {
			continue
		}
		if id, ok := changedTask(f); ok {
			f = tasksDir + id + "/"
		}
		c.files = addOnce(c.files, f)
	}
	return c
}

// runsNothing reports whether file is a test, test data or a document.
func runsNothing(file string) bool {
	return strings.HasSuffix(file, "_test.go") || strings.HasSuffix(file, ".md") || strings.Contains(file, "/testdata/")
}

// add adds what a change of file plays, and reports whether it plays anything.
func (c *choice) add(file string) bool {
	chose := false
	if id, ok := changedTask(file); ok {
		c.tasks = addOnce(c.tasks, id)
		chose = true
	}
	for _, t := range triggers {
		if slices.ContainsFunc(t.paths, func(p string) bool { return strings.HasPrefix(file, p) }) {
			c.suites = addOnce(c.suites, t.suites...)
			chose = true
		}
	}
	return chose
}

// changedTask is the id of the task that holds file, if it is in one.
func changedTask(file string) (string, bool) {
	rest, ok := strings.CutPrefix(file, tasksDir)
	if !ok {
		return "", false
	}
	id, _, inFolder := strings.Cut(rest, "/")
	return id, inFolder && id != ""
}

// addOnce appends each value list does not hold yet.
func addOnce(list []string, values ...string) []string {
	for _, v := range values {
		if !slices.Contains(list, v) {
			list = append(list, v)
		}
	}
	return list
}

// pick is the tasks of all that are in one of suites or named by ids, in the
// order of all.
func pick(all []task.Task, suites, ids []string) []task.Task {
	var out []task.Task
	for _, t := range all {
		if slices.Contains(ids, t.ID) || slices.ContainsFunc(suites, t.InSuite) {
			out = append(out, t)
		}
	}
	return out
}

// named is the tasks of all that ids name, or an error naming one no task
// has.
func named(all []task.Task, ids []string) ([]task.Task, error) {
	for _, id := range ids {
		if !slices.ContainsFunc(all, func(t task.Task) bool { return t.ID == id }) {
			return nil, fmt.Errorf("changed: no task is named %q", id)
		}
	}
	return pick(all, nil, ids), nil
}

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

// changedFlags are the flags of changed.
type changedFlags struct {
	base    string
	tasks   []string
	trials  int
	maxCost float64
	dryRun  bool
}

// changedCommand is changed: it plays the tasks a change moves on the
// change's base and on the change, the two sides' trials in turn with the
// newest baseline's model, and prints the two side by side. The tasks are
// the ones --task names, or else the ones the files the branch touched
// choose. It fails when a task that passed on the base passes no trial of
// the change.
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
	if err != nil || len(p.tasks) == 0 || f.dryRun {
		return err
	}
	return playBoth(ctx, p, f.maxCost, out)
}

// parseChangedFlags reads the flags of changed.
func parseChangedFlags(args []string, out io.Writer) (changedFlags, error) {
	f := changedFlags{trials: changeTrials}
	fs := flag.NewFlagSet("changed", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&f.base, "base", "", "the branch the work was forked from (default the base the worktree tool recorded)")
	fs.Func("task", "play this task, the one the change means to move; repeat it for more", func(id string) error {
		f.tasks = append(f.tasks, id)
		return nil
	})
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

// changeTrials is the trials of each task on each side by default, so a
// reading is told apart from noise.
const changeTrials = 3

// changePlan is what changed plays, and against what.
type changePlan struct {
	// root is the repository's root, and fork the commit the change was
	// forked from, which the base side is built from.
	root, fork string
	tasks      []task.Task
	trials     int
	// baseline is the newest kept run, which gives the model and the cost
	// per trial.
	baseline side
	model    string
}

// planChange finds the change's fork and its tasks, and prints them with
// their cost at the baseline's cost per trial.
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
	if p.tasks, err = chooseChange(out, all, files, f.tasks); err != nil || len(p.tasks) == 0 {
		return p, err
	}
	kept, err := newestBaseline(filepath.Join(root, "eval", "baselines"))
	if err != nil {
		return p, err
	}
	if p.baseline, err = readSide(kept); err != nil {
		return p, err
	}
	if p.model = envValue(p.baseline.lines, modelField); p.model == notReported || strings.Contains(p.model, ",") {
		return p, fmt.Errorf("changed: the baseline %s names no single model: %s", kept, p.model)
	}
	fmt.Fprintf(out, "%s: %s at %s, against %s: this tree; %d trials of each task on each side, with %s, about $%.4f\n",
		baseSide, base, shortCommit(fork), headSide, p.trials, p.model, 2*estimate(p.baseline.report, p.tasks, p.trials))
	fmt.Fprintf(out, "tasks: %s\n", ids(p.tasks))
	return p, nil
}

// chooseChange is the tasks the flags name, or else the ones files choose,
// after printing the files that chose them.
func chooseChange(out io.Writer, all []task.Task, files, flagged []string) ([]task.Task, error) {
	if len(flagged) > 0 {
		fmt.Fprintf(out, "%d files changed; the tasks are the ones --task names\n", len(files))
		return named(all, flagged)
	}
	c := choose(files)
	fmt.Fprintf(out, "%d files changed, of which these choose tasks:\n", len(files))
	for _, f := range c.files {
		fmt.Fprintf(out, "  %s\n", f)
	}
	tasks := pick(all, c.suites, c.tasks)
	if len(tasks) == 0 {
		fmt.Fprintln(out, "no trial: nothing touched changes what the model sees or does; name a task with --task to play one")
	}
	return tasks, nil
}

// changedFiles is what the branch committed since base and what the working
// tree holds beside it, as scripts/check-changed.sh reads them, and the base
// it read them against.
func changedFiles(root, base string) ([]string, string, error) {
	if base == "" {
		branch, err := git(root, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return nil, "", err
		}
		if base, _ = git(root, "config", "branch."+branch+".wtBase"); base == "" {
			return nil, "", errors.New("changed: no base is recorded for this branch; name one with --base")
		}
	}
	var files []string
	for _, args := range [][]string{
		{"diff", "--name-only", "-z", base + "...HEAD"},
		{"diff", "--name-only", "-z", "HEAD"},
		{"ls-files", "-z", "--others", "--exclude-standard"},
	} {
		text, err := git(root, args...)
		if err != nil {
			return nil, "", err
		}
		files = addOnce(files, splitNames(text)...)
	}
	return files, base, nil
}

// splitNames is the paths of git's output under -z, which ends each with a
// NUL and quotes none, so a name may hold a space.
func splitNames(text string) []string {
	var names []string
	for name := range strings.SplitSeq(text, "\x00") {
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

// git runs a git command in dir and returns its output, trimmed.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	text, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(text)), nil
}

// ids is the tasks' ids, joined.
func ids(tasks []task.Task) string {
	names := make([]string, len(tasks))
	for i, t := range tasks {
		names[i] = t.ID
	}
	return strings.Join(names, ", ")
}

// playBoth builds gotato-run on each side, plays each trial on the base and
// then on the change, under maxCost for both, and prints the two runs side
// by side.
func playBoth(ctx context.Context, p changePlan, maxCost float64, out io.Writer) error {
	rates, err := ratesOf(catalog.Embedded(), p.model)
	if err != nil {
		return err
	}
	stamp := time.Now().Format("20060102-150405")
	var sides [2]*runner
	for i, name := range []string{baseSide, headSide} {
		dir := filepath.Join(p.root, "eval", "results", stamp+"-"+name)
		bin, err := buildSide(ctx, p, name, dir)
		if err != nil {
			return err
		}
		f := runFlags{model: p.model, trials: p.trials, maxCost: maxCost, variant: name, out: dir, gotatoRun: bin}
		if sides[i], err = newRunner(ctx, f, p.root, rates, out); err != nil {
			return err
		}
	}
	played := playInTurn(ctx, p, sides, maxCost)
	if played != nil && !errors.Is(played, errCostCap) {
		return played
	}
	a, err := readSide(sides[0].dir)
	if err != nil {
		return err
	}
	b, err := readSide(sides[1].dir)
	if err != nil {
		return err
	}
	fmt.Fprintln(out)
	if err := printDiff(out, a, b); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nrecorded in %s and %s; commit them with the change\n", sides[0].record, sides[1].record)
	return errors.Join(played, lostPasses(a, b))
}

// buildSide builds gotato-run into dir: the change from the working tree,
// and the base from a checkout of the fork in dir, removed once built.
func buildSide(ctx context.Context, p changePlan, name, dir string) (string, error) {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", err
	}
	if name == headSide {
		return adapter.BuildGotato(ctx, filepath.Join(p.root, "harness"), dir)
	}
	src := filepath.Join(dir, "src")
	if _, err := git(p.root, "worktree", "add", "--detach", src, p.fork); err != nil {
		return "", err
	}
	bin, err := adapter.BuildGotato(ctx, filepath.Join(src, "harness"), dir)
	if _, rmErr := git(p.root, "worktree", "remove", "--force", src); rmErr != nil {
		return "", errors.Join(err, rmErr)
	}
	return bin, err
}

// turn is one trial of a comparison: a task, the trial's number, and the
// side that plays it.
type turn struct {
	task task.Task
	n    int
	side *runner
}

// turns is every trial of the comparison in the order it is played: each
// trial of each task on the base and then on the change, so a drift of the
// provider over the run falls on both sides.
func turns(p changePlan, sides [2]*runner) []turn {
	var all []turn
	for _, t := range p.tasks {
		for n := 1; n <= p.trials; n++ {
			for _, r := range sides {
				all = append(all, turn{task: t, n: n, side: r})
			}
		}
	}
	return all
}

// playInTurn plays the comparison's turns in order, and starts no trial once
// both sides' cost reaches maxCost.
func playInTurn(ctx context.Context, p changePlan, sides [2]*runner, maxCost float64) error {
	all := turns(p, sides)
	for i, tn := range all {
		if spent := sides[0].spent + sides[1].spent; spent >= maxCost {
			fmt.Fprintf(tn.side.log, "stopped: $%.4f spent of the $%.2f cap; %d of %d trials not started\n", spent, maxCost, len(all)-i, len(all))
			return errCostCap
		}
		l, err := tn.side.trial(ctx, tn.task, tn.n)
		if err != nil {
			return err
		}
		fmt.Fprintf(tn.side.log, "%s ", tn.side.env.Variant)
		tn.side.note(l)
	}
	return nil
}
