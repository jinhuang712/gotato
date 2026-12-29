package desktop_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// named clicks the control a screen reader names name.
func (d *day) named(name string) {
	d.t.Helper()
	info, ok := d.tt.AccessNamed(name)
	if !ok {
		d.t.Fatalf("nothing is named %q; the window shows %q", name, d.tt.Texts())
	}
	d.tt.ClickAt(info.Bounds.Center())
	d.tt.Frame()
}

// folder makes a folder of the name with files in it.
func (d *day) folder(name string, files map[string]string) string {
	d.t.Helper()
	dir := filepath.Join(d.t.TempDir(), name)
	for file, text := range files {
		path := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			d.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			d.t.Fatal(err)
		}
	}
	// The Agent is told a folder by its real path, and on macOS the temporary
	// ones are under a link.
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		d.t.Fatal(err)
	}
	return resolved
}

// space makes a Workspace and opens its view.
func (d *day) space(name string, folders ...string) contract.WorkspaceInfo {
	d.t.Helper()
	w, err := d.client.NewWorkspace(d.t.Context(), contract.NewWorkspace{Name: name, Folders: folders})
	if err != nil {
		d.t.Fatal(err)
	}
	d.until(name)
	d.click(name)
	d.until("Delete Workspace")
	return w
}

// changes changes a Workspace as the Agent or another Client does.
func (d *day) changes(id string, change contract.ChangeWorkspace) {
	d.t.Helper()
	if _, err := d.client.ChangeWorkspace(d.t.Context(), id, change); err != nil {
		d.t.Fatal(err)
	}
}

// answered starts a conversation where the window stands, and leaves it once
// the model replied.
func (d *day) answered(say, reply string) {
	d.t.Helper()
	d.say(say, 0, ui.KeyEnter)
	d.asked().reply <- testkit.Text(reply)
	d.until(reply)
	d.over()
}

// sideWidth is the width of the sidebar as the window first opens.
const sideWidth = 236

// found is where the search shows the last sentence it found that starts with
// text, under the title of its conversation.
func (d *day) found(text string) ui.Point {
	d.t.Helper()
	for _, info := range slices.Backward(d.tt.AccessAll()) {
		if strings.HasPrefix(info.Name, text) && info.Bounds.X > sideWidth {
			return info.Bounds.Center()
		}
	}
	d.t.Fatalf("the search does not show %q: %q", text, d.tt.Texts())
	return ui.Point{}
}

// opens opens a sentence the search found.
func (d *day) opens(text string) {
	d.t.Helper()
	d.tt.ClickAt(d.found(text))
	d.tt.Frame()
}

// inOrder waits until the sidebar shows the texts from top to bottom: the
// Daemon tells the window its list a moment after a reply shows.
func (d *day) inOrder(what string, want ...string) {
	d.t.Helper()
	d.pump(fmt.Sprintf("%s: %q from top to bottom", what, want), func() bool {
		at := float32(-1)
		for _, text := range want {
			if at = d.nextInSidebar(text, at); at < 0 {
				return false
			}
		}
		return true
	})
}

// nextInSidebar is how far down the sidebar text first stands under y, or -1.
func (d *day) nextInSidebar(text string, y float32) float32 {
	for _, info := range d.tt.AccessAll() {
		if strings.Contains(info.Name, text) && info.Bounds.X < sideWidth && info.Bounds.Y > y {
			return info.Bounds.Y
		}
	}
	return -1
}

