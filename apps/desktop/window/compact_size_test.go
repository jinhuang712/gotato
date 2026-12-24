package window

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/contract"
)

// suggestedFor is the sizes of a Daemon that suggests 300K for a model.
func suggestedFor(model string) contract.SoftCeilings {
	return contract.SoftCeilings{Compactions: 24, NeedsCompactions: 20, Models: []contract.SoftCeiling{
		{Model: model, Tokens: 400_000, Suggested: &contract.SuggestedCeiling{Tokens: 300_000, CostLess: 0.062, TimeMore: 0.028, CompactionsMore: 0.32}},
		{Model: "anthropic/claude-sonnet-5-5", Tokens: 250_000, Stated: true},
		{Model: "anthropic/claude-haiku-5-5", Tokens: 100_000},
		{Model: "deepseek/deepseek-flash"},
	}}
}

const (
	askedSize  = "Compact model-a at 300k instead of 400k?"
	reasonSize = "Cost\n\u22126%\nTime\n+3%\nCompactions\n+32%"
)

// endRun ends the Run of the open conversation.
func (r *rig) endRun(cv *conversation) {
	r.t.Helper()
	head := core.NewHeader("s1", "run-1", 0)
	head.Number = 2
	r.daemon.events <- core.RunEnded{Header: head, Status: core.RunStatusCompleted}
	r.until("the Run ends", func() bool { return !cv.live.Peek().Run().Running })
}

// asks is what the window asked the Daemon for a size, so far.
func (r *rig) asks() []bool {
	r.daemon.mu.Lock()
	defer r.daemon.mu.Unlock()
	return slices.Clone(r.daemon.sizeAsks)
}

// As a Run ends, a size the Daemon suggests for the model in use shows over
// the composer, and Use states it.
func TestASuggestedSizeShowsAsARunEnds(t *testing.T) {
	r := newRig(t)
	r.daemon.sizes = suggestedFor("model-a")
	cv := r.running()
	if len(r.asks()) != 0 || r.shows(askedSize) {
		t.Fatalf("the window asked %v before a Run ended", r.asks())
	}
	r.endRun(cv)
	r.until("the suggestion shows", func() bool { return r.shows(askedSize) })
	if !r.shows(reasonSize) {
		t.Errorf("the window shows %q", r.tt.Texts())
	}
	r.daemon.mu.Lock()
	r.daemon.sizes = contract.SoftCeilings{Models: []contract.SoftCeiling{{Model: "model-a", Tokens: 300_000, Stated: true}}}
	r.daemon.mu.Unlock()
	if err := r.tt.Click("Use 300k"); err != nil {
		t.Fatal(err)
	}
	r.until("the suggestion leaves and the size is stated", func() bool { return !r.shows(askedSize) && len(r.stated()) > 0 })
	if want := (contract.SetSoftCeiling{Model: "model-a", Tokens: 300_000}); len(r.daemon.stated) != 1 || r.daemon.stated[0] != want {
		t.Errorf("stated %+v, want %+v", r.daemon.stated, want)
	}
}

