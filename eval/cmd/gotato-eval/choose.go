package main

import (
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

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
	// The tools of a machine, their descriptions and the cutting of their
	// output. The contract describes their arguments, and harness/internal/tool
	// reads those of every tool of the harness.
	{paths: []string{"harness/sandbox/", "harness/internal/tool/", "harness/contract/contract.go"}, suites: []string{"smoke", "edit"}},
	// How view sends an image: its rule, its formats, its cutting and its text.
	{
		paths: []string{
			"harness/sandbox/view", "harness/sandbox/image", "harness/sandbox/detail",
			"harness/sandbox/region", "harness/sandbox/tiles", "harness/sandbox/picture",
			"harness/sandbox/png", "harness/sandbox/jpeg", "harness/sandbox/exif", "harness/sandbox/webp",
		},
		suites: []string{"image"},
	},
	// The tools of the web. Their task reads the live web.
	{paths: []string{"harness/web/"}, suites: []string{"web"}},
	// MCP server pool, daemon routes, and MCP adapter. harness/cmd is the module
	// of the commands, which holds the MCP servers and gives them to gotato.
	{paths: []string{"adapters/mcp/", "harness/cmd/", "harness/mcp.go"}, suites: []string{"mcp"}},
	// The tools behind call: how pick finds one and call runs it, how a text
	// writes such a call, and the notice that tells the model of them.
	{
		paths: []string{
			"core/pick.go", "core/callthrough.go", "internal/text/callthrough.go",
			"harness/offers.go", "harness/postoffice/tools.go",
		},
		suites: []string{"mcp"},
	},
	// The protocol tools and the instruction.
	{paths: []string{"harness/protocol/", "harness/registry/instruction.go", "harness/registry/render.go"}, suites: []string{"smoke"}},
	// The spawn tool: its description, its arguments, the scenarios it names
	// and what a spawned Session is told; and the tools beside it, which send
	// to a Session, read it and stop it.
	{
		paths: []string{
			"harness/spawn", "harness/orch", "harness/contract/agent.go", "harness/scenarios.go",
			"harness/send", "harness/control.go", "harness/peek", "harness/contract/peek.go",
		},
		suites: []string{"delegation"},
	},
	// How the rules and skills of a folder are found and loaded, how a rule
	// for some paths reaches the model and what the letters say of both, and the
	// tool that suggests a rule.
	{
		paths: []string{
			"harness/registry/", "harness/rules/", "harness/internal/frontmatter/", "harness/path_rules.go",
			"harness/postoffice/rules.go", "harness/postoffice/notices.go", "harness/remember.go",
			"harness/contract/rule", "harness/contract/letter.go",
		},
		suites: []string{"configuration"},
	},
	// The Context, compaction and caching, with what the harness adds to a
	// Segment and tells the model after it; the sentence on the tags that ends the
	// system part; the notices after a reply that was cut off; and the results that
	// settle the calls of a Run that stopped.
	{
		paths: []string{
			"core/context", "core/segment", "core/spill", "core/tags.go", "core/notice.go", "core/toolgroup.go",
			"internal/text/recapask.go",
			"runtime/compaction/", "runtime/record/segment", "runtime/record/settle",
			"runtime/host/compact", "models/wire/cachekey",
			"harness/compacted.go", "harness/postoffice/notices.go",
		},
		suites: []string{"context"},
	},
}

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
		if runsNothing(f) {
			continue
		}
		if chose := c.add(f); chose != "" {
			c.files = addOnce(c.files, chose)
		}
	}
	return c
}

// runsNothing reports whether file is a test, test data or a document.
func runsNothing(file string) bool {
	return strings.HasSuffix(file, "_test.go") || strings.HasSuffix(file, ".md") || strings.Contains(file, "/testdata/")
}

// add adds what a change of file plays, and returns the name to list it by:
// its task's folder, or the file itself, or nothing when it plays nothing.
func (c *choice) add(file string) string {
	chose := c.addWires(file)
	for _, t := range triggers {
		if slices.ContainsFunc(t.paths, func(p string) bool { return strings.HasPrefix(file, p) }) {
			c.suites = addOnce(c.suites, t.suites...)
			chose = true
		}
	}
	if id, ok := changedTask(file); ok {
		c.tasks = addOnce(c.tasks, id)
		return path.Join(tasksDir, id) + "/"
	}
	if !chose {
		return ""
	}
	return file
}

// changedTask is the id of the task that holds file, if it is in one.
func changedTask(file string) (string, bool) {
	rest, ok := strings.CutPrefix(file, tasksDir+"/")
	if !ok {
		return "", false
	}
	id, _, inFolder := strings.Cut(rest, "/")
	return id, inFolder && id != ""
}

// addOnce appends each value list does not hold yet.
func addOnce[T comparable](list []T, values ...T) []T {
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
			return nil, fmt.Errorf("no task is named %q", id)
		}
	}
	return pick(all, nil, ids), nil
}

// joined is the text of each item, in a list a person reads.
func joined[T any](items []T, text func(T) string) string {
	texts := make([]string, len(items))
	for i, item := range items {
		texts[i] = text(item)
	}
	return strings.Join(texts, ", ")
}

// ids is the tasks' ids, joined.
func ids(tasks []task.Task) string { return joined(tasks, func(t task.Task) string { return t.ID }) }

// selection is what a change chose to play: tasks on the baseline's model,
// and wires on a model of each.
type selection struct {
	tasks []task.Task
	wires []catalog.Wire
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
