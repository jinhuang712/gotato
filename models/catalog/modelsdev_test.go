package catalog

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// source reads the small copy of the source in testdata.
func source(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "source.json"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The source's package and URL pick each provider's wire and endpoint, and a
// provider no wire fits is left out.
func TestFromModelsDevMapsWires(t *testing.T) {
	c, err := FromModelsDev(source(t))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		wire     Wire
		endpoint string
	}{
		"anthropic": {WireAnthropicMessages, "https://api.anthropic.com/v1/messages"},
		"openai":    {WireResponses, "https://api.openai.com/v1/responses"},
		"google":    {WireGemini, "https://generativelanguage.googleapis.com/v1beta/models"},
		"deepseek":  {WireChatCompletions, "https://api.deepseek.test/chat/completions"},
		"other":     {WireChatCompletions, "https://other.test/v1/chat/completions"},
		"gateway":   {WireChatCompletions, "https://gw.test/v1/chat/completions"},
	}
	if len(c.Providers) != len(want) {
		t.Errorf("providers = %v, want %d", slices.Sorted(maps.Keys(c.Providers)), len(want))
	}
	for id, w := range want {
		p, ok := c.Providers[id]
		if !ok || p.Wire != w.wire || p.Endpoint != w.endpoint {
			t.Errorf("%s = %s %s, want %s %s", id, p.Wire, p.Endpoint, w.wire, w.endpoint)
		}
	}
	gw := c.Providers["gateway"].Models
	if m := gw["anth"]; m.Wire != WireAnthropicMessages || m.Endpoint != "https://gw.test/anthropic/v1/messages" {
		t.Errorf("a model with its own package = %s %s", m.Wire, m.Endpoint)
	}
	if m := gw["resp"]; m.Wire != WireResponses || m.Endpoint != "https://gw.test/v1/responses" {
		t.Errorf("a model with its own shape = %s %s", m.Wire, m.Endpoint)
	}
	if m := gw["goog"]; m.Wire != WireGemini || m.Endpoint != "https://gw.test/google/v1beta/models" {
		t.Errorf("a google model with its own package = %s %s", m.Wire, m.Endpoint)
	}
	if _, kept := gw["bedr"]; kept {
		t.Error("a model whose own package no wire fits is kept")
	}
}

// A model keeps its window, output, efforts and rates with their tiers; a
// model that takes no tools, or is deprecated, is left out.
func TestFromModelsDevKeepsTheFacts(t *testing.T) {
	c, err := FromModelsDev(source(t))
	if err != nil {
		t.Fatal(err)
	}
	models := c.Providers["anthropic"].Models
	if len(models) != 2 {
		t.Fatalf("anthropic models = %v, want claude-a and claude-sonnet-5", slices.Sorted(maps.Keys(models)))
	}
	want := Model{
		Name: "Claude A", Window: 200000, Output: 64000, Efforts: []string{"low", "high"}, Released: "2026-10-01",
		Inputs: []string{"text", "image", "pdf"}, CacheMinutes: 60,
		Rates: &Rates{Input: 1, CacheRead: 0.1, CacheWrite: 2, Output: 5, Tiers: []RateTier{
			{AboveTokens: 100000, Input: 2, CacheRead: 0.2, CacheWrite: 4, Output: 10},
		}},
	}
	if got := models["claude-a"]; !reflect.DeepEqual(got, want) {
		t.Errorf("claude-a = %+v %+v, want %+v %+v", got, got.Rates, want, want.Rates)
	}
	if got := c.Providers["deepseek"].Models["deepseek-flash"].Rates; got == nil || !reflect.DeepEqual(*got, Rates{Input: 0.1, Output: 0.2}) {
		t.Errorf("deepseek rates = %+v, want input and output only", got)
	}
}

