package window

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// held has the fake Daemon hold each change of a Workspace, and gives what
// lets them go.
func (f *fakeSpaces) held() (let func()) {
	gate := make(chan struct{})
	f.set(func(f *fakeSpaces) { f.gate = gate })
	return func() { close(gate) }
}

// goesElsewhere are the ways the person leaves the view of the Workspace
// "taxes", and the pane each leaves them on.
var goesElsewhere = map[string]struct {
	leave func(a *App)
	stand paneKind
}{
	"to the conversation":  {func(a *App) { a.panes.close() }, paneBody},
	"to another Workspace": {func(a *App) { a.spaces.open("boat") }, paneWorkspace},
	"to Settings":          {func(a *App) { a.ToggleSettings() }, paneSettings},
}

// A Workspace whose view was left before it was made is listed, and the person
// stays where they went.
func TestAWorkspaceMadeLateMovesNobody(t *testing.T) {
	for where, c := range goesElsewhere {
		t.Run(where, func(t *testing.T) {
			r := pickRig(t)
			let := r.daemon.spaces.held()
			r.app.spaces.openNew()
			settle(r.tt)
			r.tt.Type("Passport")
			r.tt.Key(0, ui.KeyEnter)
			c.leave(r.app)
			r.tt.Frame()
			let()
			r.until("the Workspace is listed", func() bool { _, ok := r.app.spaces.byID("passport"); return ok })
			r.wantPane("after the Workspace was made", c.stand)
			if c.stand == paneWorkspace && !r.shows("Boat") {
				t.Errorf("the view shows %q", r.tt.Texts())
			}
		})
	}
}

// A deleted Workspace closes its own view and no other.
func TestADeleteLeavesTheViewOpenedMeanwhile(t *testing.T) {
	r := spaceView(t, "taxes")
	let := r.daemon.spaces.held()
	r.press("Delete Workspace")
	r.press("Delete")
	r.app.spaces.open("boat")
	settle(r.tt)
	let()
	r.until("the Workspace is gone", func() bool { _, ok := r.app.spaces.byID("taxes"); return !ok })
	r.wantPane("after the delete", paneWorkspace)
	if !r.shows("Boat") {
		t.Errorf("the view shows %q", r.tt.Texts())
	}
}

// A refusal that comes once the view it was asked in is gone is said over the
// composer with what was refused, and in no view opened meanwhile, be it of
// the same Workspace.
func TestALateRefusalIsSaidOverTheComposer(t *testing.T) {
	for what, c := range map[string]struct {
		press []string
		want  string
	}{
		"a delete": {[]string{"Delete Workspace", "Delete"}, "The Workspace could not be deleted: the Workspace is in use."},
		"a folder": {[]string{"Add folder"}, "The folders could not be changed: the Workspace is in use."},
	} {
		t.Run(what, func(t *testing.T) {
			r := spaceView(t, "taxes")
			r.daemon.spaces.set(func(f *fakeSpaces) { f.refuse = "the Workspace is in use" })
			let := r.daemon.spaces.held()
			for _, label := range c.press {
				r.press(label)
			}
			if what == "a folder" {
				r.until("the change goes", func() bool { return len(r.daemon.spaces.sent()) == 1 })
			}
			r.app.spaces.open("taxes")
			settle(r.tt)
			let()
			r.until("the refusal is said", func() bool { return r.app.problem.Peek() != "" || r.shows("The Workspace is in use.") })
			if r.shows("The Workspace is in use.") {
				t.Error("a view that asked for nothing shows the refusal")
			}
			r.app.panes.close()
			settle(r.tt)
			if !r.shows(c.want) {
				t.Errorf("the conversation shows %q, want %q", r.tt.Texts(), c.want)
			}
		})
	}
}

// A switch of a rule that is refused after its page closed says so over the
// composer, and not in the view of a Workspace, which shows rules too.
func TestALateRefusalOfARuleIsSaidOverTheComposer(t *testing.T) {
	r := rulesRig(t, keptSample())
	r.daemon.rules.refuse = "the file is read-only"
	r.daemon.rules.gate = make(chan struct{})
	r.turn("Ask before every git push.")
	r.app.spaces.open("taxes")
	settle(r.tt)
	close(r.daemon.rules.gate)
	const said = "The change could not be saved: the file is read-only."
	r.until("the refusal is heard", func() bool { return r.app.problem.Peek() != "" || r.shows(said) })
	if r.shows(said) {
		t.Error("the view of the Workspace shows the refusal")
	}
	r.app.panes.close()
	settle(r.tt)
	if !r.shows(said) {
		t.Errorf("the conversation shows %q", r.tt.Texts())
	}
}

// A fork made after the person went elsewhere is listed, and moves them
// nowhere.
func TestAForkMadeLateMovesNobody(t *testing.T) {
	for where, leave := range map[string]func(r *rig){
		"another conversation": func(r *rig) { r.app.open("s2") },
		"a new conversation":   func(r *rig) { r.app.startNew() },
		"Settings":             func(r *rig) { r.app.ToggleSettings() },
	} {
		t.Run(where, func(t *testing.T) {
			r := listedRig(t, false)
			r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}, {ID: "s2", Title: "Another"}})
			r.app.open("s1")
			r.daemon.forkGate = make(chan struct{})
			r.app.forkWhole("s1")
			leave(r)
			r.tt.Frame()
			selected, shown := r.app.convs.selected.Peek(), r.app.panes.shown()
			close(r.daemon.forkGate)
			r.until("the fork is listed", func() bool { return !r.app.forking })
			if got := r.app.convs.selected.Peek(); got != selected {
				t.Errorf("the window moved from %q to %q", selected, got)
			}
			r.wantPane("after the fork", shown)
			if _, ok := r.app.convs.session("s1-fork"); !ok {
				t.Error("the fork is not listed")
			}
		})
	}
}
