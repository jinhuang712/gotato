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
	askedSize  = "Compact model-a conversations at 300k instead of 400k?"
	reasonSize = "On your past conversations: cost \u22126%, time +3%, compactions +32%"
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
	r.until("the suggestion leaves", func() bool { return !r.shows(askedSize) })
	if want := (contract.SetSoftCeiling{Model: "model-a", Tokens: 300_000}); len(r.daemon.stated) != 1 || r.daemon.stated[0] != want {
		t.Errorf("stated %+v, want %+v", r.daemon.stated, want)
	}
}

// A suggestion put away stays away, also in the next window, and one for
// another model than the one in use does not show.
func TestASuggestedSizeIsPutAway(t *testing.T) {
	r := newRig(t)
	r.app.cfg.PrefsPath = filepath.Join(t.TempDir(), "window.json")
	r.daemon.sizes = suggestedFor("model-a")
	r.endRun(r.running())
	r.until("the suggestion shows", func() bool { return r.shows(askedSize) })
	r.app.pickedModel.Set("model-b")
	r.tt.Frame()
	if r.shows(askedSize) {
		t.Error("the suggestion for one model shows with another in use")
	}
	r.app.pickedModel.Set("")
	r.tt.Frame()
	if err := r.tt.Click("Dismiss"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if r.shows(askedSize) || !slices.Contains(loadPrefs(r.app.cfg.PrefsPath).SizesPutAway, "model-a") {
		t.Error("the suggestion was not put away")
	}
	if len(r.daemon.stated) != 0 {
		t.Errorf("putting it away stated %+v", r.daemon.stated)
	}
}

// With suggestions turned off the window asks for none as a Run ends, and the
// page still shows the sizes.
func TestSuggestionsAreTurnedOff(t *testing.T) {
	r := newRig(t)
	r.daemon.sizes = suggestedFor("model-a")
	r.app.settingsPage.Set(pageCompaction)
	r.app.settingsShown.Set(true)
	r.tt.Frame()
	r.until("the sizes show", func() bool { return r.shows("Compacted past 400k") })
	toggle, ok := r.tt.AccessByRole(ui.RoleSwitch, "Suggest a size")
	if !ok {
		t.Fatalf("there is no switch; the page shows %q", r.tt.Texts())
	}
	r.tt.ClickAt(ui.Point{X: toggle.Bounds.X + toggle.Bounds.W/2, Y: toggle.Bounds.Y + toggle.Bounds.H/2})
	r.tt.Frame()
	r.until("the sizes are asked for again", func() bool { return len(r.asks()) == 2 })
	if got := r.asks(); !slices.Equal(got, []bool{true, false}) || r.app.prefs.Peek().SuggestSize {
		t.Fatalf("asked %v, want a suggestion and then none", got)
	}
	r.app.settingsShown.Set(false)
	r.tt.Frame()
	r.endRun(r.running())
	if len(r.asks()) != 2 || r.shows(askedSize) {
		t.Errorf("asked %v with suggestions off", r.asks())
	}
}

// The page takes a suggestion, and gives a model its default back.
func TestTheCompactionPageChangesASize(t *testing.T) {
	r := newRig(t)
	r.daemon.sizes = suggestedFor("model-a")
	r.app.settingsPage.Set(pageCompaction)
	r.app.settingsShown.Set(true)
	r.tt.Frame()
	r.until("the sizes show", func() bool {
		return r.shows("Compacted past 250k, your choice") && r.shows("Compacted when nearly full")
	})
	for i, label := range []string{"Use 300k", "Use the default"} {
		if err := r.tt.Click(label); err != nil {
			t.Fatal(err)
		}
		r.until(label, func() bool { return r.daemon.count(func() int { return len(r.daemon.stated) }) == i+1 })
	}
	want := []contract.SetSoftCeiling{{Model: "model-a", Tokens: 300_000}, {Model: "anthropic/claude-sonnet-5-5"}}
	if !slices.Equal(r.daemon.stated, want) {
		t.Errorf("stated %+v, want %+v", r.daemon.stated, want)
	}
}

// A larger size may be suggested too, which compacts less.
func TestASuggestedSizeMayCompactLess(t *testing.T) {
	if got := sizeReason(contract.SuggestedCeiling{CostLess: 0.1, TimeMore: -0.02, CompactionsMore: -0.5}); got !=
		"cost \u221210%, time \u22122%, compactions \u221250%" {
		t.Errorf("reason = %q", got)
	}
}

// While too few compactions say anything, the page says how far it is.
func TestThePageSaysWhatASuggestionNeeds(t *testing.T) {
	a := sampleApp()
	a.sizes.now.Set(contract.SoftCeilings{Compactions: 3, NeedsCompactions: 20})
	if got := a.suggestNote(); got != "Balances cost and compactions, from your past conversations. It needs at least 20 compactions to go by, and has 3." {
		t.Errorf("note = %q", got)
	}
}

func TestSnapshotSuggestedSize(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.sizes.now.Set(suggestedFor(a.model()))
	snap(t, "suggested-size", snapWidth, snapHeight, a.View)
}

func TestSnapshotCompactionPage(t *testing.T) {
	a := settingsApp(pageCompaction, new([]string), new([]string))
	a.sizes.now.Set(suggestedFor("anthropic/claude-opus-5-5"))
	snap(t, "settings-compaction-sizes", snapWidth, snapHeight, a.View)
}
