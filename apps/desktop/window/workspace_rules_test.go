package window

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// typeRules replaces the text of the rules with text, as a person does who
// clicks in the field, selects it all and types.
func (r *rig) typeRules(text string) {
	r.t.Helper()
	b := r.rulesArea().Bounds
	r.tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	r.tt.Key(ui.Cmd, ui.KeyA)
	r.tt.Type(text)
}

// wantRules fails the test when the rules field holds another text.
func (r *rig) wantRules(what, want string) {
	r.t.Helper()
	if got := r.rulesArea().Value; got != want {
		r.t.Errorf("%s: the rules field holds %q, want %q", what, got, want)
	}
}

// wantSent waits until the fake Daemon was sent n changes.
func (r *rig) wantSent(n int) []spaceChange {
	r.t.Helper()
	r.pump("the change goes", func() bool { return len(r.daemon.spaces.sent()) >= n })
	got := r.daemon.spaces.sent()
	if len(got) != n {
		r.t.Fatalf("the Daemon was sent %d changes, want %d: %+v", len(got), n, got)
	}
	return got
}

// The rules show the text of the file, and are saved 800 ms after the last
// key, starting from the text the file held.
func TestRulesAreSavedAfterAPause(t *testing.T) {
	r := spaceView(t, "taxes")
	r.wantRules("opened", taxesSpace().Rules)
	r.typeRules("Be brief.")
	r.tt.Advance(rulesPause - 100*time.Millisecond)
	if got := r.daemon.spaces.sent(); len(got) != 0 {
		t.Fatalf("a change went before the pause ended: %+v", got)
	}
	r.tt.Type(" Ask first.")
	r.tt.Advance(rulesPause - 100*time.Millisecond)
	if got := r.daemon.spaces.sent(); len(got) != 0 {
		t.Fatalf("a key did not restart the pause: %+v", got)
	}
	r.tt.Advance(200 * time.Millisecond)
	got := r.wantSent(1)
	want := &struct{ from, text string }{taxesSpace().Rules, "Be brief. Ask first."}
	if c := got[0].change.Rules; c == nil || c.From != want.from || c.Text != want.text || got[0].change.Name != nil || got[0].change.AddFolder != "" || got[0].change.RemoveFolder != "" {
		t.Errorf("the change is %+v, want rules from %q to %q", got[0].change, want.from, want.text)
	}
	if r.daemon.spaces.taxRules() != want.text {
		t.Errorf("the file holds %q", r.daemon.spaces.taxRules())
	}
}

// Leaving the field saves at once, and so does closing the view.
func TestRulesAreSavedAsTheFieldIsLeftAndTheViewCloses(t *testing.T) {
	r := spaceView(t, "taxes")
	r.typeRules("Be brief.")
	if err := r.tt.Focus("Delete Workspace"); err != nil {
		t.Fatal(err)
	}
	got := r.wantSent(1)
	if c := got[0].change.Rules; c == nil || c.Text != "Be brief." {
		t.Fatalf("leaving the field sent %+v", got[0].change)
	}
	r.until("the file is saved", func() bool { return r.daemon.spaces.taxRules() == "Be brief." })
	r.typeRules("Be brief and kind.")
	r.tt.Key(0, ui.KeyEscape)
	got = r.wantSent(2)
	if c := got[1].change.Rules; c == nil || c.From != "Be brief." || c.Text != "Be brief and kind." {
		t.Fatalf("closing the view sent %+v", got[1].change)
	}
	if r.app.panes.shown() == paneWorkspace {
		t.Error("the view stayed open")
	}
}

// One save goes at a time: text typed while a save is on its way goes in the
// next one, which starts from the text the first one saved.
func TestTwoSavesInARowStartFromTheLastSavedText(t *testing.T) {
	r := spaceView(t, "taxes")
	gate := make(chan struct{})
	r.daemon.spaces.set(func(f *fakeSpaces) { f.gate = gate })
	r.typeRules("One.")
	r.tt.Advance(rulesPause)
	r.wantSent(1)
	r.tt.Type(" Two.")
	r.tt.Advance(rulesPause)
	r.tt.Advance(rulesPause)
	if got := r.daemon.spaces.sent(); len(got) != 1 {
		t.Fatalf("a second save went while the first was on its way: %+v", got)
	}
	close(gate)
	got := r.wantSent(2)
	first, second := got[0].change.Rules, got[1].change.Rules
	if first.From != taxesSpace().Rules || first.Text != "One." || second.From != "One." || second.Text != "One. Two." {
		t.Errorf("the saves are %+v and %+v", first, second)
	}
	r.until("the file is saved", func() bool { return r.daemon.spaces.taxRules() == "One. Two." })
	r.wantRules("after both", "One. Two.")
}

