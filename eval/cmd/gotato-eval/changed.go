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
	"github.com/jinhuang712/gotato/models/provider"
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
	// How view sends an image: its rule, its cutting and its text.
	{
		paths: []string{
			"harness/sandbox/view", "harness/sandbox/image", "harness/sandbox/detail",
			"harness/sandbox/region", "harness/sandbox/tiles",
		},
		suites: []string{"image"},
	},
	// The tools of the web. Their task reads the live web.
	{paths: []string{"harness/web/"}, suites: []string{"web"}},
	// MCP server pool, daemon routes, and MCP adapter. harness/cmd is the module
	// of the commands, which holds the MCP servers and gives them to gotato;
	// harness/mcppool is where an older tree keeps the pool.
	{paths: []string{"adapters/mcp/", "harness/cmd/", "harness/mcppool/", "harness/mcp.go"}, suites: []string{"mcp"}},
	// The protocol tools and the instruction.
	{paths: []string{"harness/protocol/", "harness/registry/instruction.go"}, suites: []string{"smoke"}},
	// The spawn tool: its description, its arguments and what a spawned Session is told.
	{paths: []string{"harness/spawn", "harness/orch.go", "harness/contract/agent.go"}, suites: []string{"delegation"}},
	// How the rules and skills of a folder are found and loaded, and how a
	// rule for some paths reaches the model.
	{
		paths:  []string{"harness/registry/", "harness/rules/", "harness/path_rules.go", "harness/postoffice/rules.go"},
		suites: []string{"configuration"},
	},
	// The Context, compaction and caching.
	{
		paths: []string{
			"core/context", "core/segment", "core/spill",
			"runtime/compaction/compact", "runtime/compaction/auto_compact", "runtime/compaction/context", "runtime/compaction/merge", "runtime/compaction/recap",
			"runtime/compaction/segment", "runtime/compaction/read_segment", "runtime/record/segment",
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
	// wires are the wires whose code the files changed, each once.
	wires []catalog.Wire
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
	chose := c.addWires(file)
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
	// on is the model --on names for each wire.
	on map[catalog.Wire]string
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

// selection is what a change chose to play: tasks on the baseline's model,
// and wires on a model of each.
type selection struct {
	tasks []task.Task
	wires []catalog.Wire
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

// chooseChange is what the flags name, or else what files choose, after
// printing the files that chose it.
func chooseChange(out io.Writer, all []task.Task, files, flagged []string) (selection, error) {
	if len(flagged) > 0 {
		fmt.Fprintf(out, "%d files changed; the tasks are the ones --task names\n", len(files))
		tasks, err := named(all, flagged)
		return selection{tasks: tasks}, err
	}
	c := choose(files)
	fmt.Fprintf(out, "%d files changed, of which these choose tasks:\n", len(files))
	for _, f := range c.files {
		fmt.Fprintf(out, "  %s\n", f)
	}
	sel := selection{tasks: pick(all, c.suites, c.tasks), wires: c.wires}
	if len(sel.tasks)+len(sel.wires) == 0 {
		fmt.Fprintln(out, "no trial: nothing touched changes what the model sees or does; name a task with --task to play one")
	}
	return sel, nil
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
