package window

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// pathRig is a conversation in the folder /work/app whose Run read a file by
// a relative path, viewed a picture, edited a file its result names in full,
// and ran a command, with its tool lines unfolded and every file the window
// opened or revealed kept.
type pathRig struct {
	*rig

	cv               *conversation
	opened, revealed []string
}

// newPathRig opens the conversation of pathRig.
func newPathRig(t *testing.T) *pathRig {
	t.Helper()
	list := []contract.SessionInfo{{ID: "s1", Title: "Paths", Workspace: "/work/app", UpdatedAt: fixedNow}}
	r := &pathRig{rig: newRigListing(t, list)}
	r.app.opener.open = func(p string) { r.opened = append(r.opened, p) }
	r.app.opener.reveal = func(p string) { r.revealed = append(r.revealed, p) }
	r.app.open("s1")
	for _, e := range pathEvents(t) {
		r.daemon.events <- e
	}
	r.cv = r.app.convs.byID["s1"]
	r.until("the reply shows", func() bool { return !r.cv.live.Peek().Run().Running && r.shows("Done.") })
	if err := r.tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(snapSettle)
	return r
}

// pathEvents are the Events of the Run of pathRig.
func pathEvents(t *testing.T) []core.Event {
	t.Helper()
	ctx := context.Background()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(
			call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "notes.md"}),
			call(t, "c2", contract.ToolView, map[string]string{"path": "/work/app/shot.png"}),
			call(t, "c3", contract.ToolEdit, contract.EditArgs{Path: "src/main.go"}),
			call(t, "c4", contract.ToolBash, contract.BashArgs{Command: "ls"})),
		testkit.Text("Done."))
	tools := []models.Tool{
		testkit.NewFakeTool(contract.ToolRead, "the notes"),
		testkit.NewFakeTool(contract.ToolView, "a picture"),
		fact(contract.ToolEdit, "edited", map[string]string{contract.MetaPath: "/elsewhere/src/main.go"}),
		testkit.NewFakeTool(contract.ToolBash, "notes.md"),
	}
	session, err := core.NewSession(ctx, core.WithModel(model), core.WithTools(tools...))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(session)
	if _, err := session.Prompt(ctx, models.UserMessage("Look around.")); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	return recorder.Events()
}

// itemOf is the ID of the item of the tool call id.
func (r *pathRig) itemOf(id models.ToolCallID) string {
	r.t.Helper()
	for _, it := range r.cv.live.Peek().Items() {
		if it.Tool != nil && it.Tool.CallID == id {
			return it.ID
		}
	}
	r.t.Fatalf("no item has the call %s", id)
	return ""
}

// boundsOf is the box of the element that shows text.
func (r *pathRig) boundsOf(text string) ui.Rect {
	r.t.Helper()
	b, ok := r.tt.Find(text)
	if !ok {
		r.t.Fatalf("nothing shows %q; the window shows %q", text, r.tt.Texts())
	}
	return b
}

// clickAt clicks p and lets what it set off settle.
func (r *pathRig) clickAt(p ui.Point) {
	r.tt.ClickAt(p)
	settle(r.tt)
}

// A click on the path of a tool line opens a picture in its app and any other
// file on the page of the files, against the conversation's folder or as the result
// names it, and leaves the line folded.
func TestAClickOnAToolPathOpensTheFile(t *testing.T) {
	cases := []struct {
		path, call string
		opened     []string
		viewed     string
	}{
		{"notes.md", "c1", nil, "/work/app/notes.md"},
		{"/work/app/shot.png", "c2", []string{"/work/app/shot.png"}, ""},
		{"src/main.go", "c3", nil, "/elsewhere/src/main.go"},
	}
	for _, c := range cases {
		t.Run(c.call, func(t *testing.T) {
			r := newPathRig(t)
			b := r.boundsOf(c.path)
			r.clickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			if viewed := r.app.panes.now.Peek().target.item; !slices.Equal(r.opened, c.opened) || viewed != c.viewed || len(r.revealed) > 0 {
				t.Errorf("the click opened %q, showed %q and revealed %q, want %q and %q", r.opened, viewed, r.revealed, c.opened, c.viewed)
			}
			if r.cv.open.Has(r.itemOf(models.ToolCallID(c.call))) {
				t.Error("the click on the path unfolded the line")
			}
		})
	}
}

// A click on the rest of a tool line folds it and opens no file.
func TestAClickBesideAToolPathFoldsTheLine(t *testing.T) {
	r := newPathRig(t)
	item := r.itemOf("c1")
	path := r.boundsOf("notes.md")
	beside := []ui.Point{
		{X: path.X - 2*gapLoose, Y: path.Y + path.H/2},
		{X: path.X + path.W + 4*gapLoose, Y: path.Y + path.H/2},
	}
	for i, p := range beside {
		r.clickAt(p)
		if got := r.cv.open.Has(item); got != (i%2 == 0) {
			t.Errorf("click %d left the line unfolded: %v", i, got)
		}
	}
	if len(r.opened)+len(r.revealed) != 0 {
		t.Errorf("a click beside the path opened %q and revealed %q", r.opened, r.revealed)
	}
}

// The menu of a tool line that names a file opens it as a click on its path
// does, and that of a command offers no file.
func TestTheMenuOfAToolLineOpensItsFile(t *testing.T) {
	r := newPathRig(t)
	rightClicked(t, r.tt, "notes.md")
	if slices.Contains(r.tt.Texts(), "Open") || !r.shows("Reveal in Finder") || !r.shows("Copy output") {
		t.Fatalf("the menu of a read shows %q", r.tt.Texts())
	}
	r.pick("Reveal in Finder")
	if !slices.Equal(r.revealed, []string{"/work/app/notes.md"}) || r.cv.open.Has(r.itemOf("c1")) {
		t.Errorf("Reveal in Finder revealed %q", r.revealed)
	}

	r.tt.Key(0, ui.KeyEscape)
	rightClicked(t, r.tt, "/work/app/shot.png")
	if r.shows("Reveal in Finder") {
		t.Fatalf("the menu of a picture shows %q", r.tt.Texts())
	}
	r.pick("Open")
	if !slices.Equal(r.opened, []string{"/work/app/shot.png"}) {
		t.Errorf("Open opened %q", r.opened)
	}

	// Open has the letter O, the word's own.
	r.opened = nil
	rightClicked(t, r.tt, "/work/app/shot.png")
	r.tt.Key(0, ui.KeyO)
	if !slices.Equal(r.opened, []string{"/work/app/shot.png"}) {
		t.Errorf("O opened %q, want the picture", r.opened)
	}

	r.tt.Key(0, ui.KeyEscape)
	rightClicked(t, r.tt, "ls")
	if r.shows("Reveal in Finder") || slices.Contains(r.tt.Texts(), "Open") {
		t.Errorf("the menu of a command offers a file: %q", r.tt.Texts())
	}
}
