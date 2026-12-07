package window

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The selector shows the efforts of the chosen model, and none for a model
// that takes none; the Prompt then names no effort.
func TestTheSelectorShowsTheModelsOwnEfforts(t *testing.T) {
	r := newRig(t)
	r.openModels()
	if !r.shows("Low") || !r.shows("Effort") {
		t.Fatalf("model-a's panel shows %q, want its efforts", r.tt.Texts())
	}
	if err := r.tt.Click("model-b"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(ended)
	if name, effort := r.app.modelLabel(); name != "model-b" || effort != "" {
		t.Errorf("label = %q %q, want model-b with no effort", name, effort)
	}
	r.openModels()
	if r.shows("Effort") || r.shows("High") {
		t.Errorf("model-b's panel shows %q, want no effort", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Advance(ended)
	r.say("hello", 0)
	r.until("the prompt reaches the Daemon", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 1
	})
	if got := r.daemon.prompts[0]; got.Model != "model-b" || got.Effort != "" {
		t.Errorf("prompt = %+v, want model-b with no effort", got)
	}
}

// An effort the chosen model does not take gives way to one it takes.
func TestAnEffortIsAmongTheModels(t *testing.T) {
	for _, c := range []struct {
		efforts   []string
		want, got string
	}{
		{[]string{"low", "high"}, "low", "low"},
		{[]string{"low", "high", "max"}, "xhigh", "high"},
		{[]string{"minimal", "low"}, "xhigh", "minimal"},
		{nil, "high", ""},
	} {
		if got := effortAmong(c.efforts, c.want); got != c.got {
			t.Errorf("%v wanting %q = %q, want %q", c.efforts, c.want, got, c.got)
		}
	}
}

// With models of more than one provider, the panel names each provider over
// its models; a model of a conversation kept before IDs named providers is
// found by its name.
func TestThePanelGroupsByProvider(t *testing.T) {
	r := newRig(t)
	c := r.app.catalog.Peek()
	c.Models = []contract.ModelInfo{
		{ID: "a/one", Name: "One", Provider: "Alpha"}, {ID: "b/two", Name: "Two", Provider: "Beta"},
	}
	c.DefaultModel = "a/one"
	r.app.catalog.Set(c)
	r.tt.Frame()
	r.openModels()
	if !r.shows("Alpha") || !r.shows("Beta") {
		t.Errorf("the panel shows %q, want the providers' names", r.tt.Texts())
	}
	if got := r.app.modelName("two"); got != "Two" {
		t.Errorf("modelName(two) = %q, want Two", got)
	}
}
