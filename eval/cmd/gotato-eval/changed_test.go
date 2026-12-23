package main

import (
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/eval/task"
)

// TestChooseByTheFilesTouched checks which task or suite each path selects.
func TestChooseByTheFilesTouched(t *testing.T) {
	cases := []struct {
		name          string
		files         []string
		suites, tasks []string
	}{
		{name: "documents and tests", files: []string{"docs/harness/FEATURES.md", "harness/sandbox/edit_test.go", "harness/sandbox/testdata/a.txt", "eval/tasks/README.md"}},
		{name: "other code", files: []string{"harness/sessions.go", "eval/metrics/metrics.go", "apps/desktop/window/window.go"}},
		{name: "a tool", files: []string{"harness/sandbox/edit.go"}, suites: []string{"smoke", "edit"}},
		{name: "a tool of the web", files: []string{"harness/web/search.go"}, suites: []string{"web"}},
		{name: "how view sends an image", files: []string{"harness/sandbox/detail.go", "harness/sandbox/webp.go", "harness/sandbox/view_test.go"}, suites: []string{"smoke", "edit", "image"}},
		{name: "the MCP adapter", files: []string{"adapters/mcp/transport.go"}, suites: []string{"mcp"}},
		{name: "the MCP servers of the commands", files: []string{"harness/cmd/mcp/pool.go"}, suites: []string{"mcp"}},
		{name: "the entry point of gotato", files: []string{"harness/cmd/gotato/main.go"}, suites: []string{"mcp"}},
		{name: "the module of the commands", files: []string{"harness/cmd/go.mod"}, suites: []string{"mcp"}},
		{name: "a test of the commands", files: []string{"harness/cmd/mcp/pool_test.go"}},
		{name: "the MCP routes", files: []string{"harness/mcp.go"}, suites: []string{"mcp"}},
		{name: "the spawn tool", files: []string{"harness/spawn.go"}, suites: []string{"delegation"}},
		{name: "what spawn names and the tools beside it", files: []string{
			"harness/scenarios.go", "harness/send.go", "harness/send_wait.go",
			"harness/control.go", "harness/peek.go", "harness/contract/peek.go",
		}, suites: []string{"delegation"}},
		{name: "the tools behind call", files: []string{"core/pick.go", "core/callthrough.go", "internal/text/callthrough.go", "harness/offers.go", "harness/postoffice/tools.go"}, suites: []string{"mcp"}},
		{name: "the tool that suggests a rule", files: []string{"harness/remember.go", "harness/contract/rules.go", "harness/contract/letter.go"}, suites: []string{"configuration"}},
		{name: "the arguments of the machine's tools", files: []string{"harness/contract/contract.go"}, suites: []string{"smoke", "edit"}},
		{name: "the instruction", files: []string{"harness/registry/instruction.go"}, suites: []string{"smoke", "configuration"}},
		{name: "instruction rendering", files: []string{"harness/registry/render.go"}, suites: []string{"smoke", "configuration"}},
		{name: "a protocol tool", files: []string{"harness/protocol/updatesession.go"}, suites: []string{"smoke"}},
		{name: "the rule files", files: []string{"harness/rules/order.go"}, suites: []string{"configuration"}},
		{name: "a rule for some paths", files: []string{"harness/path_rules.go", "harness/postoffice/rules.go"}, suites: []string{"configuration"}},
		{name: "the Context", files: []string{"core/context.go", "runtime/compaction/words.go", "runtime/record/settle.go"}, suites: []string{"context"}},
		{name: "a task", files: []string{"eval/tasks/sort-downloads/check.py", "eval/tasks/sort-downloads/files/a.txt"}, tasks: []string{"sort-downloads"}},
	}
	for _, c := range cases {
		got := choose(c.files)
		if c.name == "a task" && !slices.Equal(got.files, []string{"eval/tasks/sort-downloads/"}) {
			t.Errorf("a task's files are named %v, want its folder once", got.files)
		}
		if !slices.Equal(got.suites, c.suites) || !slices.Equal(got.tasks, c.tasks) {
			t.Errorf("%s: chose suites %v, tasks %v; want %v, %v", c.name, got.suites, got.tasks, c.suites, c.tasks)
		}
		if (len(got.files) == 0) != (len(c.suites)+len(c.tasks) == 0) {
			t.Errorf("%s: named %v as choosing", c.name, got.files)
		}
	}
}

