package window

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// click clicks a text of the window and runs what the click posted.
func (r *rig) click(label string, done func() bool) {
	r.t.Helper()
	if err := r.tt.Click(label); err != nil {
		r.t.Fatalf("click %q: %v; the window shows %q", label, err, r.tt.Texts())
	}
	r.tt.Frame()
	r.until("the click of "+label, done)
}

// above reports whether the text upper is drawn over the text lower.
func (r *rig) above(upper, lower string) bool {
	u, ok1 := r.tt.Find(upper)
	l, ok2 := r.tt.Find(lower)
	return ok1 && ok2 && u.Y < l.Y
}

// The page lists the connected providers, then the added ones with no key,
// then Add a provider; a provider the person never added is not listed.
// Clicking a provider opens it.
func TestModelsPageListsAndSelectsProviders(t *testing.T) {
	r, _ := newModelsRig(t)
	for _, pair := range [][2]string{{"Anthropic", "DeepSeek"}, {"DeepSeek", "OpenRouter"}, {"OpenRouter", "Add a provider"}} {
		if !r.above(pair[0], pair[1]) {
			t.Errorf("%s is not listed over %s: %q", pair[0], pair[1], r.tt.Texts())
		}
	}
	if r.shows("Mistral") {
		t.Errorf("a provider the person did not add is listed")
	}
	if !r.shows("Haiku 5.5") || !r.shows("1M, $0.10, $0.50") || !r.shows("Default") {
		t.Errorf("the open provider's models do not show: %q", r.tt.Texts())
	}
	r.click("OpenRouter", func() bool { return r.app.models.detail.Peek().Provider.ID == "openrouter" })
	if !r.shows("Add key") || r.shows("Haiku 5.5") {
		t.Errorf("OpenRouter is not open: %q", r.tt.Texts())
	}
}

// Saving a key hands its value to the Daemon and empties the field; the key
// is never drawn.
func TestSavingAKeyCallsTheDaemonAndClearsTheField(t *testing.T) {
	r, d := newModelsRig(t)
	r.click("OpenRouter", func() bool { return r.app.models.detail.Peek().Provider.ID == "openrouter" })
	r.click("Add key", func() bool { return true })
	r.tt.Type("sk-made-up-42")
	r.tt.Frame()
	if r.shows("sk-made-up-42") {
		t.Errorf("the key is drawn as it is typed")
	}
	r.click("Save", func() bool {
		var n int
		d.locked(func() { n = len(d.keys) })
		return n == 1
	})
	d.locked(func() {
		if !slices.Equal(d.keys, []string{"openrouter=sk-made-up-42"}) {
			t.Errorf("the Daemon got %q", d.keys)
		}
	})
	if r.app.models.keyDraft.Peek() != "" || r.app.models.keyOpen.Peek() {
		t.Errorf("the field still holds the key")
	}
}

// The switch shows a model in the composer, and a right click makes one
// the default; both go to the Daemon.
func TestTheSwitchAndDefaultCallTheDaemon(t *testing.T) {
	r, d := newModelsRig(t)
	toggle, ok := r.tt.AccessByRole(ui.RoleSwitch, "Show Opus 5.5")
	if !ok {
		t.Fatalf("no switch for Opus 5.5")
	}
	r.tt.ClickAt(ui.Point{X: toggle.Bounds.X + toggle.Bounds.W/2, Y: toggle.Bounds.Y + toggle.Bounds.H/2})
	r.until("the switch", func() bool {
		var n int
		d.locked(func() { n = len(d.shown) })
		return n == 1
	})
	d.locked(func() {
		if d.shown[0] != (contract.ShowModel{Model: "anthropic/claude-opus-5-5", Shown: true}) {
			t.Errorf("the Daemon got %+v", d.shown)
		}
	})
	if err := r.tt.RightClick("Fable 5.2"); err != nil {
		t.Fatal(err)
	}
	if err := r.tt.ChooseMenuItem("Make default"); err != nil {
		t.Fatalf("choose Make default: %v; the menu holds %q", err, r.tt.Menu())
	}
	r.tt.Frame()
	r.until("the default", func() bool {
		var calls []string
		d.locked(func() { calls = slices.Clone(d.calls) })
		return slices.Contains(calls, "default anthropic/claude-fable-5-2")
	})
}

// Search narrows the models to those whose name holds it.
func TestSearchNarrowsTheModels(t *testing.T) {
	r, _ := newModelsRig(t)
	if err := r.tt.Click("Search the models"); err != nil {
		t.Fatal(err)
	}
	r.tt.Type("opus")
	r.tt.Frame()
	if !r.shows("Opus 5.5") || !r.shows("Opus 5") || r.shows("Haiku 5.5") {
		t.Errorf("search for opus shows %q", r.tt.Texts())
	}
}