// A suggestion put away stays away, also in the next window, and one for
// another model than the one in use does not show.
func TestASuggestedSizeIsPutAway(t *testing.T) {
	r := newRig(t)
	r.app.prefs.path = filepath.Join(t.TempDir(), "window.json")
	r.daemon.sizes = suggestedFor("model-a")
	r.endRun(r.running())
	r.until("the suggestion shows", func() bool { return r.shows(askedSize) })
	r.app.picker.pickedModel.Set("model-b")
	r.tt.Frame()
	if r.shows(askedSize) {
		t.Error("the suggestion for one model shows with another in use")
	}
	r.app.picker.pickedModel.Set("")
	r.tt.Frame()
	if err := r.tt.Click("Dismiss"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if r.shows(askedSize) || !slices.Contains(loadPrefs(r.app.prefs.path).SizesPutAway, "model-a") {
		t.Error("the suggestion was not put away")
	}
	if len(r.daemon.stated) != 0 {
		t.Errorf("putting it away stated %+v", r.daemon.stated)
	}
}

// With suggestions turned off in the Models page's menu, the window asks for
// none as a Run ends.
func TestSuggestionsAreTurnedOff(t *testing.T) {
	r := newRig(t)
	r.daemon.sizes = suggestedFor("model-a")
	r.app.panes.showPage(pageModels)
	r.tt.Frame()
	r.until("the sizes are asked for", func() bool { return len(r.asks()) == 1 })
	r.click("More", func() bool { return true })
	r.tt.Key(0, ui.KeyS)
	r.tt.Frame()
	r.until("the sizes are asked for again", func() bool { return len(r.asks()) == 2 })
	if got := r.asks(); !slices.Equal(got, []bool{true, false}) || r.app.prefs.Peek().SuggestSize {
		t.Fatalf("asked %v, want a suggestion and then none", got)
	}
	r.app.panes.close()
	r.tt.Frame()
	r.endRun(r.running())
	if len(r.asks()) != 2 || r.shows(askedSize) {
		t.Errorf("asked %v with suggestions off", r.asks())
	}
}

// tell sends the window a notice, as the Daemon does.
func (r *rig) tell(kind string) {
	r.t.Helper()
	r.until("the window follows the notices", func() bool { return r.daemon.rules.told.Load() != nil })
	(*r.daemon.rules.told.Load())(contract.Notice{Kind: kind})
}

// The sizes are those of the models of the catalog, so a model that is connected
// while the window is open has its size too. Until something shows one, nobody
// asks.
func TestTheSizesFollowTheCatalog(t *testing.T) {
	r := newRig(t)
	r.running()
	r.tell(contract.NoticeCatalog)
	r.until("the catalog is read again", func() bool { return r.app.catalog.words.Peek() == 2 })
	if asked := r.asks(); len(asked) != 0 {
		t.Fatalf("the window asked %v before anything showed a size", asked)
	}
	r.daemon.sizes = contract.SoftCeilings{Models: []contract.SoftCeiling{{Model: "model-a", HardTokens: 900}}}
	r.app.ToggleContext()
	r.until("the page has the sizes", r.app.sizes.ceilings.heard)
	r.daemon.mu.Lock()
	r.daemon.sizes.Models = append(slices.Clone(r.daemon.sizes.Models), contract.SoftCeiling{Model: "model-b", Tokens: 96_000, HardTokens: 112_000})
	r.daemon.mu.Unlock()
	r.tell(contract.NoticeCatalog)
	r.until("the size of the new model", func() bool { _, known := r.app.sizes.of("model-b"); return known })
	if got := r.asks(); slices.Contains(got, true) {
		t.Errorf("asked %v: a page that shows the sizes in force asks for no suggestion", got)
	}
}

// A suggestion that shows stays as the catalog is read again.
func TestASuggestionOutlivesAChangeOfTheCatalog(t *testing.T) {
	r := newRig(t)
	r.daemon.sizes = suggestedFor("model-a")
	r.endRun(r.running())
	r.until("the suggestion shows", func() bool { return r.shows(askedSize) })
	r.tell(contract.NoticeCatalog)
	r.until("the sizes are asked for again", func() bool { return r.app.sizes.ceilings.words.Peek() == 2 })
	if got := r.asks(); !slices.Equal(got, []bool{true, true}) || !r.shows(askedSize) {
		t.Errorf("asked %v, and the window shows %q", got, r.tt.Texts())
	}
}

// refuse has the fake Daemon refuse what it is asked from now on.
func (r *rig) refuse(err error) {
	r.daemon.mu.Lock()
	defer r.daemon.mu.Unlock()
	r.daemon.refuse = err
}

// What is wrong with a size is said by the form it was given in: a mistyped one
// on the page, and nowhere once the page is closed, and a refused suggestion
// under the suggestion.
func TestAWrongSizeIsSaidWhereItWasGiven(t *testing.T) {
	const mistyped = "Type a size such as 250k or 1M"
	r, _ := newModelsRig(t)
	r.until("the sizes show", func() bool { return r.shows("250k") && r.shows("100k") })
	typeSize := func(text string) {
		t.Helper()
		if err := r.tt.Hover("Haiku 5.5"); err != nil {
			t.Fatal(err)
		}
		r.tt.Frame()
		r.click("Compacted past, for Haiku 5.5", func() bool { return true })
		r.tt.Command("selectAll")
		r.tt.Type(text)
	}
	typeSize("abc")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if !r.shows(mistyped) {
		t.Fatalf("the page says nothing of the size: %q", r.tt.Texts())
	}
	r.daemon.mu.Lock()
	r.daemon.sizes = suggestedFor("anthropic/claude-sonnet-5-5")
	r.daemon.mu.Unlock()
	r.app.sizes.load()
	r.app.panes.close()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	r.until("the suggestion shows", func() bool { return r.shows("Compact claude-sonnet-5-5 at 300k") })
	if r.shows(mistyped) {
		t.Errorf("the suggestion says what was typed in Settings: %q", r.tt.Texts())
	}
	r.refuse(errRefused)
	r.click("Use 300k", func() bool { return r.shows("The size could not be changed: the Session is busy.") })
	r.app.panes.showPage(pageModels)
	r.tt.Frame()
	r.until("the page shows", func() bool { return r.shows("Haiku 5.5") })
	if r.shows("The size could not be changed") || r.shows(mistyped) {
		t.Errorf("the page says what it was not asked: %q", r.tt.Texts())
	}
	// A size that was still being typed as the page closed is said on none.
	typeSize("xyz")
	r.app.panes.close()
	settle(r.tt)
	r.app.panes.showPage(pageModels)
	settle(r.tt)
	if r.shows(mistyped) {
		t.Errorf("the page says at once what is wrong with a size of its last showing: %q", r.tt.Texts())
	}
}

// A change has its sign, and one that rounds to nothing has none.
func TestAChangeIsWrittenWithItsSign(t *testing.T) {
	for share, want := range map[float64]string{0.32: "+32%", -0.062: "\u22126%", 0.004: "0%", -0.004: "0%"} {
		if got := changeOf(share); got != want {
			t.Errorf("%v = %q, want %q", share, got, want)
		}
	}
}

// While too few compactions say anything, the menu says how far it is.
func TestTheMenuSaysWhatASuggestionNeeds(t *testing.T) {
	a := sampleApp()
	a.sizes.ceilings.hear(contract.SoftCeilings{Compactions: 3, NeedsCompactions: 20})
	if got := a.sizes.suggestShort(); got != "3 of 20 compactions" {
		t.Errorf("note = %q", got)
	}
	a.sizes.ceilings.hear(contract.SoftCeilings{Compactions: 24, NeedsCompactions: 20})
	if got := a.sizes.suggestShort(); got != "" {
		t.Errorf("with enough compactions the note is %q", got)
	}
}

func TestSnapshotSuggestedSize(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.sizes.ceilings.hear(suggestedFor(a.picker.model()))
	snap(t, "suggested-size", snapWidth, snapHeight, a.View)
}