// A change of the file the field did not start from is a conflict: nothing
// is overwritten, the text stays, and the person says which text stands.
func TestAConflictOverwritesNothingUntilTheAnswer(t *testing.T) {
	r := spaceView(t, "taxes")
	r.daemon.spaces.setTaxRules("The Agent wrote this.")
	r.typeRules("Mine.")
	r.tt.Advance(rulesPause)
	r.wantSent(1)
	r.until("the conflict shows", func() bool { return r.shows("The rules were changed meanwhile.") })
	for _, want := range []string{"Use the new text", "Keep mine"} {
		if !r.shows(want) {
			t.Errorf("the conflict shows %q, want %q", r.tt.Texts(), want)
		}
	}
	r.wantRules("with the conflict", "Mine.")
	if r.daemon.spaces.taxRules() != "The Agent wrote this." {
		t.Fatalf("the file holds %q", r.daemon.spaces.taxRules())
	}
	r.tt.Type(" More.")
	r.tt.Advance(2 * rulesPause)
	r.wantSent(1)

	if err := r.tt.Click("Keep mine"); err != nil {
		t.Fatal(err)
	}
	got := r.wantSent(2)
	if c := got[1].change.Rules; c.From != "The Agent wrote this." || c.Text != "Mine. More." {
		t.Errorf("Keep mine sent %+v", c)
	}
	r.until("the conflict ends", func() bool { return !r.shows("The rules were changed meanwhile.") })
	if r.daemon.spaces.taxRules() != "Mine. More." {
		t.Errorf("the file holds %q", r.daemon.spaces.taxRules())
	}
	r.wantRules("after Keep mine", "Mine. More.")
}

// Use the new text drops the person's text for the file's, and sends nothing.
func TestUseTheNewTextTakesTheFilesText(t *testing.T) {
	r := spaceView(t, "taxes")
	r.daemon.spaces.setTaxRules("The Agent wrote this.")
	r.typeRules("Mine.")
	r.tt.Advance(rulesPause)
	r.wantSent(1)
	r.until("the conflict shows", func() bool { return r.shows("The rules were changed meanwhile.") })
	if err := r.tt.Click("Use the new text"); err != nil {
		t.Fatal(err)
	}
	r.until("the field follows the file", func() bool { return r.rulesArea().Value == "The Agent wrote this." })
	r.until("the conflict ends", func() bool { return !r.shows("The rules were changed meanwhile.") })
	r.tt.Advance(2 * rulesPause)
	r.wantSent(1)
}

// What the person typed is never lost while the window lives: leaving the view
// in the middle of a conflict keeps the text and the conflict, and the view
// shows both as it opens again.
func TestALeftConflictKeepsTheTypedText(t *testing.T) {
	r := spaceView(t, "taxes")
	r.daemon.spaces.setTaxRules("The Agent wrote this.")
	r.typeRules("Mine.")
	r.tt.Key(0, ui.KeyEscape)
	r.wantSent(1)
	r.pump("the conflict is known", func() bool { return r.app.spaces.rules["taxes"].conflict.Peek() })
	r.app.spaces.open("taxes")
	r.until("the view shows", func() bool { return r.shows("Rules") })
	r.wantRules("reopened", "Mine.")
	if !r.shows("The rules were changed meanwhile.") {
		t.Errorf("the conflict does not show: %q", r.tt.Texts())
	}
	// A list read again does not take the text either.
	reads := r.daemon.spaces.readCount()
	r.app.spaces.list.reload()
	r.pump("the list is read", func() bool { return r.daemon.spaces.readCount() > reads })
	settle(r.tt)
	r.wantRules("after the list", "Mine.")
}

