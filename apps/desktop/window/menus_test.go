package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// sampleList is the list of the rig a sample conversation opens on.
var sampleList = []contract.SessionInfo{{ID: "s1", Title: "A task"}}

// sampled opens the sample conversation "s1" on the rig, with its Run over.
// The rig lists sampleList.
func (r *rig) sampled() *conversation {
	r.t.Helper()
	r.app.open("s1")
	for _, e := range sampleEvents(r.t) {
		r.daemon.events <- e
	}
	cv := r.app.convs["s1"]
	r.until("the reply shows", func() bool { return !cv.live.Peek().Run().Running && r.shows("The window now only draws") })
	return cv
}

// choose right-clicks the text at and chooses the item of its menu.
func (r *rig) choose(at, item string) {
	r.t.Helper()
	if err := r.tt.RightClick(at); err != nil {
		r.t.Fatal(err)
	}
	r.pick(item)
}

// pick chooses the item of the menu that shows. The window draws its menus
// itself, so an item is found as any text of the window is.
func (r *rig) pick(item string) {
	r.t.Helper()
	if err := r.tt.Click(item); err != nil {
		r.t.Fatalf("the window shows %q: %v", r.tt.Texts(), err)
	}
	r.tt.Frame()
}

// The row's Rename turns its title into a field: Enter keeps the title at
// the Daemon and in the list, and Escape leaves it as it was.
func TestTheRowMenuRenamesAConversation(t *testing.T) {
	r := newRig(t)
	r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.tt.Frame()
	r.choose("A task", "Rename")
	if r.app.rename.target.Peek().id != "s1" {
		t.Fatalf("no field shows: %q", r.tt.Texts())
	}
	r.tt.Key(ui.Cmd, ui.KeyA)
	r.tt.Type("Login bug")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	r.until("the title reaches the Daemon", func() bool { return r.daemon.count(func() int { return len(r.daemon.renamed) }) == 1 })
	if got := r.daemon.renamed[0]; got != "s1: Login bug" {
		t.Errorf("the Daemon was told %q", got)
	}
	if !r.shows("Login bug") || r.app.rename.target.Peek().id != "" {
		t.Errorf("the row shows %q", r.tt.Texts())
	}
	r.choose("Login bug", "Rename")
	r.tt.Type("Something else")
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.app.rename.target.Peek().id != "" || !r.shows("Login bug") || len(r.daemon.renamed) != 1 {
		t.Errorf("Escape kept a title: %q, %q", r.tt.Texts(), r.daemon.renamed)
	}
}

// The header's menu copies the conversation as Markdown, exports it through
// the save dialog, opens the Context, compacts and renames.
func TestTheHeaderMenu(t *testing.T) {
	r := newRigListing(t, sampleList)
	var saved []string
	r.app.cfg.SaveFile = func(name string, data []byte) { r.posts <- func() { saved = append(saved, name, string(data)) } }
	cv := r.sampled()
	open := func(item string) {
		t.Helper()
		if err := r.tt.Click("More"); err != nil {
			t.Fatal(err)
		}
		r.tt.Frame()
		r.pick(item)
	}
	open("Copy as Markdown")
	if got, want := r.tt.Clipboard(), conversationMarkdown(cv.live.Peek().Items()); got != want || !strings.HasPrefix(got, "> Split") {
		t.Errorf("the clipboard holds %q", got)
	}
	open("Export as Markdown…")
	r.until("the save dialog is asked", func() bool { return len(saved) == 2 })
	if saved[0] != "A task.md" || !strings.HasPrefix(saved[1], "> Split") {
		t.Errorf("the save dialog was given %q", saved[0])
	}
	open("Compact now")
	r.until("the compaction reaches the Daemon", func() bool { return r.daemon.count(func() int { return r.daemon.compacts }) == 1 })
	open("Rename")
	if !r.app.renaming("s1", true) {
		t.Errorf("the header shows no field")
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	open("Open Context")
	if !r.app.showsContext() {
		t.Errorf("the Context view does not show")
	}
}

// With no save dialog, the header's menu has no Export, and while a Run
// goes Compact now and Delete cannot be chosen.
func TestTheHeaderMenuWhileARunGoes(t *testing.T) {
	r := newRig(t)
	r.running()
	if err := r.tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if menu := strings.Join(r.tt.Texts(), "|"); strings.Contains(menu, "Export") || !strings.Contains(menu, "Delete") {
		t.Errorf("the window shows %q", menu)
	}
	if err := r.tt.Click("Delete"); err == nil {
		r.tt.Frame()
	}
	r.tt.Advance(snapSettle)
	if n := r.daemon.count(func() int { return r.daemon.deleted }); n != 0 {
		t.Errorf("a running conversation was deleted")
	}
}

// The menus of the stream copy the person's message, the command of a
// tool call, and quote a reply in the composer.
func TestTheStreamMenus(t *testing.T) {
	r := newRigListing(t, sampleList)
	r.sampled()
	r.choose("Split chat.go so the window only draws. Keep the tests green.", "Copy")
	if got := r.tt.Clipboard(); got != "Split chat.go so the window only draws. Keep the tests green." {
		t.Errorf("Copy of the message gave %q", got)
	}
	if err := r.tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(snapSettle)
	r.choose(sampleCommand, "Copy the command")
	if got := r.tt.Clipboard(); !strings.HasPrefix(got, "cd apps/desktop && go test -race") {
		t.Errorf("Copy the command gave %q", got)
	}
	r.choose(sampleCommand, "Copy the output")
	if got := r.tt.Clipboard(); !strings.HasPrefix(got, "ok  \tgotato/apps/desktop/window") {
		t.Errorf("Copy the output gave %q", got)
	}
	r.choose("The window now only draws. Session state moved to session.go, and chat.go went from 310 lines to 192.", "Quote in the composer")
	if !strings.HasPrefix(r.app.draft.Peek(), "> The window now only draws.") {
		t.Errorf("the draft is %q", r.app.draft.Peek())
	}
}

// A result too long to keep whole shows the part kept, and says how much
// the whole was.
func TestASpilledResultSaysHowMuchItWas(t *testing.T) {
	it := &timeline.Item{Kind: timeline.ItemTool, Text: "line 1\nline 2\n[Result cut: 48 KiB, 2 pages. Read it page by page]",
		Tool: &timeline.ToolCall{ToolID: contract.ToolBash, State: timeline.ToolOK, Spilled: true}}
	if got := toolOutput(it); got != "line 1\nline 2" {
		t.Errorf("the block shows %q", got)
	}
	if _, size := spillCut(it.Text); size != "48 KiB" {
		t.Errorf("the size is %q", size)
	}
}
