package main

import (
	"io"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/eval/task"
)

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

// A comparison's folders and its records keep today's names on the baseline's
// model, and carry the wire otherwise.
func TestRunNameCarriesTheWire(t *testing.T) {
	if got := (comparison{}).runName("20261204-010203", baseSide); got != "20261204-010203-base" {
		t.Errorf("name %q", got)
	}
	if got := (comparison{wire: responsesWire}).runName("20261204-010203", headSide); got != "20261204-010203-openai-responses-head" {
		t.Errorf("name %q", got)
	}
}