// The window closes while a save is under way and the person typed on. What
// they typed last is in the file, whichever save reaches it first, and the
// Agent's text of the meantime is not written over.
func TestClosingTheWindowKeepsTheRules(t *testing.T) {
	r := spaceView(t, "taxes")
	gate := make(chan struct{})
	r.daemon.spaces.set(func(f *fakeSpaces) { f.gate = gate })
	r.typeRules("Mine.")
	r.tt.Advance(rulesPause)
	r.wantSent(1)
	r.tt.Type(" More.")
	go func() {
		for len(r.daemon.spaces.sent()) < 2 {
			time.Sleep(time.Millisecond)
		}
		close(gate)
	}()
	r.app.Close()
	if got := r.daemon.spaces.taxRules(); got != "Mine. More." {
		t.Errorf("the file holds %q", got)
	}

	r = spaceView(t, "taxes")
	r.typeRules("Mine.")
	r.daemon.spaces.setTaxRules("The Agent wrote this.")
	r.app.Close()
	if got := r.daemon.spaces.taxRules(); got != "The Agent wrote this." {
		t.Errorf("closing wrote %q over the Agent's text", got)
	}
}

// The rules that a conflict kept out of the file as the window closed are in
// the field again when it opens, with the choice between the two texts.
func TestAConflictOutlivesTheWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	r := spaceView(t, "taxes")
	r.app.prefs.path = path
	r.typeRules("Mine.")
	r.daemon.spaces.setTaxRules("The Agent wrote this.")
	r.app.Close()

	r = spaceView(t, "taxes")
	r.app.panes.close()
	settle(r.tt)
	delete(r.app.spaces.rules, "taxes")
	r.app.prefs.path = path
	r.app.prefs.Set(loadPrefs(path))
	r.daemon.spaces.setTaxRules("The Agent wrote this.")
	r.app.spaces.list.reload()
	r.pump("the list is read", func() bool {
		w, _ := r.app.spaces.byID("taxes")
		return w.Rules == "The Agent wrote this."
	})
	r.app.spaces.open("taxes")
	settle(r.tt)
	r.wantRules("reopened", "Mine.")
	r.tt.Advance(rulesPause)
	r.until("the conflict shows", func() bool { return r.shows("The rules were changed meanwhile.") })
	if err := r.tt.Click("Keep mine"); err != nil {
		t.Fatal(err)
	}
	r.until("the text is saved", func() bool { return r.daemon.spaces.taxRules() == "Mine." })
	r.pump("the window knows", func() bool { return !r.app.spaces.rules["taxes"].dirty() })
	r.app.Close()
	if left := loadPrefs(path).RulesLeft; len(left) != 0 {
		t.Errorf("the window still keeps %+v", left)
	}
}

// A change of the file by the Agent shows in the field when the person typed
// nothing that is not saved, and is left out of it when they did.
func TestTheAgentsChangeOfTheRules(t *testing.T) {
	r := spaceView(t, "taxes")
	r.daemon.spaces.setTaxRules("The Agent wrote this.")
	r.app.spaces.list.reload()
	r.until("the field takes it", func() bool { return r.rulesArea().Value == "The Agent wrote this." })

	r.typeRules("Typed, not saved.")
	r.daemon.spaces.setTaxRules("The Agent wrote that.")
	r.app.spaces.list.reload()
	reads := r.daemon.spaces.readCount()
	r.pump("the list is read", func() bool { return r.daemon.spaces.readCount() > reads })
	settle(r.tt)
	r.wantRules("with unsaved text", "Typed, not saved.")
	if got := r.daemon.spaces.sent(); len(got) != 0 {
		t.Errorf("a change went: %+v", got)
	}
}

// A save the Daemon refuses says why under the field and keeps the text.
func TestARefusedSaveKeepsTheText(t *testing.T) {
	r := spaceView(t, "taxes")
	r.daemon.spaces.set(func(f *fakeSpaces) { f.refuse = "the file cannot be written" })
	r.typeRules("Mine.")
	r.tt.Advance(rulesPause)
	r.until("the reason shows", func() bool { return r.shows("The rules were not saved: the file cannot be written") })
	r.wantRules("after the refusal", "Mine.")
	if r.shows("The rules were changed meanwhile.") {
		t.Error("a refusal shows as a conflict")
	}
	// The next key tries again, and the save that goes through clears the line.
	r.daemon.spaces.set(func(f *fakeSpaces) { f.refuse = "" })
	r.tt.Type(" Again.")
	r.tt.Advance(rulesPause)
	r.until("the line goes", func() bool { return !r.shows("The rules were not saved") })
	if r.daemon.spaces.taxRules() != "Mine. Again." {
		t.Errorf("the file holds %q", r.daemon.spaces.taxRules())
	}
}

