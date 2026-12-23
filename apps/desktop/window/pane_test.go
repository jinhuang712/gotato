package window

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// openPanes are the panes that are open in the conversation's place, also one
// that another covers.
func openPanes(a *App) []pane {
	var open []pane
	if a.panes.settingsShown.Peek() {
		open = append(open, paneSettings)
	}
	if a.panes.inspection.Peek() != (inspectionTarget{}) {
		open = append(open, paneContext)
	}
	if a.spaces.target.Peek() != (wsTarget{}) {
		open = append(open, paneWorkspace)
	}
	if a.search.shown.Peek() {
		open = append(open, paneSearch)
	}
	return open
}

// showOnly leaves the pane it keeps as it was, closes each other, and changes
// nothing else of the window.
func TestShowOnlyClosesEveryOtherPane(t *testing.T) {
	context, space := inspectionTarget{card: cardContext, item: "m1"}, wsTarget{id: "taxes"}
	for keep, want := range map[pane][]pane{
		paneBody:      nil,
		paneSettings:  {paneSettings},
		paneContext:   {paneContext},
		paneWorkspace: {paneWorkspace},
		paneSearch:    {paneSearch},
	} {
		a := New(Config{})
		t.Cleanup(a.Close)
		a.panes.settingsShown.Set(true)
		a.panes.settingsPage.Set(pageKeymap)
		a.panes.inspection.Set(context)
		a.spaces.target.Set(space)
		a.spaces.edit.name.Set("Taxes 2026")
		a.search.shown.Set(true)
		a.search.text.Set("chat.go")
		a.room.overviewShown.Set(true)
		a.find.open.Set(true)
		a.picker.modelOpen.Set(true)
		a.convs.selected.Set("s1")
		a.draft.Set("a draft")

		a.panes.showOnly(keep)
		if got := openPanes(a); !slices.Equal(got, want) {
			t.Errorf("keeping %v left %v open, want %v", keep, got, want)
		}
		if keep == paneContext && a.panes.inspection.Peek() != context {
			t.Errorf("the inspection kept is of %+v", a.panes.inspection.Peek())
		}
		if keep == paneWorkspace && a.spaces.target.Peek() != space {
			t.Errorf("the Workspace kept is %+v", a.spaces.target.Peek())
		}
		if a.panes.settingsPage.Peek() != pageKeymap || a.spaces.edit.name.Peek() != "Taxes 2026" || a.search.text.Peek() != "chat.go" {
			t.Errorf("keeping %v changed what a pane holds", keep)
		}
		if !a.room.overviewShown.Peek() || !a.find.open.Peek() || !a.picker.modelOpen.Peek() || a.convs.selected.Peek() != "s1" || a.draft.Peek() != "a draft" {
			t.Errorf("keeping %v changed what is no pane", keep)
		}
	}
}

// Closing panes that are closed wakes nothing that follows them.
func TestShowOnlyOfClosedPanesWakesNothing(t *testing.T) {
	a := New(Config{})
	t.Cleanup(a.Close)
	woken := 0
	ui.NewTester(func() {
		ui.WatchFunc(func() []any {
			return []any{a.panes.settingsShown.Get(), a.panes.inspection.Get(), a.spaces.target.Get(), a.search.shown.Get()}
		}, func(_, _ []any) { woken++ }, nil)
	}, rigWidth, rigHeight).Frame()
	woken = 0
	for _, keep := range []pane{paneBody, paneSettings, paneContext, paneWorkspace, paneSearch} {
		a.panes.showOnly(keep)
	}
	if woken != 0 {
		t.Errorf("closing closed panes woke their reader %d times", woken)
	}
	a.search.shown.Set(true)
	a.panes.showOnly(paneBody)
	if woken != 2 {
		t.Errorf("opening and closing the search woke its reader %d times, want 2", woken)
	}
}

// paneWay is a way the person opens a pane.
type paneWay struct {
	name string
	to   pane
	open func(a *App)
}

