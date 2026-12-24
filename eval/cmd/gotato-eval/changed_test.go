package main

import (
	"errors"
	"flag"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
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
		{name: "how view sends an image", files: []string{"harness/sandbox/detail.go", "harness/internal/picture/webp.go", "harness/sandbox/view_test.go"}, suites: []string{"smoke", "edit", "image"}},
		{name: "the MCP adapter", files: []string{"adapters/mcp/transport.go"}, suites: []string{"mcp"}},
		{name: "the MCP servers of the commands", files: []string{"harness/cmd/mcp/pool.go"}, suites: []string{"mcp"}},
		{name: "the entry point of gotato", files: []string{"harness/cmd/gotato/main.go"}, suites: []string{"mcp"}},
		{name: "the module of the commands", files: []string{"harness/cmd/go.mod"}, suites: []string{"mcp"}},
		{name: "a test of the commands", files: []string{"harness/cmd/mcp/pool_test.go"}},
		{name: "the MCP routes", files: []string{"harness/mcp.go"}, suites: []string{"mcp"}},
		{name: "the spawn tool", files: []string{"harness/spawn.go"}, suites: []string{"delegation"}},
		{name: "what spawn names and the tools beside it", files: []string{
			"harness/scenarios.go", "harness/send.go", "harness/send_wait.go",
			"harness/control.go", "harness/peek.go", "harness/contract/peek.go", "harness/orchtool.go",
		}, suites: []string{"delegation"}},
		{name: "the tools behind call", files: []string{
			"core/pick.go", "core/callthrough.go", "internal/text/callthrough.go", "harness/offers.go", "harness/postoffice/tools.go",
		}, suites: []string{"mcp"}},
		{name: "the tool that suggests a rule", files: []string{"harness/remember.go", "harness/contract/rules.go", "harness/contract/letter.go"}, suites: []string{"configuration"}},
		{name: "the arguments of the machine's tools", files: []string{"harness/contract/contract.go"}, suites: []string{"smoke", "edit"}},
		{name: "the instruction", files: []string{"harness/registry/instruction.go"}, suites: []string{"smoke", "configuration"}},
		{name: "instruction rendering", files: []string{"harness/registry/render.go"}, suites: []string{"smoke", "configuration"}},
		{name: "a protocol tool", files: []string{"harness/protocol/updatesession.go"}, suites: []string{"smoke"}},
		{name: "the rule files", files: []string{"harness/rules/order.go"}, suites: []string{"configuration"}},
		{name: "a rule for some paths", files: []string{"harness/path_rules.go", "harness/postoffice/rules.go"}, suites: []string{"configuration"}},
		{name: "the Context", files: []string{"core/context.go", "runtime/compaction/words.go", "runtime/record/settle.go", "harness/compacted.go"}, suites: []string{"context"}},
		{name: "the texts of the core that a request holds", files: []string{"core/tags.go", "core/notice.go", "core/toolgroup.go"}, suites: []string{"context"}},
		{name: "what asks for a Recap", files: []string{"internal/text/recapask.go"}, suites: []string{"context"}},
		{name: "the letters of the harness", files: []string{"harness/postoffice/notices.go"}, suites: []string{"configuration", "context"}},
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
		found, err := filepath.Glob(filepath.Join("..", "..", "..", path+"*"))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(found, func(name string) bool { return !strings.HasSuffix(name, "_test.go") }) {
			t.Errorf("no shipped file starts with %s", path)
		}
	}
}

// A file that writes a tool or describes an argument of one, that names a
// sentence for the model, or whose tool says why a call failed holds text the
// model reads, so a change of it plays a task.
func TestEveryTextTheModelReadsChoosesATask(t *testing.T) {
	const (
		root = "../../.."
		tool = ` description:"|Description = "|models\.ToolSpec\{\n`
		// A constant of such a sentence is named for it, as cutOffText is.
		sentence = `|(?:Text|Sentence) *= "[A-Z]`
		// The core states the reasons of others here, and a tool its own.
		refusal = `|SafeError: `
	)
	found := 0
	for dir, pattern := range map[string]string{"core": tool + sentence, "harness": tool + sentence + refusal, "adapters": tool + sentence + refusal} {
		modelReads := regexp.MustCompile(pattern)
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			source, err := os.ReadFile(path)
			if err != nil || !modelReads.Match(source) {
				return err
			}
			found++
			name, err := filepath.Rel(root, path)
			if name = filepath.ToSlash(name); len(choose([]string{name}).files) == 0 {
				t.Errorf("%s holds text the model reads and chooses no task", name)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if found < 10 {
		t.Errorf("found text the model reads in %d files, want the sandbox, the web, the protocol and the harness's own", found)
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

// readChanged reads args as the flags of changed.
func readChanged(args ...string) (changedFlags, error) {
	f := newChangedFlags()
	flags := flag.NewFlagSet("changed", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	f.bind(flags)
	return f, errors.Join(flags.Parse(args), f.check())
}

// Playing costs money, so a cap is required unless nothing is played; a
// side needs enough trials for a change to be marked, and --task repeats.
func TestChangedNeedsACapToPlay(t *testing.T) {
	f, err := readChanged("-n", "--task", "a", "--task", "b")
	if err != nil || f.trials != changeTrials || !slices.Equal(f.tasks, []string{"a", "b"}) {
		t.Errorf("-n with two tasks: %+v, %v", f, err)
	}
	if _, err := readChanged("-n", "--trials", "1"); err == nil {
		t.Error("1 trial a side was accepted")
	}
	if _, err := readChanged(); err == nil {
		t.Error("no cap was accepted")
	}
	if _, err := callEval(t, "changed", "--max-cost", "0.5", "extra"); err == nil {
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