// Refresh the catalog asks the Daemon, and a refresh that failed says so.
func TestRefreshTheCatalog(t *testing.T) {
	r, d := newModelsRig(t)
	refreshed := func() int {
		var n int
		d.locked(func() { n = d.refreshN })
		return n
	}
	r.click("Refresh the catalog", func() bool { return refreshed() == 1 })
	d.locked(func() { d.refused = errNoSource })
	r.click("Refresh the catalog", func() bool { return r.app.models.problem.Peek() != "" })
	r.tt.Frame()
	if !r.shows("The catalog could not be refreshed") {
		t.Errorf("a failed refresh says nothing: %q", r.tt.Texts())
	}
}

// Add a provider searches the catalog's providers, adds one, and adds a
// provider of one's own from the form.
func TestAddAProvider(t *testing.T) {
	r, d := newModelsRig(t)
	r.click("Add a provider", func() bool { return true })
	if err := r.tt.Click("Search the providers"); err != nil {
		t.Fatal(err)
	}
	r.tt.Type("mis")
	r.tt.Frame()
	if !r.shows("Mistral") || r.shows("Groq") {
		t.Errorf("search for mis shows %q", r.tt.Texts())
	}
	r.click("Add", func() bool { return r.app.models.selected.Peek() == "mistral" && !r.app.models.adding.Peek() })
	r.click("Add a provider", func() bool { return true })
	own := r.app.models.own
	own.name.Set("My gateway")
	own.endpoint.Set("https://gw.example/v1/chat/completions")
	own.variable.Set("GW_KEY")
	own.models.Set("small, large")
	r.tt.Frame()
	r.click("Add the provider", func() bool { return r.app.models.selected.Peek() == "own" })
	d.locked(func() {
		want := contract.NewProvider{Name: "My gateway", Wire: "openai-chat-completions", Endpoint: "https://gw.example/v1/chat/completions",
			KeyVariable: "GW_KEY", Models: []string{"small", "large"}}
		if len(d.added) != 2 || d.added[0].ID != "mistral" || !slices.Equal(d.added[1].Models, want.Models) || d.added[1].Name != want.Name ||
			d.added[1].Wire != want.Wire || d.added[1].KeyVariable != want.KeyVariable {
			t.Errorf("the Daemon got %+v", d.added)
		}
	})
}

// A price and a window are written short.
func TestModelFacts(t *testing.T) {
	for _, tc := range []struct {
		m    contract.ModelInfo
		want string
	}{
		{contract.ModelInfo{WindowTokens: 1_000_000, Rates: &contract.Rates{Input: 0.1, Output: 0.5}}, "1M, $0.10, $0.50"},
		{contract.ModelInfo{WindowTokens: 200_000, Rates: &contract.Rates{Input: 2, Output: 10}}, "200k, $2, $10"},
		{contract.ModelInfo{WindowTokens: 64_000}, "64k"},
		{contract.ModelInfo{Rates: &contract.Rates{Input: 0.075, Output: 0.3}}, "$0.075, $0.30"},
		{contract.ModelInfo{}, ""},
	} {
		if got := modelFacts(tc.m); got != tc.want {
			t.Errorf("modelFacts(%+v) = %q, want %q", tc.m, got, tc.want)
		}
	}
}

// Closing Settings lets the open provider's models go, and opening it again
// asks for them anew.
func TestClosingSettingsLetsTheModelsGo(t *testing.T) {
	r, _ := newModelsRig(t)
	r.app.ToggleSettings()
	r.tt.Frame()
	if n := len(r.app.models.detail.Peek().Models); n != 0 {
		t.Fatalf("with Settings closed the window keeps %d models", n)
	}
	r.app.ToggleSettings()
	r.tt.Frame()
	r.until("the provider loads again", func() bool { return len(r.app.models.detail.Peek().Models) > 0 })
}

// Models that could not be read while the Daemon was away are read again
// once it answers, and the page no longer says they could not be read.
func TestModelsAreReadAgainWhenTheDaemonAnswers(t *testing.T) {
	r, d := newModelsRig(t)
	away := errors.New("the Daemon is away")
	d.locked(func() { d.unread = away })
	r.app.lost(away)
	r.click("OpenRouter", func() bool { return r.shows("The provider could not be read") })
	if held := r.app.models.detail.Peek().Provider.ID; held == "openrouter" {
		t.Fatalf("the page holds %q, which could not be read", held)
	}
	d.locked(func() { d.unread = nil })
	r.app.link.Set(linkUp)
	r.tt.Frame()
	r.until("the provider is read again", func() bool { return r.app.models.detail.Peek().Provider.ID == "openrouter" })
	r.tt.Frame()
	if !r.shows("Add key") || r.shows("The provider could not be read") {
		t.Errorf("OpenRouter is not open, or the page still says it could not be read: %q", r.tt.Texts())
	}
}
