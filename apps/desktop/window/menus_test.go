package window

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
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
	cv := r.app.convs.byID["s1"]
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
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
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

// A conversation is exported under its own title, whatever stands in its place.
func TestAnExportIsNamedForItsConversation(t *testing.T) {
	r := newRigListing(t, sampleList)
	names := make(chan string, 1)
	r.app.cfg.SaveFile = func(name string, _ []byte) { names <- name }
	cv := r.sampled()
	r.app.OpenSearch()
	settle(r.tt)
	r.app.export(cv)
	if got := <-names; got != "A task.md" {
		t.Errorf("it is exported as %q", got)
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
	if !r.app.rename.on(renameTarget{id: "s1", inHeader: true}) {
		t.Error("the header shows no field")
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	open("Open Context")
	if r.app.panes.shown() != paneInspection {
		t.Error("the Context view does not show")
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
		t.Error("a running conversation was deleted")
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
	r.choose(sampleCommand, "Copy command")
	if got := r.tt.Clipboard(); !strings.HasPrefix(got, "cd apps/desktop && go test -race") {
		t.Errorf("Copy command gave %q", got)
	}
	r.choose(sampleCommand, "Copy output")
	if got := r.tt.Clipboard(); !strings.HasPrefix(got, "ok  \tgotato/apps/desktop/window") {
		t.Errorf("Copy output gave %q", got)
	}
	r.choose(sampleReplyText, "Quote in the composer")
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

func TestHeaderForkAndSessionID(t *testing.T) {
	r := sampledRig(t)
	r.app.draft.write("still writing")
	r.pick("More")
	r.tt.Key(0, ui.KeyI)
	settle(r.tt)
	if r.tt.Clipboard() != "s1" || menuOpen(r.tt) {
		t.Fatalf("copy ID left %q on the clipboard, menu open %v", r.tt.Clipboard(), menuOpen(r.tt))
	}
	r.pick("More")
	r.tt.Key(0, ui.KeyF)
	r.until("the whole conversation forks", func() bool { return r.app.convs.selected.Peek() == "s1-fork" })
	r.daemon.mu.Lock()
	defer r.daemon.mu.Unlock()
	if len(r.daemon.forks) != 1 || r.daemon.forks[0].Before != "" || r.app.draft.Peek() != "still writing" {
		t.Fatalf("fork requests %+v, draft %q", r.daemon.forks, r.app.draft.Peek())
	}
}

func TestHeaderWhileRunningStillCopiesID(t *testing.T) {
	r := newRig(t)
	r.running()
	r.pick("More")
	r.tt.Key(0, ui.KeyF)
	if !menuOpen(r.tt) || r.app.forking {
		t.Fatal("Fork was enabled while running")
	}
	r.pick("Copy Session ID")
	if r.tt.Clipboard() != "s1" {
		t.Fatalf("clipboard = %q", r.tt.Clipboard())
	}
}

func TestHeaderMenuWhenListSeesRunFirst(t *testing.T) {
	r := sampledRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Running: true}})
	r.pick("More")
	for _, key := range []ui.Key{ui.KeyF, ui.KeyC, ui.KeyD} {
		r.tt.Key(0, key)
		if !menuOpen(r.tt) {
			t.Fatalf("%v activated while the list showed a Run", key)
		}
	}
}

func TestHeaderMenuFollowsRunWhileOpen(t *testing.T) {
	r := sampledRig(t)
	r.pick("More")
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Running: true}})
	settle(r.tt)
	for _, action := range []string{"Fork", "Compact now", "Delete"} {
		if item, ok := r.tt.AccessNamed(action); !ok || !item.Disabled {
			t.Fatalf("%s stayed available after the Run started", action)
		}
	}
	fork, _ := r.tt.AccessNamed("Fork")
	r.tt.ClickAt(fork.Bounds.Center())
	r.tt.Frame()
	if !menuOpen(r.tt) || r.app.forking {
		t.Fatal("Fork still ran by click")
	}
	r.tt.Key(0, ui.KeyF)
	if !menuOpen(r.tt) || r.app.forking {
		t.Fatal("Fork still ran by letter")
	}
	r.app.convs.sessions.hear(sampleList)
	settle(r.tt)
	if item, ok := r.tt.AccessNamed("Fork"); !ok || item.Disabled {
		t.Fatal("Fork did not become available again")
	}
}