// The rules field is at least 5 lines high, and grows with its text.
func TestTheRulesFieldGrowsWithItsText(t *testing.T) {
	r := spaceView(t, "boat")
	empty := r.rulesArea().Bounds.H
	line := float32(sizeUI * lineHeight)
	if empty < 5*line {
		t.Errorf("the empty field is %.0f high, want at least 5 lines of %.0f", empty, line)
	}
	text := ""
	for range 12 {
		text += "A line of the rules.\n"
	}
	r.typeRules(text)
	settle(r.tt)
	if grown := r.rulesArea().Bounds.H; grown < empty+5*line {
		t.Errorf("the field with 12 lines is %.0f high, the empty one %.0f", grown, empty)
	}
}

// The view lists the Workspace's own rules and then those of its folders under
// their names, and none of another place. A switch writes to the rule's own
// file, a refusal turns it back and is said, and a folder that goes takes its
// rules along.
func TestTheViewListsTheRulesOfTheWorkspaceAndItsFolders(t *testing.T) {
	const receipts, own, theirs = "/Users/sam/Receipts", "Give every amount in euros, with two decimals.", "Put each receipt in the folder of its month."
	r := spaceView(t, "taxes")
	if r.shows(own) {
		t.Fatal("a rule shows before there is one")
	}
	r.daemon.rules.mu.Lock()
	r.daemon.rules.kept = append(keptSample(), contract.AtomicRuleInfo{
		Slug: "months", Layer: contract.RuleScopeWorkspace, Body: theirs, Enabled: true,
		Source: receipts, Path: receipts + "/.gotato/rules/months.md",
	})
	r.daemon.rules.mu.Unlock()
	r.app.noticed(contract.Notice{Kind: contract.NoticeRules})
	r.until("the rules show", func() bool { return r.shows(theirs) })
	texts := r.tt.Texts()
	texts = texts[slices.Index(texts, "Rules"):]
	last := 0
	for _, want := range []string{own, "Receipts", theirs, "Skills"} {
		i := slices.Index(texts, want)
		if i <= last {
			t.Errorf("%q does not show after what is over it: %q", want, texts)
		}
		last = i
	}
	for _, other := range []string{"Ask before every git push.", "Write SQL in lower case.", "alpha"} {
		if r.shows(other) {
			t.Errorf("the view shows %q, which is of another place", other)
		}
	}

	r.turn(theirs)
	r.until("the change is sent", func() bool {
		return slices.Equal(r.daemon.rules.switched(), []string{"months workspace " + receipts + " false"}) && len(r.app.rules.waiting) == 0
	})
	r.daemon.rules.mu.Lock()
	r.daemon.rules.refuse = "the disk is full"
	r.daemon.rules.mu.Unlock()
	r.turn(own)
	r.until("the view says why", func() bool { return r.shows("The change could not be saved: the disk is full") })
	if !r.switchOf(own).Checked {
		t.Error("the switch stays off after a refusal")
	}
	r.clickBeside("~/Receipts", "Remove")
	r.until("the rules of the folder go", func() bool { return !r.shows(theirs) && r.shows(own) })
	r.app.panes.close()
	r.app.spaces.open("taxes")
	r.until("the view is there again", func() bool { return r.shows(own) })
	if r.shows("The change could not be saved: the disk is full") {
		t.Error("an old refusal shows in a view opened anew")
	}
}

// The rules of a folder that the Workspace binds by a link stand under the name
// the person gave, though the Daemon knows them by the real folder.
func TestTheViewListsTheRulesOfAFolderBoundByALink(t *testing.T) {
	const real, theirs = "/Volumes/Archive/2026", "Put each receipt in the folder of its month."
	r := spaceSide(t)
	r.daemon.spaces.set(func(f *fakeSpaces) { f.list[2].Folders = []contract.WorkspaceFolder{{Path: "~/Bills", Dir: real}} })
	r.daemon.rules.mu.Lock()
	r.daemon.rules.kept = []contract.AtomicRuleInfo{{
		Slug: "months", Layer: contract.RuleScopeWorkspace, Body: theirs, Enabled: true,
		Source: real, Path: real + "/.gotato/rules/months.md",
	}}
	r.daemon.rules.mu.Unlock()
	r.app.spaces.list.reload()
	r.until("the list loads", func() bool { return len(r.app.spaces.list.Peek().Workspaces[2].Folders) == 1 })
	r.app.spaces.open("taxes")
	r.until("the rule shows", func() bool { return r.shows(theirs) })
	if texts := r.tt.Texts(); countText(texts, "Bills") != 2 || r.shows("2026") {
		t.Errorf("the folder is not named as the person named it: %q", texts)
	}
}

