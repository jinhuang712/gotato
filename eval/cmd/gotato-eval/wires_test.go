package main

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models/catalog"
)

const (
	anthropicWire = catalog.WireAnthropicMessages
	responsesWire = catalog.WireResponses
	chatWire      = catalog.WireChatCompletions
	geminiWire    = catalog.WireGemini
)

// wireCatalog is a catalog of one provider on each wire, one of whose models
// has its own wire, and one with rates.
func wireCatalog() catalog.Catalog {
	rates := &catalog.Rates{Input: 1, Output: 5}
	return catalog.Catalog{Providers: map[string]catalog.Provider{
		"anthropic": {Wire: anthropicWire, Models: map[string]catalog.Model{"haiku": {Rates: rates}}},
		"openai":    {Wire: responsesWire, Models: map[string]catalog.Model{"gpt": {Rates: rates}}},
		"google":    {Wire: geminiWire, Models: map[string]catalog.Model{"flash": {Rates: rates}}},
		"gateway": {Wire: chatWire, Models: map[string]catalog.Model{
			"chat": {Rates: rates},
			"resp": {Wire: responsesWire},
		}},
	}}
}

// A file touches the wire it belongs to, every wire when it is other code of
// the wires' folders, and none when it is a test, test data, a test tool in a
// folder inside, the key of the cache or code elsewhere.
func TestWiresOfFiles(t *testing.T) {
	cases := []struct {
		file string
		want []catalog.Wire
	}{
		{"models/wire/anthropic.go", []catalog.Wire{anthropicWire}},
		{"models/wire/anthropic_stream.go", []catalog.Wire{anthropicWire}},
		{"models/wire/responses_types.go", []catalog.Wire{responsesWire}},
		{"models/wire/chat.go", []catalog.Wire{chatWire}},
		{"models/wire/gemini.go", []catalog.Wire{geminiWire}},
		{"models/wire/gemini_stream.go", []catalog.Wire{geminiWire}},
		{"models/wire/http.go", allWires},
		{"models/provider/provider.go", allWires},
		{"models/wire/openai.go", allWires},
		{"harness/accounts/openai.go", []catalog.Wire{responsesWire}},
		{"harness/accounts/attempt.go", []catalog.Wire{responsesWire}},
		{"harness/accounts/signin.go", []catalog.Wire{responsesWire}},
		{"harness/accounts/signin_file.go", []catalog.Wire{responsesWire}},
		{"harness/accounts/idtoken.go", []catalog.Wire{responsesWire}},
		{"harness/accounts/accounts.go", allWires},
		{"models/wire/anthropic_test.go", nil},
		{"models/wire/testdata/a.go", nil},
		{"models/wire/cachekey.go", nil},
		{"models/wire/README.md", nil},
		{"harness/accounts/chatgpttest/server.go", nil},
		{"models/wiretest/wiretest.go", nil},
		{"harness/sessions.go", nil},
	}
	for _, c := range cases {
		if got := wiresOf(c.file); !slices.Equal(got, c.want) {
			t.Errorf("%s touches %v, want %v", c.file, got, c.want)
		}
	}
}

// A change to a wire's code chooses the wire, each once, and names the file;
// the key of the cache still chooses the Context's suite alone.
func TestChooseNamesTheWiresTouched(t *testing.T) {
	got := choose([]string{"models/wire/responses.go", "models/wire/responses_stream.go", "models/wire/chat.go", "models/wire/chat_test.go"})
	if !slices.Equal(got.wires, []catalog.Wire{responsesWire, chatWire}) || len(got.suites) != 0 || len(got.files) != 3 {
		t.Errorf("chose wires %v, suites %v, files %v", got.wires, got.suites, got.files)
	}
	got = choose([]string{"models/wire/cachekey.go"})
	if len(got.wires) != 0 || !slices.Equal(got.suites, []string{"context"}) {
		t.Errorf("the cache key chose wires %v, suites %v", got.wires, got.suites)
	}
}

// An --on names a wire and a model on it; a model whose provider is on
// another wire, a provider or model the catalog lacks, and a form that is not
// <wire>=<provider>/<model> are refused. The provider chatgpt is on the
// Responses wire and takes any model name, and a model's own wire is its wire.
func TestParseOn(t *testing.T) {
	cat := wireCatalog()
	ok := map[string]catalog.Wire{
		"anthropic-messages=anthropic/haiku":   anthropicWire,
		"openai-responses=openai/gpt":          responsesWire,
		"openai-responses=chatgpt/any-model":   responsesWire,
		"openai-responses=gateway/resp":        responsesWire,
		"openai-chat-completions=gateway/chat": chatWire,
		"google-gemini=google/flash":           geminiWire,
	}
	for value, w := range ok {
		got, model, err := parseOn(cat, value)
		if err != nil || got != w || !strings.HasSuffix(value, "="+model) {
			t.Errorf("--on %s = %s %s, %v", value, got, model, err)
		}
	}
	refused := []string{
		"openai-responses=anthropic/haiku",
		"anthropic-messages=chatgpt/gpt",
		"openai-chat-completions=gateway/resp",
		"openai-responses=openai/missing",
		"openai-responses=nobody/gpt",
		"openai-responses",
		"openai-responses=gpt",
		"openai-responses=openai/",
		"carrier-pigeon=openai/gpt",
	}
	for _, value := range refused {
		if _, _, err := parseOn(cat, value); err == nil {
			t.Errorf("--on %s was accepted", value)
		}
	}
}

// --on repeats, once for each wire, and the flag refuses what parseOn does.
func TestChangedTakesOnPerWire(t *testing.T) {
	f, err := parseChangedFlags([]string{"-n", "--on", "openai-responses=chatgpt/a"}, io.Discard)
	if err != nil || f.on[responsesWire] != "chatgpt/a" {
		t.Errorf("on = %v, %v", f.on, err)
	}
	if _, err := parseChangedFlags([]string{"-n", "--on", "openai-responses=chatgpt/a", "--on", "openai-responses=chatgpt/b"}, io.Discard); err == nil {
		t.Error("two models of one wire were accepted")
	}
	if _, err := parseChangedFlags([]string{"-n", "--on", "anthropic-messages=chatgpt/a"}, io.Discard); err == nil {
		t.Error("a model of another wire was accepted")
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