// A person makes a Workspace out of two folders. Its view lists the skill of
// a folder, its conversation reads from both, and it heads that conversation
// in the sidebar, over the plain folders.
func TestAWorkspaceOfTwoFolders(t *testing.T) {
	d, _ := newDay(t)
	d.answered("Look around", "One note.")
	receipts := d.folder("receipts", map[string]string{
		"list.txt":                       "Seven receipts",
		".gotato/skills/stamps/SKILL.md": "---\nname: stamps\ndescription: Sort the stamps.\n---\nSort them.",
	})
	d.click("New conversation")
	texts := d.tt.Texts()
	place := slices.IndexFunc(texts, func(s string) bool { return strings.HasSuffix(s, "/"+filepath.Base(d.workspace)) })
	if place < 0 {
		t.Fatalf("no button names the folder: %q", texts)
	}
	d.click(texts[place])
	d.click("New Workspace…")
	d.tt.Type("Taxes")
	d.picks = receipts
	d.click("Add folder…")
	d.until("receipts")
	d.click("Create")
	d.until("Delete Workspace", "receipts", "Skills", "stamps")
	d.click("New conversation")

	d.say("Count them", 0, ui.KeyEnter)
	first := d.asked()
	first.wantHolds(t, "Workspace: Taxes", "- "+d.workspace, "- "+receipts)
	first.runs(t, "c1", "cat '"+d.workspace+"/notes.txt' '"+receipts+"/list.txt'")
	second := d.asked()
	second.wantHolds(t, "hello", "Seven receipts")
	second.reply <- testkit.Text("There are seven.")
	d.until("There are seven.")
	d.over()
	d.inOrder("by folder", "Taxes", "Count them", filepath.Base(d.workspace), "Look around")
}

// The view of a Workspace stays open while the Agent changes it, and follows.
func TestTheOpenViewFollowsTheAgent(t *testing.T) {
	d, _ := newDay(t)
	receipts := d.folder("receipts", map[string]string{"AGENTS.md": "Hello."})
	w := d.space("Taxes", d.workspace)
	name := "Income tax"
	d.changes(w.ID, contract.ChangeWorkspace{Name: &name, AddFolder: receipts, Rules: &contract.ChangeRules{Text: "Answer in Danish."}})
	d.until("Income tax", "receipts")
	d.showsRules("Answer in Danish.")

	// The person changes the same things there.
	d.clickLast("Income tax")
	d.tt.Key(ui.Cmd, ui.KeyA)
	d.tt.Type("Taxes 2026")
	d.tt.Key(0, ui.KeyEnter)
	d.until("Taxes 2026")
	if err := d.tt.Hover("receipts"); err != nil {
		t.Fatal(err)
	}
	d.clickLast("Remove")
	d.untilGone("receipts")
	// The view shows both changes before the Daemon took them.
	d.pump("the Daemon to have what the view shows", func() bool {
		list, err := d.client.Workspaces(t.Context())
		if err != nil || len(list.Workspaces) != 1 {
			t.Fatalf("the Daemon lists %+v: %v", list, err)
		}
		got := list.Workspaces[0]
		return got.Name == "Taxes 2026" && len(got.Folders) == 1 && got.Rules == "Answer in Danish."
	})
}

// The person and the Agent change the rules at once. Nothing is written over
// until the person says which text stays, and either answer holds.
func TestRulesChangedByTwoAtOnce(t *testing.T) {
	d, _ := newDay(t)
	w := d.space("Taxes", d.workspace)
	both := func(from, mine, theirs string) {
		t.Helper()
		d.under("Rules", "Rules")
		d.tt.Key(ui.Cmd, ui.KeyA)
		d.tt.Type(mine)
		d.changes(w.ID, contract.ChangeWorkspace{Rules: &contract.ChangeRules{From: from, Text: theirs}})
		d.tt.Advance(time.Second)
		d.until("The rules were changed meanwhile.")
		d.ruled(theirs)
	}
	both("", "Mine.", "The Agent's.")
	d.click("Use the new text")
	d.showsRules("The Agent's.")
	d.untilGone("The rules were changed meanwhile.")
	both("The Agent's.", "Mine again.", "The Agent's again.")
	d.click("Keep mine")
	d.untilGone("The rules were changed meanwhile.")
	d.ruled("Mine again.")
	d.showsRules("Mine again.")
}

// The person types a rule and quits at once: the rule is kept.
func TestRulesTypedBeforeQuittingAreKept(t *testing.T) {
	d, _ := newDay(t)
	d.space("Taxes", d.workspace)
	d.under("Rules", "Rules")
	d.tt.Type("Answer in Danish.")
	d.app.Close()
	d.ruled("Answer in Danish.")
}

