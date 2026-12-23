package main

import (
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