// paneWays are the ways to every pane, two of them to the conversation and to
// the Workspace view.
var paneWays = []paneWay{
	{"a conversation", paneBody, func(a *App) { a.open("s2") }},
	{"New conversation", paneBody, (*App).startNew},
	{"Settings", paneSettings, (*App).ToggleSettings},
	{"Context", paneContext, func(a *App) { a.panes.openContextAt("") }},
	{"a Workspace", paneWorkspace, func(a *App) { a.spaces.open("taxes") }},
	{"a new Workspace", paneWorkspace, func(a *App) { a.spaces.openNew() }},
	{"Search", paneSearch, (*App).OpenSearch},
}

// wantPane fails the test unless the window shows the pane, with no other one
// open under it and the focus where the pane takes it.
func (r *rig) wantPane(what string, want pane) {
	r.t.Helper()
	settle(r.tt)
	var open []pane
	if want != paneBody {
		open = []pane{want}
	}
	if got := openPanes(r.app); r.app.panes.shown() != want || !slices.Equal(got, open) {
		r.t.Errorf("%s: the window shows %v with %v open, want %v alone", what, r.app.panes.shown(), got, want)
	}
	if want == paneBody && !r.typing() {
		r.t.Errorf("%s: the composer has no focus", what)
	}
	if want == paneSearch && !r.app.search.field.Focused() {
		r.t.Errorf("%s: the field of the search has no focus", what)
	}
}

// Whatever pane shows, each way to another opens that one alone.
func TestEveryPaneGivesItsPlaceToEveryOther(t *testing.T) {
	r := spaceSide(t)
	for _, from := range paneWays {
		for _, to := range paneWays {
			if from.to == paneSettings && to.to == paneSettings {
				continue // The way to Settings is the way out of it too.
			}
			r.app.open("s1")
			if to.to == paneContext && from.name == "New conversation" {
				continue // There is no conversation to inspect.
			}
			from.open(r.app)
			r.wantPane(from.name, from.to)
			to.open(r.app)
			r.wantPane(from.name+" to "+to.name, to.to)
		}
	}
	r.app.open("s1")
	r.app.ToggleSettings()
	r.wantPane("Settings", paneSettings)
	r.app.ToggleSettings()
	r.wantPane("Settings to Settings", paneBody)
}

// The Models page opened from a start with no provider leaves the pane under it
// open, and leaving Settings goes back to it. The next way to a pane closes
// both.
func TestModelsPageOverAPaneGoesBackToIt(t *testing.T) {
	r := spaceSide(t)
	for _, under := range paneWays {
		if under.to == paneBody || under.to == paneSettings {
			continue // Neither is a pane that Settings can cover.
		}
		r.app.open("s1")
		under.open(r.app)
		r.app.panes.openModels()
		settle(r.tt)
		if got := openPanes(r.app); r.app.panes.shown() != paneSettings || len(got) != 2 {
			t.Errorf("the Models page over %s shows %v with %v open", under.name, r.app.panes.shown(), got)
		}
		r.app.panes.settingsShown.Set(false)
		settle(r.tt)
		if got := openPanes(r.app); r.app.panes.shown() != under.to || !slices.Equal(got, []pane{under.to}) {
			t.Errorf("leaving the Models page over %s shows %v with %v open", under.name, r.app.panes.shown(), got)
		}
		for _, to := range paneWays {
			if to.to == paneSettings {
				continue
			}
			r.app.open("s1")
			under.open(r.app)
			r.app.panes.openModels()
			to.open(r.app)
			r.wantPane("the Models page over "+under.name+" to "+to.name, to.to)
		}
	}
}

// With no conversation to inspect, the way to an inspection does nothing: what
// shows stays.
func TestContextOfNoConversationClosesNothing(t *testing.T) {
	r := spaceSide(t)
	for _, from := range paneWays {
		if from.to == paneContext || from.name == "a conversation" {
			continue
		}
		r.app.startNew()
		from.open(r.app)
		r.app.ToggleContext()
		r.wantPane("Context of no conversation after "+from.name, from.to)
	}
}

