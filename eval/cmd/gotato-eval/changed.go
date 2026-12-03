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

	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/models/catalog"
)

// trigger is a set of files and what a change of one of them runs, as the
// table "What a change runs" of docs/harness/specs/eval.md says.
type trigger struct {
	// paths are prefixes of a file's path from the repository's root.
	paths []string
	// light are the suites played once, by whoever made the change.
	light []string
	// heavy are the suites proposed to the maintainer, heavyTrials each.
	heavy []string
}

// heavyTrials is how many trials of each task the heavy part proposes, so a
// reading is told apart from noise.
const heavyTrials = 3

// triggers are the files whose change shows in what the model sees or does.
// Any other file runs no trial: its Tier 0 tests cover it.
var triggers = []trigger{
	// The tools of a machine, their descriptions and the cutting of their output.
	{paths: []string{"harness/sandbox/"}, light: []string{"smoke", "edit"}},
	// The protocol tools and the instruction.
	{paths: []string{"harness/protocol/", "harness/registry/instruction.go"}, light: []string{"smoke"}},
	// How the rules and skills of a folder are found and loaded.
	{paths: []string{"harness/registry/"}, light: []string{"configuration"}},
	// The Context, compaction and caching.
	{
		paths: []string{
			"core/context", "core/segment", "core/spill",
			"runtime/record/compact", "runtime/record/auto_compact", "runtime/record/context",
			"runtime/record/segment", "runtime/record/read_segment",
			"runtime/host/compact", "models/wire/cachekey",
		},
		light: []string{"smoke"},
		heavy: []string{"smoke", "context"},
	},
}

// tasksDir is the folder of the tasks, from the repository's root; a changed
// task is played once.
const tasksDir = "eval/tasks/"

// choice is what a set of changed files runs.
type choice struct {
	// light and heavy are the suites of each part, each named once.
	light, heavy []string
	// tasks are the ids of the changed tasks, played with the light part.
	tasks []string
	// files are the changed files that chose something, a task's by its
	// folder.
	files []string
}

// empty reports whether the choice runs nothing.
func (c choice) empty() bool { return len(c.light)+len(c.heavy)+len(c.tasks) == 0 }

// choose reads what files run. A changed task's files are named by its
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

// add adds what a change of file runs, and reports whether it runs anything.
func (c *choice) add(file string) bool {
	chose := false
	if id, ok := changedTask(file); ok {
		c.tasks = addOnce(c.tasks, id)
		chose = true
	}
	for _, t := range triggers {
		if slices.ContainsFunc(t.paths, func(p string) bool { return strings.HasPrefix(file, p) }) {
			c.light = addOnce(c.light, t.light...)
			c.heavy = addOnce(c.heavy, t.heavy...)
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
	maxCost float64
	dryRun  bool
}

// changedCommand is changed: it reads the files the branch touched since its
// base, plays the light part they choose once with the newest baseline's
// model, reads the run beside that baseline, and prints the heavy part as a
// proposal with its cost. It fails when a task that passed in the baseline
// passes no trial of the run.
func changedCommand(ctx context.Context, args []string, out io.Writer) error {
	f, err := parseChangedFlags(args, out)
	if err != nil {
		return err
	}
	root := repoRoot()
	if root == "" {
		return errors.New("changed: not inside the repository")
	}
	files, base, err := changedFiles(root, f.base)
	if err != nil {
		return err
	}
	c := choose(files)
	fmt.Fprintf(out, "changed since %s: %d files, of which these choose trials:\n", base, len(files))
	if c.empty() {
		fmt.Fprintln(out, "no trial: nothing touched changes what the model sees or does")
		return nil
	}
	all, err := task.LoadAll(filepath.Join(root, "eval", "tasks"))
	if err != nil {
		return err
	}
	kept, err := newestBaseline(filepath.Join(root, "eval", "baselines"))
	if err != nil {
		return err
	}
	baseline, err := readSide(kept)
	if err != nil {
		return err
	}
	p := changedPlan{
		choice: c, root: root, baseline: baseline, model: envValue(baseline.lines, modelField),
		lightTasks: pick(all, c.light, c.tasks), heavyTasks: pick(all, c.heavy, nil),
	}
	if p.model == notReported || strings.Contains(p.model, ",") {
		return fmt.Errorf("changed: the baseline %s names no single model: %s", kept, p.model)
	}
	printChoice(out, p)
	if len(p.lightTasks) == 0 || f.dryRun {
		return nil
	}
	return playLight(ctx, p, f.maxCost, out)
}

// changedPlan is what changed runs, and what it reads the run beside.
type changedPlan struct {
	choice
	// root is the repository's root.
	root string
	// lightTasks and heavyTasks are the tasks of each part.
	lightTasks, heavyTasks []task.Task
	// baseline is the newest kept run, and model the model it played.
	baseline side
	model    string
}

// parseChangedFlags reads the flags of changed.
func parseChangedFlags(args []string, out io.Writer) (changedFlags, error) {
	var f changedFlags
	fs := flag.NewFlagSet("changed", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&f.base, "base", "", "the branch the work was forked from (default the base the worktree tool recorded)")
	fs.Float64Var(&f.maxCost, "max-cost", 0, "start no trial once the trials cost this many US dollars (required unless -n)")
	fs.BoolVar(&f.dryRun, "n", false, "print the choice and run nothing")
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	if fs.NArg() > 0 {
		return f, fmt.Errorf("changed: unexpected %q", fs.Arg(0))
	}
	if !f.dryRun && f.maxCost <= 0 {
		return f, errors.New("--max-cost is required, in US dollars")
	}
	return f, nil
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

// printChoice prints the files that chose, then the light part and the heavy
// part, each with its tasks and its cost at the baseline's cost per trial.
func printChoice(out io.Writer, p changedPlan) {
	for _, f := range p.files {
		fmt.Fprintf(out, "  %s\n", f)
	}
	fmt.Fprintf(out, "light (Tier 1, 1 trial each, %s, about $%.4f): %s\n",
		p.model, estimate(p.baseline.report, p.lightTasks, 1), ids(p.lightTasks))
	if len(p.heavyTasks) > 0 {
		fmt.Fprintf(out, "heavy (Tier 2, %d trials each, for the maintainer to approve, about $%.4f): the suites %s: %s\n",
			heavyTrials, estimate(p.baseline.report, p.heavyTasks, heavyTrials), strings.Join(p.heavy, ", "), ids(p.heavyTasks))
	}
	fmt.Fprintf(out, "baseline: %s\n", p.baseline.path)
}

// ids is the tasks' ids, joined.
func ids(tasks []task.Task) string {
	names := make([]string, len(tasks))
	for i, t := range tasks {
		names[i] = t.ID
	}
	return strings.Join(names, ", ")
}

// playLight plays each task of the light part once with the baseline's
// model, under maxCost, and prints the run beside the baseline.
func playLight(ctx context.Context, p changedPlan, maxCost float64, out io.Writer) error {
	rates, err := ratesOf(catalog.Embedded(), p.model)
	if err != nil {
		return err
	}
	r, err := newRunner(ctx, runFlags{model: p.model, trials: 1, maxCost: maxCost}, p.root, rates, out)
	if err != nil {
		return err
	}
	played := r.runAll(ctx, p.lightTasks)
	if played != nil && !errors.Is(played, errCostCap) {
		return played
	}
	run, err := readSide(r.dir)
	if err != nil {
		return err
	}
	fmt.Fprintln(out)
	if err := printDiff(out, p.baseline, run); err != nil {
		return err
	}
	return errors.Join(played, lostPasses(p.baseline, run))
}
