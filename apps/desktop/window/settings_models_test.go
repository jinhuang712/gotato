package window

import (
	"errors"
	"maps"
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

// called reports whether the Daemon was called as call says.
func (d *modelsDaemon) called(call string) bool {
	var calls []string
	d.locked(func() { calls = slices.Clone(d.calls) })
	return slices.Contains(calls, call)
}

// The page lists the connected providers, then one added with no key, each
// with how it connects; then the popular ones not connected, over the
// models of the connected ones. A provider of the catalog that is neither
// is not listed.
func TestModelsPageListsTheProviders(t *testing.T) {
	r, _ := newModelsRig(t)
	for _, pair := range [][2]string{{"DeepSeek", "OpenRouter"}, {"OpenRouter", "No key yet"}, {"No key yet", "Popular"}, {"Popular", "OpenAI"},
		{"OpenAI", "Find another provider"}, {"Something else? Ask the agent", "Haiku 5.5"}} {
		if !r.above(pair[0], pair[1]) {
			t.Errorf("%s is not drawn over %s: %q", pair[0], pair[1], r.tt.Texts())
		}
	}
	if r.shows("Mistral") || !r.shows("API key") {
		t.Errorf("the providers show %q", r.tt.Texts())
	}
}

// The models of each connected provider show under its name, with how many
// the composer offers, their windows and costs, and the default.
func TestModelsShowUnderTheirProvider(t *testing.T) {
	r, _ := newModelsRig(t)
	for _, want := range []string{"2 of 8", "1 of 2", "Haiku 5.5", "DeepSeek Flash", "Default", "1M", "128k"} {
		if !r.shows(want) {
			t.Errorf("the models do not show %q: %q", want, r.tt.Texts())
		}
	}
	if !r.above("Test model", "DeepSeek Flash") {
		t.Errorf("DeepSeek's models are not under Anthropic's: %q", r.tt.Texts())
	}
	if _, ok := r.tt.AccessNamed("$2 in, $10 out, per million tokens"); !ok {
		t.Error("the cost of Sonnet 5.5 does not name its rates")
	}
}

// A provider whose models are not listed has no group: its head would stand
// over no row, saying "0 of 0".
func TestAProviderWithNoModelsHasNoGroup(t *testing.T) {
	r, _ := newModelsRig(t)
	held := maps.Clone(r.app.models.held.Peek())
	delete(held, "deepseek")
	r.app.models.held.Set(held)
	r.tt.Frame()
	if r.shows("1 of 2") || r.shows("0 of 0") || !r.shows("2 of 8") {
		t.Errorf("the models show %q", r.tt.Texts())
	}
}

// Add key opens a masked field in the provider's row; adding hands the key
// to the Daemon and empties the field, and the key is never drawn.
func TestAddingAKeyCallsTheDaemonAndClearsTheField(t *testing.T) {
	r, d := newModelsRig(t)
	r.clickBeside("OpenAI", "Add key")
	r.tt.Frame()
	r.tt.Type("sk-made-up-42")
	r.tt.Frame()
	if r.shows("sk-made-up-42") {
		t.Error("the key is drawn as it is typed")
	}
	r.click("Add", func() bool {
		var n int
		d.locked(func() { n = len(d.keys) })
		return n == 1
	})
	d.locked(func() {
		if !slices.Equal(d.keys, []string{"openai=sk-made-up-42"}) {
			t.Errorf("the Daemon got %q", d.keys)
		}
	})
	if r.app.models.keyDraft.Peek() != "" || r.app.models.keyOpen.Peek() != "" {
		t.Error("the field still holds the key")
	}
}

// A connected provider's menu changes its key and removes it.
func TestAProvidersMenuRemovesItsKey(t *testing.T) {
	r, d := newModelsRig(t)
	r.click("Anthropic menu", func() bool { return true })
	r.tt.Key(0, ui.KeyR)
	r.tt.Frame()
	r.until("the key is removed", func() bool { return d.called("remove anthropic") })
	r.click("Anthropic menu", func() bool { return true })
	r.tt.Key(0, ui.KeyC)
	r.tt.Frame()
	if r.app.models.keyOpen.Peek() != "anthropic" || !r.shows("Save") {
		t.Errorf("Change key opens no field: %q", r.tt.Texts())
	}
}

// The switch offers a model in the composer, and Make default under the
// pointer or a right click makes one the default; each goes to the Daemon.
func TestTheSwitchAndDefaultCallTheDaemon(t *testing.T) {
	r, d := newModelsRig(t)
	toggle, ok := r.tt.AccessByRole(ui.RoleSwitch, "Offer Opus 5.5")
	if !ok {
		t.Fatal("no switch for Opus 5.5")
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
	r.until("the count follows", func() bool { return r.shows("3 of 8") })
	if err := r.tt.Hover("Haiku 5.5"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	r.click("Make default", func() bool { return d.called("default anthropic/claude-haiku-5-5") })
	if err := r.tt.RightClick("Opus 5.5"); err != nil {
		t.Fatal(err)
	}
	// The window draws the menu, and the letter beside its entry chooses it.
	r.tt.Key(0, ui.KeyM)
	r.tt.Frame()
	r.until("the default by the menu", func() bool { return d.called("default anthropic/claude-opus-5-5") })
}

// The search narrows the models to those whose name holds it.
func TestSearchNarrowsTheModels(t *testing.T) {
	r, _ := newModelsRig(t)
	r.click("Search the models", func() bool { return r.app.models.modelSearch.open.Peek() })
	r.tt.Type("opus")
	r.tt.Frame()
	if !r.shows("Opus 5.5") || !r.shows("Opus 5") || r.shows("Haiku 5.5") || r.shows("DeepSeek Flash") {
		t.Errorf("search for opus shows %q", r.tt.Texts())
	}
}

// A provider of more than foldPast models lists those turned on, and the
// rest on asking.
func TestAProviderOfManyModelsFolds(t *testing.T) {
	r, d := newModelsRig(t)
	many := slices.Clone(deepSeekModels())
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J"} {
		many = append(many, contract.ShownModel{ID: "deepseek/more-" + name, Name: "More " + name})
	}
	d.locked(func() { d.models["deepseek"] = many })
	r.app.models.held.Peek()["deepseek"].reload()
	r.until("the models load again", func() bool { return r.shows("Show all 12") })
	if r.shows("More A") || !r.shows("DeepSeek Flash") {
		t.Fatalf("the folded provider shows %q", r.tt.Texts())
	}
	r.click("Show all 12", func() bool { return r.shows("More J") })
}

// A size typed in a model's row is stated; the size suggested is taken by a
// click; and the page's menu turns suggestions off.
func TestASizeIsTypedInItsRow(t *testing.T) {
	r, _ := newModelsRig(t)
	stated := func() []contract.SetSoftCeiling {
		var out []contract.SetSoftCeiling
		r.daemon.count(func() int { out = slices.Clone(r.daemon.stated); return len(out) })
		return out
	}
	r.until("the sizes show", func() bool { return r.shows("250k") && r.shows("100k") })
	if err := r.tt.Hover("Haiku 5.5"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	r.click("Compacted past, for Haiku 5.5", func() bool { return true })
	r.tt.Type("300k")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	r.until("the size is stated", func() bool { return len(stated()) == 1 })
	// A size the person states gets no suggestion. The fake says its own sizes
	// again, with the suggestion.
	const suggested = "Use 300k: cost −6%, time +3%, compactions +32%"
	r.until("the sizes are read again", func() bool { _, shows := r.tt.AccessNamed(suggested); return shows })
	r.click(suggested, func() bool { return len(stated()) == 2 })
	want := []contract.SetSoftCeiling{{Model: "anthropic/claude-haiku-5-5", Tokens: 300_000}, {Model: "anthropic/claude-haiku-5-5", Tokens: 300_000}}
	if got := stated(); !slices.Equal(got, want) {
		t.Errorf("stated %+v, want %+v", got, want)
	}
	asks := len(r.asks())
	r.click("More", func() bool { return true })
	r.tt.Key(0, ui.KeyS)
	r.tt.Frame()
	r.until("the sizes are asked for again", func() bool { return len(r.asks()) > asks })
	if r.app.prefs.Peek().SuggestSize {
		t.Error("the menu left suggestions on")
	}
}

// Refresh catalog, in the page's menu, asks the Daemon, and a refresh
// that failed says so.
func TestRefreshTheCatalog(t *testing.T) {
	r, d := newModelsRig(t)
	refreshed := func() int {
		var n int
		d.locked(func() { n = d.refreshN })
		return n
	}
	refresh := func(done func() bool) {
		r.click("More", func() bool { return true })
		r.tt.Key(0, ui.KeyR)
		r.tt.Frame()
		r.until("the refresh", done)
	}
	refresh(func() bool { return refreshed() == 1 })
	d.locked(func() { d.refused = errNoSource })
	refresh(func() bool { return r.app.models.form.problem.Peek() != "" })
	r.tt.Frame()
	if !r.shows("The catalog could not be refreshed") {
		t.Errorf("a failed refresh says nothing: %q", r.tt.Texts())
	}
}

// Find another provider searches the catalog, and a provider found is
// connected by its key as a popular one is.
func TestFindAnotherProvider(t *testing.T) {
	r, d := newModelsRig(t)
	r.click("Find another provider", func() bool { return r.app.models.providerSearch.open.Peek() })
	r.tt.Type("mis")
	r.tt.Frame()
	if !r.shows("Mistral") || r.shows("Groq") {
		t.Fatalf("search for mis shows %q", r.tt.Texts())
	}
	r.clickBeside("Mistral", "Add key")
	r.tt.Frame()
	r.tt.Type("sk-mistral")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	r.until("the key is saved", func() bool {
		var keys []string
		d.locked(func() { keys = slices.Clone(d.keys) })
		return slices.Equal(keys, []string{"mistral=sk-mistral"})
	})
}

// Ask the agent leaves Settings for a new conversation whose composer asks
// for the provider.
func TestAskTheAgent(t *testing.T) {
	r, _ := newModelsRig(t)
	r.click("Something else? Ask the agent", func() bool { return r.app.panes.shown() != paneSettings })
	if got := r.app.draft.Peek(); got != modelsDraft(r.app.models.modelsFile()) {
		t.Errorf("the composer holds %q", got)
	}
}

// Closing Settings lets the models go, and opening it again asks for them
// anew.
func TestClosingSettingsLetsTheModelsGo(t *testing.T) {
	r, _ := newModelsRig(t)
	r.app.ToggleSettings()
	r.tt.Frame()
	if n := r.app.models.read(); n != 0 {
		t.Fatalf("with Settings closed the window keeps the models of %d providers", n)
	}
	r.app.ToggleSettings()
	r.tt.Frame()
	r.until("the models load again", func() bool { return r.app.models.read() == 2 })
}

// Models that could not be read while the Daemon was away are read again
// once it answers, and the page no longer says they could not be read.
func TestModelsAreReadAgainWhenTheDaemonAnswers(t *testing.T) {
	r, d := newModelsRig(t)
	r.app.ToggleSettings()
	r.tt.Frame()
	away := errors.New("the Daemon is away")
	d.locked(func() { d.unread = away })
	r.app.lost(away)
	r.app.ToggleSettings()
	r.tt.Frame()
	r.until("the page says so", func() bool { return r.shows("The models could not be read") })
	d.locked(func() { d.unread = nil })
	r.app.linked()
	r.until("the models are read again", func() bool { return r.app.models.read() == 2 })
	r.tt.Frame()
	if !r.shows("Haiku 5.5") || r.shows("The models could not be read") {
		t.Errorf("the models do not show, or the page still says they could not be read: %q", r.tt.Texts())
	}
}

// A request sent while the Daemon was away can fail after the Daemon answers
// again. Its provider was asked for anew by then, and the late failure says
// nothing.
func TestModelsThatFailLateAreReadAgain(t *testing.T) {
	r, d := newModelsRig(t)
	r.app.ToggleSettings()
	r.tt.Frame()
	away, late := errors.New("the Daemon is away"), make(chan struct{})
	d.locked(func() { d.unread, d.late = away, map[string]chan struct{}{"deepseek": late} })
	r.app.lost(away)
	r.app.ToggleSettings()
	r.tt.Frame()
	<-late
	r.until("the page says so", func() bool { return r.shows("The models could not be read") })
	d.locked(func() { d.unread = nil })
	r.app.linked()
	r.until("both providers are read again", func() bool { return r.app.models.read() == 2 })
	close(late)
	(<-r.posts)()
	r.tt.Frame()
	if r.app.models.read() != 2 || r.shows("The models could not be read") {
		t.Errorf("the page says the models could not be read: %q", r.tt.Texts())
	}
}