// An Anthropic model whose image limits were measured carries them, since the
// source does not state them; a model not measured knows none.
func TestFromModelsDevKnowsAnthropicsImageLimits(t *testing.T) {
	c, err := FromModelsDev(source(t))
	if err != nil {
		t.Fatal(err)
	}
	models := c.Providers["anthropic"].Models
	if m := models["claude-sonnet-5"]; !m.TakesImages() || m.ImageEdgePixels != 2576 || m.ImagePixels != 3_750_000 {
		t.Errorf("claude-sonnet-5 = %+v, want images of 2576 pixels and 3.75 megapixels", m)
	}
	if m := models["claude-a"]; m.ImageEdgePixels != 0 || m.ImagePixels != 0 {
		t.Errorf("claude-a = %+v, want no image limits", m)
	}
}

// An Anthropic model that was seen to refuse reasoning under another prefix
// states it, since the source does not; a model not seen to states nothing.
func TestAnthropicsModelsThatBindThinkingStateIt(t *testing.T) {
	c := withOwnFacts(Catalog{Providers: map[string]Provider{anthropicID: {Wire: WireAnthropicMessages, Models: map[string]Model{"claude-haiku-5-5": {Window: 1}, "claude-opus-5": {Window: 2}}}}})
	p := c.Providers[anthropicID]
	if m := p.Models["claude-haiku-5-5"]; !m.ThinkingBinding || m.Window != 1 {
		t.Errorf("claude-haiku-5-5 = %+v, want the binding stated", m)
	}
	if m := p.Models["claude-opus-5"]; m.ThinkingBinding {
		t.Errorf("claude-opus-5 = %+v, want no binding stated", m)
	}
}

// What a Claude model is, holds at every provider that serves it on Anthropic's
// wire, however it writes the name. What Anthropic offers does not.
func TestAClaudeModelIsTheSameAtEveryProvider(t *testing.T) {
	claude := Provider{Wire: WireAnthropicMessages, Models: map[string]Model{
		"claude-opus-5-5": {}, "claude-opus-5.5": {}, "anthropic/claude-opus-5.5": {}, "claude-new": {}, "claude-sonnet-5-5": {Wire: WireChatCompletions},
	}}
	other := Provider{Wire: WireChatCompletions, Models: map[string]Model{"claude-haiku-4.5": {Wire: WireAnthropicMessages}, "claude-opus-5-5": {}}}
	c := withOwnFacts(Catalog{Providers: map[string]Provider{"proxy": claude, "other": other}})
	for id, edge := range map[string]int{
		"proxy claude-opus-5-5": 2576, "proxy claude-opus-5.5": 2576, "proxy anthropic/claude-opus-5.5": 2576, "proxy claude-new": 0, "proxy claude-sonnet-5-5": 0,
		"other claude-haiku-4.5": 1568, "other claude-opus-5-5": 0,
	} {
		provider, name, _ := strings.Cut(id, " ")
		m := c.Providers[provider].Models[name]
		if m.ImageEdgePixels != edge {
			t.Errorf("%s reads %d pixels, want %d", id, m.ImageEdgePixels, edge)
		}
		if binds := edge == highResolutionEdge; m.ThinkingBinding != binds {
			t.Errorf("%s binds its reasoning: %v, want %v", id, m.ThinkingBinding, binds)
		}
		if m.MidSystem || m.ProgressNotes || m.CacheMinutes != 0 {
			t.Errorf("%s = %+v, want nothing that Anthropic offers itself", id, m)
		}
	}
}