// A result that came while a pane covered its conversation stays new when the
// person starts another conversation from there, since they never saw it.
func TestNewConversationLeavesACoveredResultNew(t *testing.T) {
	ways := map[string]func(r *rig, bar map[string]*mygo.MenuItem, button string){
		"a call":     func(r *rig, _ map[string]*mygo.MenuItem, _ string) { r.app.startNew() },
		"the menu":   func(r *rig, bar map[string]*mygo.MenuItem, _ string) { r.pickBar(bar["New Conversation"]) },
		"its button": func(r *rig, _ map[string]*mygo.MenuItem, button string) { r.clickNamed(button) },
	}
	// button starts a conversation from the pane. Settings have the sidebar's
	// place, and offer one of their own.
	for _, cover := range []struct {
		name, button string
		to           pane
		open         func(a *App)
	}{
		{"Settings", rulesAsk, paneSettings, func(a *App) { a.panes.settingsPage.Set(pageRules); a.ToggleSettings() }},
		{"Context", "New conversation", paneContext, func(a *App) { a.panes.openContextAt("") }},
		{"a Workspace", "New conversation", paneWorkspace, func(a *App) { a.spaces.openNew() }},
		{"Search", "New conversation", paneSearch, (*App).OpenSearch},
	} {
		for name, start := range ways {
			t.Run(cover.name+" by "+name, func(t *testing.T) {
				r, bar := barRig(t)
				path := filepath.Join(t.TempDir(), "window.json")
				r.app.prefs.path, r.app.cfg.Now = path, func() time.Time { return fixedNow }
				r.app.prefs.keep(tracking())
				ends := func(ago time.Duration) time.Time {
					last := lastRun("completed", ago)
					r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "One", UpdatedAt: fixedNow, Last: last}})
					settle(r.tt)
					return last.EndedAt
				}
				r.app.open("s1")
				looked := ends(time.Hour)
				cover.open(r.app)
				r.wantPane(cover.name, cover.to)
				ends(time.Minute)

				start(r, bar, cover.button)
				r.wantPane("a new conversation", paneBody)
				if r.app.convs.selected.Peek() != "" || r.state("s1") != cardDone {
					t.Errorf("with %q open the covered result has the state %d, want %d", r.app.convs.selected.Peek(), r.state("s1"), cardDone)
				}
				for where, p := range map[string]Prefs{"window": r.app.prefs.Peek(), "file": loadPrefs(path)} {
					if got := p.Seen["s1"]; !got.Equal(looked) {
						t.Errorf("the %s says the result of %v was looked at, want %v", where, got, looked)
					}
				}
			})
		}
	}
}

// The view of a Workspace opens with nothing left of what the person did in
// the one before it, whichever of them that was.
func TestAWorkspaceViewOpensAfresh(t *testing.T) {
	r := spaceSide(t)
	for name, again := range map[string]func(){
		"another Workspace":  func() { r.app.spaces.open("garden") },
		"by way of Settings": func() { r.app.ToggleSettings(); r.app.spaces.open("taxes") },
	} {
		r.app.spaces.open("taxes")
		r.app.spaces.edit.naming.Set(true)
		r.app.spaces.edit.confirm.Set(true)
		again()
		r.wantPane(name, paneWorkspace)
		if e := &r.app.spaces.edit; e.naming.Peek() || e.confirm.Peek() {
			t.Errorf("%s: the view opens on an edit of the one before", name)
		}
	}
}

// The state of each part of Settings knows the App it belongs to.
func TestNewWiresSettingsToTheirApp(t *testing.T) {
	a := New(Config{})
	t.Cleanup(a.Close)
	for name, got := range map[string]*App{"models": a.models.a, "mcp": a.mcp.a, "rules": a.rules.a, "suggested": a.suggested.a} {
		if got != a {
			t.Errorf("%s belongs to %p, want %p", name, got, a)
		}
	}
}
