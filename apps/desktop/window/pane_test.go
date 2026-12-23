package window

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A pane takes the place of the one before it, whatever that was, and changes
// nothing else of the window.
func TestAPaneTakesThePlaceAndNothingElse(t *testing.T) {
	a := New(Config{})
	t.Cleanup(a.Close)
	a.convs.selected.Set("s1")
	a.convs.byID["s1"] = &conversation{id: "s1"}
	space := a.spaces.newPage("taxes")
	space.name.Set("Taxes 2026")
	context := inspectionTarget{card: cardContext, item: "m1"}
	ways := map[pane]func(){
		{}:                                      a.panes.close,
		{kind: paneSettings, page: pageKeymap}:  func() { a.panes.showPage(pageKeymap) },
		{kind: paneInspection, target: context}: func() { a.panes.showInspection(context) },
		{kind: paneWorkspace, space: space}:     func() { a.panes.showSpace(space) },
		{kind: paneSearch}:                      a.panes.showSearch,
	}
	a.search.text.Set("chat.go")
	a.room.overviewShown.Set(true)
	a.find.open.Set(true)
	a.picker.modelOpen.Set(true)
	a.draft.write("a draft")
	for from, open := range ways {
		for to, show := range ways {
			open()
			show()
			if got := a.panes.now.Peek(); got != to {
				t.Errorf("after %+v the window shows %+v, want %+v", from, got, to)
			}
			if a.search.text.Peek() != "chat.go" || space.name.Peek() != "Taxes 2026" {
				t.Errorf("%+v after %+v changed what a pane holds", to, from)
			}
			if !a.room.overviewShown.Peek() || !a.find.open.Peek() || !a.picker.modelOpen.Peek() || a.convs.selected.Peek() != "s1" || a.draft.Peek() != "a draft" {
				t.Errorf("%+v after %+v changed what is no pane", to, from)
			}
		}
	}
}

// Showing the pane that shows wakes nothing that follows it.
func TestTheSamePaneWakesNothing(t *testing.T) {
	a := New(Config{})
	t.Cleanup(a.Close)
	woken := 0
	ui.NewTester(func() {
		ui.Watch(a.panes.now.Get, func(_, _ pane) { woken++ })
	}, rigWidth, rigHeight).Frame()
	woken = 0
	a.panes.close()
	if woken != 0 {
		t.Errorf("closing no pane woke its reader %d times", woken)
	}
	a.panes.showSearch()
	a.panes.showSearch()
	a.panes.close()
	if woken != 2 {
		t.Errorf("opening and closing the search woke its reader %d times, want 2", woken)
	}
}

// Settings open on the page they were left on, and on the page of the MCP
// servers when it was one that it leads to.
func TestSettingsOpenOnTheLastPage(t *testing.T) {
	a := New(Config{})
	t.Cleanup(a.Close)
	for left, want := range map[settingsPage]settingsPage{pageKeymap: pageKeymap, pageMCPUse: pageMCP} {
		a.openSettings(left)
		a.ToggleSettings()
		a.ToggleSettings()
		if got := a.panes.now.Peek(); got.kind != paneSettings || got.page != want {
			t.Errorf("left on page %d, Settings open on %+v, want page %d", left, got, want)
		}
		a.ToggleSettings()
	}
}

// paneWay is a way the person opens a pane.
type paneWay struct {
	name string
	to   paneKind
	open func(a *App)
}

// paneWays are the ways to every pane, two of them to the conversation and to
// the Workspace view.
var paneWays = []paneWay{
	{"a conversation", paneBody, func(a *App) { a.open("s2") }},
	{"New conversation", paneBody, (*App).startNew},
	{"Settings", paneSettings, (*App).ToggleSettings},
	{"Context", paneInspection, func(a *App) { a.panes.showContext("") }},
	{"a Workspace", paneWorkspace, func(a *App) { a.spaces.open("taxes") }},
	{"a new Workspace", paneWorkspace, func(a *App) { a.spaces.openNew() }},
	{"Search", paneSearch, (*App).OpenSearch},
}

// wantPane fails the test unless the window shows a pane of the kind, with the
// focus where that pane takes it.
func (r *rig) wantPane(what string, want paneKind) {
	r.t.Helper()
	settle(r.tt)
	if got := r.app.panes.shown(); got != want {
		r.t.Errorf("%s: the window shows %v, want %v", what, got, want)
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
			if to.to == paneInspection && from.name == "New conversation" {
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

// The page that a start with no provider opens takes the place of what showed,
// and leaving it goes to the conversation, as leaving any page does.
func TestLeavingTheModelsPageGoesToTheConversation(t *testing.T) {
	r := spaceSide(t)
	for _, under := range paneWays {
		r.app.open("s1")
		under.open(r.app)
		r.app.panes.showPage(pageModels)
		r.wantPane("the Models page over "+under.name, paneSettings)
		r.tt.Key(0, ui.KeyEscape)
		r.wantPane("Escape on the Models page over "+under.name, paneBody)
	}
}

// With no conversation to inspect, the way to an inspection does nothing: what
// shows stays.
func TestContextOfNoConversationClosesNothing(t *testing.T) {
	r := spaceSide(t)
	for _, from := range paneWays {
		if from.to == paneInspection || from.name == "a conversation" {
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
		to           paneKind
		open         func(a *App)
	}{
		{"Settings", rulesAsk, paneSettings, func(a *App) { a.openSettings(pageRules) }},
		{"Context", "New conversation", paneInspection, func(a *App) { a.panes.showContext("") }},
		{"a Workspace", "New conversation", paneWorkspace, func(a *App) { a.spaces.openNew() }},
		{"Search", "New conversation", paneSearch, (*App).OpenSearch},
	} {
		for name, start := range ways {
			t.Run(cover.name+" by "+name, func(t *testing.T) {
				r, bar := barRig(t)
				path := filepath.Join(t.TempDir(), "window.json")
				r.app.prefs.path, r.app.cfg.Now = path, func() time.Time { return fixedNow }
				r.app.prefs.change(func(p *Prefs) { *p = tracking() })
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
		before := r.app.spaces.open("taxes")
		before.naming.Set(true)
		before.confirm.Set(true)
		again()
		r.wantPane(name, paneWorkspace)
		if e := r.app.panes.now.Peek().space; e.naming.Peek() || e.confirm.Peek() {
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