// The person remembers a word the Agent said, sorts and filters what was
// found, opens a sentence and goes back to the list. A conversation found by
// its title alone then opens with no words marked in it.
func TestAPersonGoesThroughWhatASearchFound(t *testing.T) {
	d, _ := newDay(t)
	trip := d.folder("trip", map[string]string{"plan.txt": "Rome"})
	if _, err := d.client.NewSession(t.Context(), contract.NewSession{Workspace: trip}); err != nil {
		t.Fatal(err)
	}
	d.answered("Plan the trip", "The hotel costs 90 euros. The train costs 40 euros.")
	d.moves(filepath.Base(d.workspace), "trip")
	d.click("New conversation")
	d.answered("Compare two cameras", "The small one costs 400 euros.")

	d.tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	d.tt.Frame()
	d.tt.Type("costs")
	d.until("2 conversations · 3 matches in messages")
	d.named("Said by")
	d.named("You")
	d.until("You said “costs” in no conversation.")
	d.named("Said by")
	d.named("Agent")
	d.until("2 conversations · 3 matches in messages")
	d.named("Sort by")
	d.named("Most matches")
	if hotel, camera := d.found("The hotel costs"), d.found("The small one costs"); hotel.Y >= camera.Y {
		t.Errorf("most matches first shows the one match at %v over the two at %v", camera, hotel)
	}
	d.named("Updated")
	d.named("Past week")
	d.until("2 conversations · 3 matches in messages")
	d.opens("The small one costs 400 euros.")
	d.until("1 of 1", "The small one costs 400 euros.")
	d.click("Search")
	d.until("2 conversations · 3 matches in messages", "Most matches", "Past week")

	d.tt.Key(ui.Cmd, ui.KeyA)
	d.tt.Type("cameras")
	d.named("Said by")
	d.clickLast("Anyone")
	d.until("1 conversation · 1 match in messages")
	d.opens("Compare two cameras")
	d.until("1 of 1")

	d.renames("Plan the trip", "Holiday")
	d.until("Holiday")
	d.click("Search")
	d.tt.Key(ui.Cmd, ui.KeyA)
	d.tt.Type("holiday")
	d.until("1 conversation · Title match")
	d.tt.Key(0, ui.KeyEnter)
	// The title is another now, so only the open conversation shows the message.
	d.until("Plan the trip")
	if slices.ContainsFunc(d.tt.AccessAll(), func(i ui.AccessInfo) bool { return i.Value == "cameras" }) {
		t.Errorf("the words of the search before are still looked for: %q", d.tt.Texts())
	}
}

// box is where the window shows the control a screen reader names name.
func (d *day) box(name string) ui.Rect {
	d.t.Helper()
	info, ok := d.tt.AccessNamed(name)
	if !ok {
		d.t.Fatalf("nothing is named %q; the window shows %q", name, d.tt.Texts())
	}
	return info.Bounds
}

// pressed right-clicks a conversation of the sidebar and presses a letter of
// its menu.
func (d *day) pressed(title string, key ui.Key) {
	d.t.Helper()
	if err := d.tt.RightClick(title); err != nil {
		d.t.Fatal(err)
	}
	d.tt.Key(0, key)
	d.tt.Frame()
}

// drags presses at from, moves over the points of the way one second apart,
// and lets go at to.
func (d *day) drags(from, to ui.Point, way ...ui.Point) {
	d.t.Helper()
	d.tt.MoveTo(from)
	d.tt.Press(from, 0)
	for _, at := range way {
		d.tt.MoveTo(at)
		d.tt.Advance(time.Second)
	}
	d.tt.Release(to)
	d.tt.Advance(time.Second)
}

// renames renames the conversation of the title as another Client does.
func (d *day) renames(title, to string) {
	d.t.Helper()
	sessions, err := d.client.Sessions(d.t.Context())
	if err != nil {
		d.t.Fatal(err)
	}
	at := slices.IndexFunc(sessions, func(s contract.SessionInfo) bool { return s.Title == title })
	if at < 0 {
		d.t.Fatalf("no %q in %+v", title, sessions)
	}
	if err := d.client.Rename(d.t.Context(), sessions[at].ID, to); err != nil {
		d.t.Fatal(err)
	}
}

// titles are the titles the Daemon keeps, the newest first.
func (d *day) titles() []string {
	d.t.Helper()
	sessions, err := d.client.Sessions(d.t.Context())
	if err != nil {
		d.t.Fatal(err)
	}
	var titles []string
	for _, s := range sessions {
		titles = append(titles, s.Title)
	}
	return titles
}

