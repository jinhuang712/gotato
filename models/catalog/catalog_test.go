package catalog

import (
	"slices"
	"testing"
)

// The embedded snapshot parses, and holds the models the app is used with.
func TestTheSnapshotParses(t *testing.T) {
	c := Embedded()
	anthropic := c.Providers["anthropic"]
	if anthropic.Wire != WireAnthropicMessages || !slices.Contains(anthropic.Env, "ANTHROPIC_API_KEY") {
		t.Errorf("anthropic = %s %v", anthropic.Wire, anthropic.Env)
	}
	haiku := anthropic.Models["claude-haiku-5-5"]
	if haiku.Window == 0 || haiku.Rates == nil || len(haiku.Efforts) == 0 {
		t.Errorf("claude-haiku-5-5 = %+v", haiku)
	}
	for id, p := range c.Providers {
		if !p.Wire.Known() || p.Endpoint == "" || len(p.Models) == 0 {
			t.Errorf("provider %s = %s %q with %d models", id, p.Wire, p.Endpoint, len(p.Models))
		}
	}
}

// Over puts the facts it states over a provider and its models, and adds a
// model, without changing the provider it started from.
func TestOverPutsFactsOver(t *testing.T) {
	base := Provider{Name: "A", Env: []string{"A_KEY"}, Wire: WireChatCompletions, Endpoint: "https://a.test",
		Models: map[string]Model{"m": {Name: "M", Window: 10, Efforts: []string{"low"}}}}
	got := base.Over(Provider{Endpoint: "https://b.test", Env: []string{"B_KEY"},
		Models: map[string]Model{"m": {Window: 20}, "n": {Name: "N"}}})
	if got.Name != "A" || got.Endpoint != "https://b.test" || !slices.Equal(got.Env, []string{"B_KEY", "A_KEY"}) {
		t.Errorf("provider = %+v", got)
	}
	if m := got.Models["m"]; m.Name != "M" || m.Window != 20 || len(m.Efforts) != 1 {
		t.Errorf("model m = %+v", m)
	}
	if got.Models["n"].Name != "N" || base.Models["m"].Window != 10 || len(base.Models) != 1 {
		t.Errorf("models = %+v, base = %+v", got.Models, base.Models)
	}
}

// A team states a model's images over the catalog's: an empty list of inputs
// says the model takes text alone, and an edge or a size puts its own over.
func TestOverStatesWhichImagesAModelTakes(t *testing.T) {
	seeing := Model{Inputs: []string{"text", InputImage}, ImageEdgePixels: 2576, ImagePixels: 3_750_000}
	if m := seeing.Over(Model{Inputs: []string{}}); m.TakesImages() || m.ImageEdgePixels != 2576 {
		t.Errorf("inputs stated empty = %+v, want text alone", m)
	}
	if m := (Model{}).Over(Model{Inputs: []string{InputImage}, ImageEdgePixels: 1024}); !m.TakesImages() || m.ImageEdgePixels != 1024 || m.ImagePixels != 0 {
		t.Errorf("images stated over an unknown model = %+v", m)
	}
	if m := seeing.Over(Model{Window: 1}); !m.TakesImages() || m.ImagePixels != 3_750_000 {
		t.Errorf("a fact that says nothing of images = %+v, want the catalog's", m)
	}
}