// Each path a table names is one of the tree. A file that was renamed would
// otherwise stop choosing the tasks its change moves, and say nothing.
func TestEveryPathOfTheTablesIsInTheTree(t *testing.T) {
	var paths []string
	for _, tr := range triggers {
		paths = append(paths, tr.paths...)
	}
	for _, tr := range wireTriggers {
		paths = append(paths, tr.prefixes...)
	}
	for _, path := range append(paths, wireDirs...) {
		found, err := filepath.Glob(filepath.Join("../../..", path+"*"))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(found, func(name string) bool { return !strings.HasSuffix(name, "_test.go") }) {
			t.Errorf("no shipped file starts with %s", path)
		}
	}
}

// A file that writes a tool, or describes an argument of one, holds text the
// model reads, so a change of it plays a task.
func TestEveryTextOfAToolChoosesATask(t *testing.T) {
	const root = "../../.."
	toolText := regexp.MustCompile(` description:"|Description = "|models\.ToolSpec\{\n`)
	found := 0
	for _, dir := range []string{"core", "harness", "adapters"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			source, err := os.ReadFile(path)
			if err != nil || !toolText.Match(source) {
				return err
			}
			found++
			name, err := filepath.Rel(root, path)
			if name = filepath.ToSlash(name); len(choose([]string{name}).files) == 0 {
				t.Errorf("%s holds the text of a tool and chooses no task", name)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if found < 10 {
		t.Errorf("found the text of a tool in %d files, want the sandbox, the web, the protocol and the harness's own", found)
	}
}

// The tasks are the ones of the suites and the changed tasks, each once and
// in the order of the set; a task named that no task has is refused.
func TestPickTakesSuitesAndTasks(t *testing.T) {
	all := stubTasks(t, "a", "b")
	if got := ids(pick(all, []string{"smoke", "edit"}, []string{"b"})); got != "a, b" {
		t.Errorf("picked %q, want a, b", got)
	}
	if got := ids(pick(all, []string{"edit"}, []string{"b"})); got != "b" {
		t.Errorf("picked %q, want b", got)
	}
	if got, err := named(all, []string{"b"}); err != nil || ids(got) != "b" {
		t.Errorf("named %q, %v; want b", ids(got), err)
	}
	if _, err := named(all, []string{"b", "z"}); err == nil {
		t.Error("an unknown task was named")
	}
}

// The plan costs a task at its baseline's cost per trial, on both sides, and a
// task the baseline does not hold at an average trial's.
func TestThePlanCostsTasksAtTheBaselinesCostPerTrial(t *testing.T) {
	baseline := &run{trials: []trial{
		trialOf(trialSpec{task: "a", trial: 1, pass: true, requests: 4, cost: 0.25, edits: 1}),
		trialOf(trialSpec{task: "a", trial: 2, pass: true, requests: 4, cost: 0.75, edits: 1}),
		trialOf(trialSpec{task: "b", trial: 1, pass: true, requests: 4, cost: 2, edits: 1}),
	}}
	p := changePlan{trials: 3, costs: costsOf(baseline)}
	// a costs 0.5 a trial; c is absent, at the average of 3/3 = 1 a trial.
	if got := p.cost(comparison{tasks: stubTasks(t, "a", "c")}); math.Abs(got-2*4.5) > 1e-9 {
		t.Errorf("the plan costs %v, want 4.5 on each side", got)
	}
}

// The newest baseline is the kept run whose trials were played last, whatever
// its name and its time zone.
func TestNewestBaseline(t *testing.T) {
	dir := t.TempDir()
	if _, err := newestBaseline(dir); err == nil {
		t.Error("an empty folder gave a baseline")
	}
	for name, date := range map[string]string{
		"2026-12-03-haiku": "2026-12-03T23:30:00-08:00",
		"2026-12-04-haiku": "2026-12-04T09:00:00+08:00",
		"v0.2":             "2026-12-01T09:00:00+08:00",
		"undated":          "",
	} {
		kept := trialOf(trialSpec{task: "a", trial: 1, pass: true, cost: 1})
		kept.Trace.Env.Date = date
		if err := writeKept(filepath.Join(dir, name+runExt), []trial{kept}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := newestBaseline(dir)
	if err != nil || filepath.Base(got.path) != "2026-12-03-haiku.jsonl" {
		t.Errorf("newest is %+v, %v", got, err)
	}
}

// Playing costs money, so a cap is required unless nothing is played; a
// side needs enough trials for a change to be marked, and --task repeats.
func TestChangedNeedsACapToPlay(t *testing.T) {
	f, err := parseChangedFlags([]string{"-n", "--task", "a", "--task", "b"}, io.Discard)
	if err != nil || f.trials != changeTrials || !slices.Equal(f.tasks, []string{"a", "b"}) {
		t.Errorf("-n with two tasks: %+v, %v", f, err)
	}
	if _, err := parseChangedFlags([]string{"-n", "--trials", "1"}, io.Discard); err == nil {
		t.Error("1 trial a side was accepted")
	}
	if _, err := parseChangedFlags(nil, io.Discard); err == nil {
		t.Error("no cap was accepted")
	}
	if _, err := parseChangedFlags([]string{"--max-cost", "0.5", "extra"}, io.Discard); err == nil {
		t.Error("an extra argument was accepted")
	}
}

// A name of git's output under -z may hold a space.
func TestSplitNamesKeepsSpaces(t *testing.T) {
	got := splitNames("a/CV draft.docx\x00b.go\x00")
	if !slices.Equal(got, []string{"a/CV draft.docx", "b.go"}) {
		t.Errorf("split into %q", got)
	}
}

// The slots alternate the runners on each trial of each task, the base first.
func TestSlotsAlternateTheSides(t *testing.T) {
	base, head := &runner{}, &runner{}
	var got []string
	for _, s := range slotsOf(stubTasks(t, "a", "b"), 2, base, head) {
		side := "head"
		if s.runner == base {
			side = "base"
		}
		got = append(got, fmt.Sprintf("%s%d%s", s.task.ID, s.n, side))
	}
	want := []string{"a1base", "a1head", "a2base", "a2head", "b1base", "b1head", "b2base", "b2head"}
	if !slices.Equal(got, want) {
		t.Errorf("slots %v, want %v", got, want)
	}
}

// planned is the comparison of one shared task on the chat wire in a new
// repository, none of it played.
func planned(t *testing.T) (repo, comparison) {
	t.Helper()
	root := repo(t.TempDir())
	p := changePlan{repo: root, stamp: "20261219-150237", trials: 1, catalog: wireCatalog()}
	p.compare(chatWire, "gateway/chat", []task.Task{stubTask(t, root.path(tasksDir), "shared")})
	if len(p.comparisons) != 1 {
		t.Fatalf("planned %+v, skipped %q", p.comparisons, p.skipped)
	}
	return root, p.comparisons[0]
}

// addTrial adds a passed trial of the shared task to r, under variant.
func addTrial(t *testing.T, r *run, variant string) {
	t.Helper()
	if err := r.add(trialOf(trialSpec{task: "shared", trial: 1, pass: true, requests: 4, cost: 0.5, edits: 2, variant: variant})); err != nil {
		t.Fatal(err)
	}
}

func TestChangedRecordsBothSides(t *testing.T) {
	root, c := planned(t)
	var paths []string
	for _, side := range []struct {
		name string
		run  *run
	}{{baseSide, c.base}, {headSide, c.head}} {
		addTrial(t, side.run, side.name)
		path := root.path(runsDir, "20261219-150237-openai-chat-completions-"+side.name+".jsonl")
		paths = append(paths, path)
		kept, err := readTrials(path)
		if err != nil || len(kept) != 1 {
			t.Fatalf("%s record has %d lines, want 1: %v", side.name, len(kept), err)
		}
		if got := kept[0]; got.Dir != "" || got.Trace.Final.Text != "" || got.Trace.Calls[0].Arguments != "" || got.Trace.Env.Variant != side.name || !got.Metrics.Pass {
			t.Errorf("%s record has unexpected trial: %+v", side.name, got)
		}
	}
	var out strings.Builder
	if err := c.report(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "recorded in "+paths[0]+" and "+paths[1]) {
		t.Errorf("the comparison does not name the records:\n%s", out.String())
	}
}

// A comparison the cap left out says it was not played, and one whose base got
// no answer lets the change stand alone and says why. Neither fails.
func TestAComparisonOfASideThatDidNotPlay(t *testing.T) {
	_, c := planned(t)
	var out strings.Builder
	if err := c.report(&out); err != nil || !strings.Contains(out.String(), "not played\n") {
		t.Errorf("a comparison with no trial says %q, %v", out.String(), err)
	}
	c.base.unanswered = []string{"model gateway/chat is not offered"}
	addTrial(t, c.head, headSide)
	out.Reset()
	if err := c.report(&out); err != nil {
		t.Errorf("a base that lacks the model is a failure: %v", err)
	}
	for _, want := range []string{"model gateway/chat is not offered", "head stands alone, recorded in " + c.head.record} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the comparison does not say %q:\n%s", want, out.String())
		}
	}
}

// A change whose agent gets no answer fails, since a change that stops the
// agent from starting would otherwise show nothing.
func TestAChangeThatGetsNoAnswerFails(t *testing.T) {
	_, c := planned(t)
	addTrial(t, c.base, baseSide)
	c.head.unanswered = []string{"flag needs an argument"}
	if err := c.report(io.Discard); err == nil || !strings.Contains(err.Error(), "flag needs an argument") {
		t.Errorf("a change that never started gave %v", err)
	}
}
