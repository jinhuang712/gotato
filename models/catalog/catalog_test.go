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
