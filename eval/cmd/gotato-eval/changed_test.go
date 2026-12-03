package main

import (
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/eval/task"
)

// A file chooses by what it changes in what the model sees: a tool, the
// instruction, the loading of rules, the Context or a task; a test, test data,
// a document and the rest of the code choose nothing.
func TestChooseByTheFilesTouched(t *testing.T) {
	cases := []struct {
		name         string
		files        []string
		light, heavy []string
		tasks        []string
	}{
		{name: "documents and tests", files: []string{"docs/harness/FEATURES.md", "harness/sandbox/edit_test.go", "harness/sandbox/testdata/a.txt", "eval/tasks/README.md"}},
		{name: "other code", files: []string{"harness/sessions.go", "eval/metrics/metrics.go", "apps/desktop/window/window.go"}},
		{name: "a tool", files: []string{"harness/sandbox/edit.go"}, light: []string{"smoke", "edit"}},
		{name: "the instruction", files: []string{"harness/registry/instruction.go"}, light: []string{"smoke", "configuration"}},
		{name: "a protocol tool", files: []string{"harness/protocol/updatesession.go"}, light: []string{"smoke"}},
		{name: "the Context", files: []string{"core/context.go", "runtime/record/compact_cut.go"}, light: []string{"smoke"}, heavy: []string{"smoke", "context"}},
		{name: "a task", files: []string{"eval/tasks/sort-downloads/check.py", "eval/tasks/sort-downloads/files/a.txt"}, tasks: []string{"sort-downloads"}},
	}
	for _, c := range cases {
		got := choose(c.files)
		if c.name == "a task" && !slices.Equal(got.files, []string{"eval/tasks/sort-downloads/"}) {
			t.Errorf("a task's files are named %v, want its folder once", got.files)
		}
		if !slices.Equal(got.light, c.light) || !slices.Equal(got.heavy, c.heavy) || !slices.Equal(got.tasks, c.tasks) {
			t.Errorf("%s: chose light %v, heavy %v, tasks %v; want %v, %v, %v", c.name, got.light, got.heavy, got.tasks, c.light, c.heavy, c.tasks)
		}
		if got.empty() != (len(c.light)+len(c.heavy)+len(c.tasks) == 0) {
			t.Errorf("%s: empty is %v", c.name, got.empty())
		}
	}
}

// The light part holds the tasks of its suites and the changed tasks, each
// once and in the order of the set.
func TestPickTakesSuitesAndTasks(t *testing.T) {
	root := t.TempDir()
	all := []task.Task{stubTask(t, root, "a"), stubTask(t, root, "b")}
	if got := ids(pick(all, []string{"smoke", "edit"}, []string{"b"})); got != "a, b" {
		t.Errorf("picked %q, want a, b", got)
	}
	if got := ids(pick(all, []string{"edit"}, []string{"b"})); got != "b" {
		t.Errorf("picked %q, want b", got)
	}
}

// The cost of a task is its baseline's cost per trial, and an average trial's
// for a task the baseline does not hold.
func TestEstimateUsesTheBaselinesCostPerTrial(t *testing.T) {
	baseline := summarize([]line{
		trialLine("a", 1, true, 4, 0.25, 1, ""),
		trialLine("a", 2, true, 4, 0.75, 1, ""),
		trialLine("b", 1, true, 4, 2, 1, ""),
	})
	root := t.TempDir()
	tasks := []task.Task{stubTask(t, root, "a"), stubTask(t, root, "c")}
	// a costs 0.5 a trial; c is absent, at the average of 3/3 = 1 a trial.
	if got := estimate(baseline, tasks, 3); math.Abs(got-4.5) > 1e-9 {
		t.Errorf("estimate %v, want 4.5", got)
	}
}

// The newest baseline is the kept file whose name sorts last, since a name
// starts with its date.
func TestNewestBaseline(t *testing.T) {
	dir := t.TempDir()
	if _, err := newestBaseline(dir); err == nil {
		t.Error("an empty folder gave a baseline")
	}
	for _, name := range []string{"2026-12-03-haiku.jsonl", "2026-12-01-haiku.jsonl", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := newestBaseline(dir)
	if err != nil || filepath.Base(got) != "2026-12-03-haiku.jsonl" {
		t.Errorf("newest is %q, %v", got, err)
	}
}

// Playing costs money, so a cap is required unless nothing is played.
func TestChangedNeedsACapToPlay(t *testing.T) {
	if _, err := parseChangedFlags([]string{"-n"}, io.Discard); err != nil {
		t.Errorf("-n alone: %v", err)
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
