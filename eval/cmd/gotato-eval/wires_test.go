package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/eval/task"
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
// played, and no play.
func TestWirePlaysChoosesTheModel(t *testing.T) {
	cat := wireCatalog()
	tasks := []task.Task{stubTask(t, t.TempDir(), "a")}
	plays, skipped := wirePlays(cat, allWires, map[catalog.Wire]string{responsesWire: "chatgpt/gpt"}, "anthropic/haiku", tasks)
	if len(plays) != 2 || plays[0].wire != anthropicWire || plays[0].model != "anthropic/haiku" || plays[0].rates == nil {
		t.Fatalf("plays = %+v", plays)
	}
	// A plan's model takes the rates of the OpenAI model of its name.
	if plays[1].wire != responsesWire || plays[1].model != "chatgpt/gpt" || plays[1].rates == nil || plays[1].rates.Output != 5 {
		t.Errorf("the chatgpt play = %+v", plays[1])
	}
	want := []string{notPlayed(chatWire), notPlayed(geminiWire)}
	if !slices.Equal(skipped, want) {
		t.Errorf("skipped = %q, want %q", skipped, want)
	}
	// A wire the change did not touch is not played, though a model is named.
	plays, skipped = wirePlays(cat, []catalog.Wire{chatWire}, map[catalog.Wire]string{responsesWire: "chatgpt/x"}, "anthropic/haiku", tasks)
	if len(plays) != 0 || len(skipped) != 1 {
		t.Errorf("an untouched wire played: %+v %q", plays, skipped)
	}
}

// A smoke task that a wire's play already plays on the baseline's model is
// left out of the baseline's play, so no task is played twice on one model.
func TestAddPlaysPlaysATaskOnceOnAModel(t *testing.T) {
	smoke := stubTask(t, t.TempDir(), "a")
	other := task.Task{ID: "b", Suites: []string{"context"}}
	p := changePlan{model: "anthropic/claude-haiku-5-5"}
	sel := selection{tasks: []task.Task{smoke, other}, wires: []catalog.Wire{anthropicWire}}
	p.addPlays([]task.Task{smoke, other}, sel, nil)
	if len(p.plays) != 2 {
		t.Fatalf("plays = %+v", p.plays)
	}
	if p.plays[0].wire != anthropicWire || ids(p.plays[0].tasks) != "a" {
		t.Errorf("the wire's play = %+v", p.plays[0])
	}
	if p.plays[1].wire != "" || ids(p.plays[1].tasks) != "b" {
		t.Errorf("the baseline's play = %+v", p.plays[1])
	}
}

// A model with no rates does not play, a plan's model included, since it
// would run past the cap; a plan's model with the API's rates plays at them.
func TestAModelWithoutRatesDoesNotPlay(t *testing.T) {
	tasks := []task.Task{stubTask(t, t.TempDir(), "a")}
	p := changePlan{root: t.TempDir(), trials: 1}
	set := runSetting{stamp: "s", maxCost: 1, bins: [2]string{"/bin/true", "/bin/true"}}
	_, err := newSides(context.Background(), p, play{wire: responsesWire, model: "chatgpt/x", tasks: tasks}, set, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "cannot be capped") {
		t.Errorf("a model with no rates was let through: %v", err)
	}
	rates := ratesOrNone(wireCatalog(), "chatgpt/gpt")
	sides, err := newSides(context.Background(), p, play{wire: responsesWire, model: "chatgpt/gpt", tasks: tasks, rates: rates}, set, io.Discard)
	if err != nil || sides[0].env.Rates == nil || sides[1].env.Rates.Output != 5 {
		t.Errorf("the plan's model did not play at the API's rates: %v", err)
	}
}

// A play's folder and its recorded file keep today's names on the baseline's
// model, and carry the wire otherwise.
func TestRunNameCarriesTheWire(t *testing.T) {
	if got := (play{}).runName("20261204-010203", baseSide); got != "20261204-010203-base" {
		t.Errorf("name %q", got)
	}
	if got := (play{wire: responsesWire}).runName("20261204-010203", headSide); got != "20261204-010203-openai-responses-head" {
		t.Errorf("name %q", got)
	}
}

// The plan prints each wire, each task and the total, and says a plan's
// model draws on the person's plan and is priced at the API's rates.
func TestPlanPrintsEachPlay(t *testing.T) {
	baseline := summarize([]line{trialLine(trialSpec{task: "a", trial: 1, pass: true, requests: 4, cost: 0.5, edits: 1})})
	tasks := []task.Task{stubTask(t, t.TempDir(), "a")}
	p := changePlan{
		trials:   3,
		baseline: side{report: baseline},
		plays: []play{
			{model: "anthropic/haiku", tasks: tasks, rates: &catalog.Rates{Input: 1}},
			{wire: responsesWire, model: "chatgpt/gpt", tasks: tasks, rates: &catalog.Rates{Input: 1}},
		},
		skipped: []string{notPlayed(chatWire)},
	}
	if got := p.cost(p.plays[1]); got != 3 {
		t.Errorf("the plan's cost is %v, want 3", got)
	}
	var out bytes.Buffer
	p.print(&out, "main")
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

// A base whose every trial failed with its harness not offering the model
// does not know the provider; one trial that did anything else does.
func TestBaseRefusesAModelItDoesNotKnow(t *testing.T) {
	dir := t.TempDir()
	write := func(trial, text string) {
		if err := os.MkdirAll(filepath.Join(dir, trial), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, trial, "stderr.txt"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	refusal := "gotato: harness: model chatgpt/x is not offered\n"
	write("a-1", refusal)
	write("a-2", refusal)
	base := side{path: dir, lines: []line{{Task: "a", Trial: 1, Dir: "a-1"}, {Task: "a", Trial: 2, Dir: "a-2"}}}
	if !baseRefusesModel(base, "chatgpt/x") {
		t.Error("a base that refused every trial was not noticed")
	}
	if baseRefusesModel(base, "chatgpt/y") {
		t.Error("a refusal of another model was taken for this one")
	}
	write("a-2", "")
	if baseRefusesModel(base, "chatgpt/x") {
		t.Error("a base with a trial that ran was taken for a refusal")
	}
	if baseRefusesModel(side{path: dir}, "chatgpt/x") {
		t.Error("a base with no trial was taken for a refusal")
	}
}
