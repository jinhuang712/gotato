package main

import (
	"bytes"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models/catalog"
)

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

// A comparison on another model than the baseline's is planned at that model's
// rates.
func TestThePlanCostsAComparisonAtItsModelsRates(t *testing.T) {
	p := changePlan{trials: 3, costs: costsOf(&run{trials: []trial{cheapTrial("a")}})}
	c := comparison{model: "p/m", rates: catalog.Rates{Input: 1}, tasks: stubTasks(t, "a")}
	if got := p.cost(c); math.Abs(got-6) > 1e-9 {
		t.Errorf("6 trials of $1 are planned at $%v", got)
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

// A touched wire plays on the model --on names; with none, on the baseline's
// model when that is on the wire, and otherwise it is a line saying it is not
// played, and no comparison.
func TestATouchedWireChoosesItsModel(t *testing.T) {
	tasks := stubTasks(t, "a")
	p := changePlan{catalog: wireCatalog(), model: "anthropic/haiku"}
	p.addComparisons(selection{wires: allWires}, tasks, map[catalog.Wire]string{responsesWire: "chatgpt/gpt"})
	if len(p.comparisons) != 2 || p.comparisons[0].wire != anthropicWire || p.comparisons[0].model != "anthropic/haiku" {
		t.Fatalf("comparisons = %+v", p.comparisons)
	}
	// A plan's model takes the rates of the OpenAI model of its name.
	if c := p.comparisons[1]; c.wire != responsesWire || c.model != "chatgpt/gpt" || c.rates.Output != 5 {
		t.Errorf("the comparison on the plan's model = %+v", c)
	}
	if len(p.skipped) != 2 || !strings.HasPrefix(p.skipped[0], "openai-chat-completions: not played, no model of this wire") || !strings.HasPrefix(p.skipped[1], "google-gemini: not played") {
		t.Errorf("skipped = %q, want the wires with no model", p.skipped)
	}
	// A wire the change did not touch is not played, though a model is named.
	p = changePlan{catalog: wireCatalog(), model: "anthropic/haiku"}
	p.addComparisons(selection{wires: []catalog.Wire{chatWire}}, tasks, map[catalog.Wire]string{responsesWire: "chatgpt/x"})
	if len(p.comparisons) != 0 || len(p.skipped) != 1 {
		t.Errorf("an untouched wire played: %+v %q", p.comparisons, p.skipped)
	}
}

// A smoke task that a wire's comparison already plays on the baseline's model
// is left out of the baseline's own, so no task is played twice on one model.
func TestATaskIsPlayedOnceOnAModel(t *testing.T) {
	all := stubTasks(t, "a", "b")
	p := changePlan{catalog: wireCatalog(), model: "anthropic/haiku"}
	p.addComparisons(selection{tasks: all, wires: []catalog.Wire{anthropicWire}}, all[:1], nil)
	if len(p.comparisons) != 2 {
		t.Fatalf("comparisons = %+v", p.comparisons)
	}
	if c := p.comparisons[0]; c.wire != anthropicWire || ids(c.tasks) != "a" {
		t.Errorf("the wire's comparison = %+v", c)
	}
	if c := p.comparisons[1]; c.wire != "" || ids(c.tasks) != "b" {
		t.Errorf("the baseline's comparison = %+v", c)
	}
}

// A model with no rates would run past the cap, so the plan says it does not
// play and plays the rest.
func TestAModelWithoutRatesDoesNotPlay(t *testing.T) {
	tasks := stubTasks(t, "a", "b")
	p := changePlan{catalog: wireCatalog(), model: "anthropic/haiku"}
	p.addComparisons(selection{tasks: tasks, wires: []catalog.Wire{responsesWire}}, tasks[:1], map[catalog.Wire]string{responsesWire: "chatgpt/x"})
	if len(p.comparisons) != 1 || p.comparisons[0].model != "anthropic/haiku" {
		t.Errorf("comparisons = %+v, want the baseline's alone", p.comparisons)
	}
	if len(p.skipped) != 1 || !strings.Contains(p.skipped[0], "on openai-responses with chatgpt/x: not played") || !strings.Contains(p.skipped[0], "cannot be capped") {
		t.Errorf("skipped = %q", p.skipped)
	}
}

// The plan prints each wire, each task and the total, and says a plan's
// model draws on the person's plan and is priced at the API's rates.
func TestPlanPrintsEachComparison(t *testing.T) {
	baseline := &run{trials: []trial{trialOf(trialSpec{task: "a", trial: 1, pass: true, requests: 4, cost: 0.5, edits: 1})}}
	tasks := stubTasks(t, "a")
	p := changePlan{
		base: "main", trials: 3, costs: costsOf(baseline),
		comparisons: []comparison{
			{model: "anthropic/haiku", tasks: tasks},
			{wire: responsesWire, model: "chatgpt/gpt", tasks: tasks},
		},
		skipped: []string{"openai-chat-completions: not played, no model of this wire"},
	}
	if got := p.cost(p.comparisons[1]); got != 3 {
		t.Errorf("the plan's cost is %v, want 3", got)
	}
	var out bytes.Buffer
	p.print(&out)
	for _, want := range []string{
		"on the baseline's model anthropic/haiku: tasks a, about $3.0000",
		"on openai-responses with chatgpt/gpt: tasks a, about $3.0000; the model draws on the person's plan, and its cost is read at the API's rates",
		"openai-chat-completions: not played, no model of this wire",
		"in all, about $6.0000",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the plan lacks %q:\n%s", want, out.String())
		}
	}
}