// A person pins a conversation, renames one, deletes one, groups the rest by
// date and puts a card over the composer. A window opened later shows it all
// the same way.
func TestAPersonArrangesTheWindow(t *testing.T) {
	d, again := newDay(t)
	d.answered("Sort the photos", "They are sorted.")
	d.click("New conversation")
	d.answered("Count the stamps", "There are nine.")
	d.click("New conversation")
	d.answered("Try something", "Tried.")

	// The menu offers no Delete while the Daemon still lists the Run as going.
	listed(t, d.client, "Try something", func(s contract.SessionInfo) bool { return !s.Running })
	d.app.Close()
	d.view = again()
	d.until("Sort the photos", "Count the stamps", "Try something")
	d.pressed("Sort the photos", ui.KeyP)
	d.until("Pinned")
	d.pressed("Count the stamps", ui.KeyR)
	d.tt.Key(ui.Cmd, ui.KeyA)
	d.tt.Type("Stamps")
	d.tt.Key(0, ui.KeyEnter)
	d.until("Stamps")
	d.pressed("Try something", ui.KeyD)
	d.untilGone("Try something")
	d.click("View")
	d.click("Group by")
	d.click("Date")
	d.until("Today")
	d.tt.Key(0, ui.KeyEscape)
	d.click("Stamps")
	d.until("There are nine.", "Toggle Overview")
	d.app.ToggleOverview()
	d.until("Context card")
	from := d.box("Context card")
	if from.X < e2eWidth/2 {
		t.Fatalf("the card starts at %+v", from)
	}
	grip := ui.Point{X: from.X + 14, Y: from.Y + 14}
	talk := ui.Point{X: 600, Y: 300}
	d.drags(grip, talk, ui.Point{X: grip.X, Y: grip.Y + 12}, talk, ui.Point{X: talk.X, Y: talk.Y + 1})
	if to := d.box("Context card"); to.X > e2eWidth/2 || to.Y < e2eHeight/2 {
		t.Fatalf("the card was dropped at %+v", to)
	}
	d.app.Close()

	d.view = again()
	d.until("Sort the photos", "Stamps", "Today")
	d.inOrder("in a new window", "Pinned", "Sort the photos", "Today", "Stamps")
	d.click("Stamps")
	d.until("There are nine.", "Context card")
	if at := d.box("Context card"); at.X > e2eWidth/2 || at.Y < e2eHeight/2 {
		t.Errorf("a new window shows the card at %+v", at)
	}
	if got := d.titles(); !slices.Equal(got, []string{"Stamps", "Sort the photos"}) {
		t.Errorf("the Daemon keeps %q", got)
	}
	d.pressed("Sort the photos", ui.KeyU)
	d.untilGone("Pinned")
}

// A person drags a folder of the sidebar under another. It stays there as a
// conversation in the other folder goes on, and in a window opened later.
func TestAPersonOrdersTheFolders(t *testing.T) {
	d, again := newDay(t)
	trip, home := d.folder("trip", map[string]string{"plan.txt": "Rome"}), filepath.Base(d.workspace)
	if _, err := d.client.NewSession(t.Context(), contract.NewSession{Workspace: trip}); err != nil {
		t.Fatal(err)
	}
	d.answered("Look around", "One note.")
	d.click("New conversation")
	d.answered("Plan the trip", "Two days.")
	d.moves(home, "trip")
	d.until("/trip")
	d.inOrder("by activity", "trip", "Plan the trip", home, "Look around")

	head, _ := d.tt.Find("trip")
	under, _ := d.tt.Find("Look around")
	at := head.Center()
	var way []ui.Point
	for _, y := range []float32{at.Y + 12, (at.Y + under.Y) / 2, under.Y, under.Y + under.H} {
		way = append(way, ui.Point{X: at.X, Y: y})
	}
	d.drags(at, ui.Point{X: at.X, Y: under.Y + under.H}, way...)
	d.inOrder("dragged", home, "Look around", "trip", "Plan the trip")
	d.click("Look around")
	d.click("Plan the trip")
	d.say("And then?", 0, ui.KeyEnter)
	d.asked().reply <- testkit.Text("Then home.")
	d.until("Then home.")
	d.over()
	d.app.Close()
	d.view = again()
	d.until("Look around", "Plan the trip")
	d.inOrder("in a new window", home, "Look around", "trip", "Plan the trip")
}