func TestToolMenuFoldsAndCopiesInput(t *testing.T) {
	r := sampledRig(t)
	r.pick("Worked")
	settle(r.tt)
	var tool *timeline.Item
	for _, it := range r.app.convs.current().state().Items() {
		if it.Tool != nil && fullCommand(it.Tool) == sampleCommand {
			tool = it
			break
		}
	}
	if tool == nil || len(tool.Tool.Args) == 0 {
		t.Fatal("sample command missing")
	}
	r.choose(sampleCommand, "Copy input")
	if got := r.tt.Clipboard(); got != string(tool.Tool.Args) {
		t.Fatalf("input = %q, want %s", got, tool.Tool.Args)
	}
	r.choose(sampleCommand, "Expand")
	settle(r.tt)
	if !r.app.convs.current().open.Has(tool.ID) {
		t.Fatal("request to expand did not open the command")
	}
	r.choose(sampleCommand, "Collapse")
	settle(r.tt)
	if r.app.convs.current().open.Has(tool.ID) {
		t.Fatal("request to collapse left the command open")
	}
}

func TestProgressMenuCopiesChecklist(t *testing.T) {
	r := sampledRig(t)
	r.choose("Progress card", "Copy checklist")
	const want = "- [x] Read chat.go\n- [x] Move the state to session.go\n- [ ] Run the window tests (in progress)"
	if got := r.tt.Clipboard(); got != want {
		t.Errorf("checklist = %q, want %q", got, want)
	}
}

const sampleReplyText = "The window now only draws. Session state moved to session.go, and chat.go went from 310 lines to 192."

func TestReplyMenuOpensUsage(t *testing.T) {
	r := newRig(t)
	r.tt.Resize(1100, 480)
	r.openPriced()
	r.choose(sampleReplyText, "Open usage")
	settle(r.tt)
	for _, label := range []string{"Usage", "Total"} {
		if box, ok := r.tt.Find(label); !ok || box.Y < 0 || box.Y+box.H > 480 {
			t.Fatalf("%s outside the window at %+v, found %v", label, box, ok)
		}
	}
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	r.app.ToggleContext()
	settle(r.tt)
	if box, ok := r.tt.Find("Copy report as JSON"); !ok || box.Y < 0 || box.Y+box.H > 480 {
		t.Fatalf("opening Context again skipped the top at %+v, found %v", box, ok)
	}
}

func (r *rig) openMergedRecap() *timeline.Item {
	r.t.Helper()
	for _, it := range r.openCompacted().live.Peek().Items() {
		if it.Compaction != nil && len(it.Compaction.Merged) > 0 {
			return it
		}
	}
	r.t.Fatal("sample is missing its merged recap")
	return nil
}

func TestCompactionMenuCopiesAndRevealsMerge(t *testing.T) {
	r := newRig(t)
	r.tt.Resize(1100, 480)
	merge := r.openMergedRecap()
	cp := merge.Compaction
	text := compactionText(cp)
	r.choose(text, "Copy recap")
	if r.tt.Clipboard() != sampleMergedRecap || r.app.convs.current().open.Has(merge.ID) {
		t.Fatalf("expected to copy the folded recap, got %q", r.tt.Clipboard())
	}
	r.choose(text, "Open in Context")
	settle(r.tt)
	counts := fmt.Sprintf("%s before, %s after", thousands(cp.TokensBefore), thousands(cp.TokensAfter))
	if box, ok := r.tt.Find(counts); !ok || box.Y < 0 || box.Y+box.H > 480 {
		t.Fatalf("merge outside the window at %+v, found %v", box, ok)
	}
}

func TestProgressMarkdownIncludesHiddenSteps(t *testing.T) {
	steps := make([]contract.Step, stepsShown+1)
	for i := range steps {
		steps[i] = contract.Step{Label: "Read", State: contract.StepPending}
	}
	steps[stepsShown] = contract.Step{Label: "Build\r\nthe app", State: contract.StepBlocked}
	if got := progressMarkdown(steps); got != strings.Repeat("- [ ] Read\n", stepsShown)+"- [ ] Build the app (blocked)" {
		t.Errorf("checklist = %q", got)
	}
}

func TestCompactionMenuOnlyLinksToAnExistingRow(t *testing.T) {
	k := newTalk(t)
	k.exchange("First", "One")
	kept := k.number
	k.exchange("Second", "Two")
	cp := &core.Compaction{TokensBefore: 150, TokensAfter: 80}
	k.feed(core.CompactionEnded{Header: k.head(), Compaction: cp})
	k.rest()
	text := compactionText(cp)
	rightClicked(t, k.tt, text)
	if got := menuLabels(k.tt); len(got) != 1 || got[0] != "Open in Context" {
		t.Fatalf("compaction without a recap offered %q", got)
	}
	k.tt.Key(0, ui.KeyEscape)
	k.goesBack(kept)
	k.exchange("Second anew", "Two anew")
	k.click("Previous version")
	rightClicked(t, k.tt, text)
	if menuOpen(k.tt) {
		t.Fatalf("a compaction outside the current history offered %q", menuLabels(k.tt))
	}
}