// Anthropic's models state the one-hour cache, and the price of a write to
// it, twice the input's; OpenAI's that are priced for cache writes, GPT-5.6 and
// later, state 30 minutes at the source's price, and another states nothing.
func TestTheLifeOfAProvidersCacheIsStated(t *testing.T) {
	newer := &Rates{Input: 2, CacheWrite: 2.5}
	c := withOwnFacts(withOwnFacts(Catalog{Providers: map[string]Provider{
		anthropicID: {Models: map[string]Model{"claude-new": {Rates: &Rates{Input: 5, CacheWrite: 6.25}}, "claude-unpriced": {}}},
		openAIID:    {Models: map[string]Model{"newer": {Rates: newer}, "older": {Rates: &Rates{Input: 2}}, "unpriced": {}}},
		"other":     {Models: map[string]Model{"m": {Rates: &Rates{Input: 2, CacheWrite: 2.5}}}},
	}}))
	for _, want := range []struct {
		provider, model string
		minutes         int
		write           float64
	}{
		{anthropicID, "claude-new", 60, 10}, {anthropicID, "claude-unpriced", 60, 0},
		{openAIID, "newer", 30, 2.5}, {openAIID, "older", 0, 0}, {openAIID, "unpriced", 0, 0}, {"other", "m", 0, 2.5},
	} {
		m := c.Providers[want.provider].Models[want.model]
		write := 0.0
		if m.Rates != nil {
			write = m.Rates.CacheWrite
		}
		if m.CacheMinutes != want.minutes || write != want.write {
			t.Errorf("%s/%s: %d minutes at $%v, want %d at $%v", want.provider, want.model, m.CacheMinutes, write, want.minutes, want.write)
		}
	}
}

// An OpenAI model that reads an image at its original detail carries that
// limit, since the source does not state it; another knows none.
func TestFromModelsDevKnowsOpenAIsImageLimits(t *testing.T) {
	raw := []byte(`{"openai": {"name": "OpenAI", "env": ["OPENAI_API_KEY"], "npm": "@ai-sdk/openai", "models": {
		"gpt-6.1-terra": {"name": "GPT-6.1 Terra", "tool_call": true, "limit": {"context": 1000, "output": 100}},
		"gpt-x": {"name": "GPT X", "tool_call": true, "limit": {"context": 1000, "output": 100}}}}}`)
	c, err := FromModelsDev(raw)
	if err != nil {
		t.Fatal(err)
	}
	models := c.Providers["openai"].Models
	if m := models["gpt-6.1-terra"]; m.ImageEdgePixels != 6000 || m.ImagePixels != 10_000_000 {
		t.Errorf("gpt-6.1-terra = %+v, want images of 6000 pixels and 10 megapixels", m)
	}
	if m, ok := models["gpt-x"]; !ok || m.ImageEdgePixels != 0 || m.ImagePixels != 0 {
		t.Errorf("gpt-x = %+v, want no image limits", m)
	}
}

// OpenCode's providers take a conversation's cache key in the header they
// name, which the source does not state, and no other provider names one.
func TestOpenCodesProvidersNameTheirSessionHeader(t *testing.T) {
	c := withOwnFacts(Catalog{Providers: map[string]Provider{"opencode-go": {Name: "OpenCode Go"}, "deepseek": {Name: "DeepSeek"}}})
	if got := c.Providers["opencode-go"].CacheKeyHeader; got != "x-opencode-session" {
		t.Errorf("opencode-go header = %q, want x-opencode-session", got)
	}
	if got := c.Providers["deepseek"].CacheKeyHeader; got != "" {
		t.Errorf("deepseek header = %q, want none", got)
	}
}

// A Claude model that comes out after this was written binds its reasoning like
// the ones before it, so its version says so and no list has to name it.
func TestTheVersionOfAClaudeModelSaysWhetherItBindsThinking(t *testing.T) {
	for name, binds := range map[string]bool{
		"claude-3-5-sonnet-20241022": false, "claude-haiku-4-5-20251001": false, "claude-opus-4-8": false,
		"claude-opus-5": false, "claude-sonnet-5-20260601": false,
		"claude-fable-5-1": true, "claude-haiku-5-5-20260901": true, "claude-opus-5-99": true, "claude-opus-6": true,
		"claude-new": false, "": false,
	} {
		if got := bindsThinking(name); got != binds {
			t.Errorf("%q binds its reasoning: %v, want %v", name, got, binds)
		}
	}
}