// The Anthropic models that refuse reasoning sent back under another prefix
// say so in the embedded snapshot, and no other model of the provider does.
func TestTheSnapshotStatesWhichModelsBindThinking(t *testing.T) {
	binding := []string{"claude-fable-5-1", "claude-fable-5-2", "claude-haiku-5-5", "claude-opus-5-5", "claude-sonnet-5-5"}
	var got []string
	for id, m := range Embedded().Providers["anthropic"].Models {
		if m.ThinkingBinding {
			got = append(got, id)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, binding) {
		t.Errorf("models that bind thinking = %v, want %v", got, binding)
	}
}

// A team states that a model of its own gateway binds thinking, over a
// catalog that does not know the model; a fact that says nothing of it keeps
// the catalog's.
func TestOverStatesThatAModelBindsThinking(t *testing.T) {
	if m := (Model{}).Over(Model{ThinkingBinding: true}); !m.ThinkingBinding {
		t.Errorf("binding stated over an unknown model = %+v", m)
	}
	if m := (Model{ThinkingBinding: true}).Over(Model{Window: 1}); !m.ThinkingBinding {
		t.Errorf("a fact that says nothing of binding = %+v, want the catalog's", m)
	}
}

// The catalog the program carries states which of Anthropic's models take a
// system message in mid-conversation, whether it is read whole or lightly.
func TestTheEmbeddedCatalogStatesWhichModelsTakeASystemMessage(t *testing.T) {
	lean, err := NewStore(StoreConfig{}).Lean(func(id string, _ Provider) bool { return id == "anthropic" })
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]Catalog{"whole": Embedded(), "lean": lean} {
		models := c.Providers["anthropic"].Models
		for _, id := range anthropicMidSystem {
			if m, ok := models[id]; !ok || !m.MidSystem {
				t.Errorf("%s: %s = %+v (%v), want the system message stated", name, id, m, ok)
			}
		}
		for _, id := range []string{"claude-sonnet-5", "claude-opus-4-7", "claude-haiku-4-5"} {
			if m, ok := models[id]; !ok || m.MidSystem {
				t.Errorf("%s: %s = %+v (%v), want no system message stated", name, id, m, ok)
			}
		}
	}
}

// A provider of the person's own states that a model takes a system message
// in mid-conversation, and a fact the catalog states stays.
func TestOverStatesThatAModelTakesASystemMessage(t *testing.T) {
	if m := (Model{}).Over(Model{MidSystem: true}); !m.MidSystem {
		t.Errorf("a fact the person states is not put over: %+v", m)
	}
	if m := (Model{MidSystem: true}).Over(Model{Window: 5}); !m.MidSystem || m.Window != 5 {
		t.Errorf("a fact the catalog states is lost: %+v", m)
	}
}

// The catalog the program carries states which of Anthropic's models write
// notes between their Tool calls, and a provider of the person's own states it
// for a model of theirs.
func TestTheEmbeddedCatalogStatesWhichModelsWriteNotes(t *testing.T) {
	var got []string
	for id, m := range Embedded().Providers["anthropic"].Models {
		if m.ProgressNotes {
			got = append(got, id)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, anthropicNotes) {
		t.Errorf("models that write notes = %v, want %v", got, anthropicNotes)
	}
	if m := (Model{}).Over(Model{ProgressNotes: true}); !m.ProgressNotes {
		t.Errorf("a fact the person states is not put over: %+v", m)
	}
}

// A person's provider names a cache key header over the catalog's, and one that
// names none keeps the catalog's.
func TestOverPutsTheCacheKeyHeaderOver(t *testing.T) {
	base := Provider{CacheKeyHeader: "x-opencode-session"}
	if got := base.Over(Provider{}).CacheKeyHeader; got != "x-opencode-session" {
		t.Errorf("kept = %q, want the catalog's", got)
	}
	if got := base.Over(Provider{CacheKeyHeader: "x-mine"}).CacheKeyHeader; got != "x-mine" {
		t.Errorf("stated = %q, want the person's", got)
	}
}

// The embedded snapshot names OpenCode's session header for both of its
// providers, which refuse a request without it.
func TestTheEmbeddedCatalogNamesOpenCodesSessionHeader(t *testing.T) {
	for _, id := range []string{"opencode", "opencode-go"} {
		if got := Embedded().Providers[id].CacheKeyHeader; got != "x-opencode-session" {
			t.Errorf("%s header = %q, want x-opencode-session", id, got)
		}
	}
}