// The view names the broken rule files of the Workspace and of its folders,
// each under its place, also when that has no rule that can be read, and those
// of no other place.
func TestTheViewNamesTheBrokenRuleFilesOfItsPlaces(t *testing.T) {
	r := spaceView(t, "taxes")
	r.daemon.rules.mu.Lock()
	r.daemon.rules.broken = append(brokenSample(),
		taxesDir+"/.gotato/rules/euros.md: rules: invalid: unclosed frontmatter",
		"/Users/sam/Receipts/.gotato/rules/months.md: symlinked rule files are not allowed",
		"rules: invalid: /Users/sam/Downloads/.gotato must not be a symlink",
		"/Volumes/x/Users/sam/Receipts/.gotato/rules/far.md: rules: invalid: unclosed frontmatter",
		"/Volumes/Backup/Scans: open /Volumes/Backup/Scans: permission denied",
		"/Volumes/Backup/Scans/old: open /Volumes/Backup/Scans/old: input/output error")
	r.daemon.rules.mu.Unlock()
	r.app.noticed(contract.Notice{Kind: contract.NoticeRules})
	r.until("the broken files show", func() bool { return r.shows("euros.md: unclosed frontmatter.") })
	want := "euros.md: unclosed frontmatter.\nReceipts\nmonths.md: symlinked rule files are not allowed.\n" +
		"Downloads\n.gotato must not be a symlink.\nScans\nThe rules could not be read: permission denied.\nSkills"
	if !r.shows(want) {
		t.Errorf("the view shows %q, want %q", r.tt.Texts(), want)
	}
	for _, other := range []string{"tone.md", "deploy.md", "far.md", "/old/", "input/output error"} {
		if r.shows(other) {
			t.Errorf("the view names %s, which is of another place", other)
		}
	}
}

func TestAProblemNamesAPath(t *testing.T) {
	const path = "/work/a/.gotato"
	for text, want := range map[string]bool{
		"/work/a/.gotato/rules/x.md: unclosed frontmatter": true,
		"rules: invalid: /work/a/.gotato must not be":      true,
		"/work/a/.gotato: permission denied":               true,
		"/work/a/b/.gotato/rules/x.md: unclosed":           false,
		"/old/work/a/.gotato/rules/x.md: unclosed":         false,
		"/work/a/.gotato-old/rules/x.md: unclosed":         false,
	} {
		if got := namesPath(text, path); got != want {
			t.Errorf("%q names the folder: %v, want %v", text, got, want)
		}
	}
}

// A folder that cannot be read is a problem of its place, and not of the one it is
// in or of one whose name starts the same.
func TestAProblemNamesAPathThatCannotBeRead(t *testing.T) {
	const dir = "/work/a"
	for problem, want := range map[string]bool{
		"/work/a: open /work/a: permission denied":              true,
		"/work/a/.gotato/rules/x.md: rules: invalid: unclosed":  true,
		"/work/a/sub: open /work/a/sub: permission denied":      false,
		"/work/a b: open /work/a b: permission denied":          false,
		"/work/a-old: open /work/a-old: permission denied":      false,
		"/old/work/a: open /old/work/a: permission denied":      false,
		"/work/a/sub/.gotato/rules/x.md: rules: invalid: wrong": false,
	} {
		if got := len(brokenIn([]string{problem, problem}, dir)); got != 0 != want || got > 1 {
			t.Errorf("%q counts %d times for the place, want it there: %v", problem, got, want)
		}
	}
	full := fileProblem("/work/a: open /work/a: permission denied")
	if got := brokenLine(full, dir); full != "/work/a: permission denied" || got != "The rules could not be read: permission denied." {
		t.Errorf("the line says %q, and the pointer %q", got, full)
	}
}
