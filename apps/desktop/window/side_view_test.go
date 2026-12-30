package window

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The folders of the sidebar tests.
const (
	alphaDir = "/Users/sam/alpha"
	betaDir  = "/Users/sam/beta"
)

// sideList is four conversations in two folders, as of fixedNow: Zebra is
// the most recent, Old news is the oldest, and Apple was made before Fix
// login.
func sideList() []contract.SessionInfo {
	ago := func(d time.Duration) time.Time { return fixedNow.Add(-d) }
	return []contract.SessionInfo{
		{ID: "s2", Title: "Zebra", Workspace: betaDir, UpdatedAt: ago(10 * time.Minute), CreatedAt: ago(30 * day)},
		{ID: "s1", Title: "Fix login", Workspace: alphaDir, UpdatedAt: ago(time.Hour), CreatedAt: ago(3 * time.Hour)},
		{ID: "s3", Title: "Apple", Workspace: alphaDir, UpdatedAt: ago(2 * time.Hour), CreatedAt: ago(5 * time.Hour)},
		{ID: "s4", Title: "Old news", Workspace: betaDir, UpdatedAt: ago(40 * day), CreatedAt: ago(50 * day)},
	}
}

// sideRig is a rig that lists sideList, at the time of fixedNow, and keeps
// its preferences in a file, which it names.
func sideRig(t *testing.T) (*rig, string) {
	t.Helper()
	r := newRigListing(t, nil)
	r.app.prefs.path = filepath.Join(t.TempDir(), "window.json")
	r.app.cfg.Now = func() time.Time { return fixedNow }
	r.app.convs.sessions.hear(sideList())
	r.tt.Frame()
	return r, r.app.prefs.path
}

// The actions and the list use the same gap. A card also keeps its own
// bottom margin, even when it has no preview.
func TestSidebarRowSpacing(t *testing.T) {
	r, _ := sideRig(t)
	r.app.prefs.change(func(p *Prefs) { p.SideSize = sideMinimal })
	settle(r.tt)
	if gap := r.headAt("Search").Y - r.headAt("New conversation").Y - rowHeight; gap != 4 {
		t.Errorf("gap between actions = %v pt, want 4", gap)
	}
	if gap := r.headAt("Old news").Y - r.headAt("Zebra").Y - cardLeast; gap != 6 {
		t.Errorf("gap between conversations = %v pt, want 6", gap)
	}
}

// sideWords are the words of the sidebar tests that stand in a list: the
// four titles and the headers of both views.
var sideWords = []string{"alpha", "beta", "Today", "Yesterday", "Last 7 days", "Last 30 days", "Older", "Zebra", "Fix login", "Apple", "Old news"}

// order is the words of sideWords the sidebar shows, from the top, with the
// folder under a title among them.
func (r *rig) order() []string {
	texts := r.tt.Texts()
	if end := slices.Index(texts, "Settings"); end >= 0 {
		texts = texts[:end]
	}
	var words []string
	for _, w := range texts {
		if slices.Contains(sideWords, w) {
			words = append(words, w)
		}
	}
	return words
}

// wantOrder fails the test when the sidebar's words are not these, top to
// bottom.
func (r *rig) wantOrder(what string, want ...string) {
	r.t.Helper()
	if got := r.order(); !slices.Equal(got, want) {
		r.t.Errorf("%s: the sidebar shows %q, want %q", what, got, want)
	}
}

// view opens the panel of the view if it is shut, and chooses these values in
// it, each in the menu of its row. The switch of the panel is its own row. The
// panel stays open as they are chosen.
func (r *rig) view(values ...string) {
	r.t.Helper()
	if !r.viewOpen() {
		r.clicks("View")
	}
	for _, v := range values {
		if row := r.viewRowOf(v); row != "" {
			r.clicks(row)
		}
		r.clicks(v)
	}
	if !r.viewOpen() {
		r.t.Errorf("the panel closed as %q was chosen", values)
	}
}

// clicks clicks what is labeled so and lets the window come to rest.
func (r *rig) clicks(label string) {
	r.t.Helper()
	if err := r.tt.Click(label); err != nil {
		r.t.Fatalf("the window shows %q: %v", r.tt.Texts(), err)
	}
	settle(r.tt)
}

// viewOpen reports whether the panel of the view shows.
func (r *rig) viewOpen() bool { return r.tt.HasExactText("Group by") }

// viewRowOf is the title of the row of the panel whose menu offers a value.
func (r *rig) viewRowOf(value string) string {
	for _, v := range viewSettings {
		if !slices.ContainsFunc(v.choices, func(c choice) bool { return c.label == value }) {
			continue
		}
		if v.name == viewSize.name && r.app.prefs.Peek().SideFit {
			return "Max size"
		}
		return v.title
	}
	return ""
}

// closePanel closes the view panel with Escape.
func (r *rig) closePanel() {
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
}

// The panel's choices change the list at once, in every way to group, sort
// and filter, and the panel stays open while the person chooses.
func TestSideViewPanelChangesTheList(t *testing.T) {
	r, _ := sideRig(t)
	r.wantOrder("by folder", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")
	r.view("Date")
	r.wantOrder("by date", "Today", "Zebra", "beta", "Fix login", "alpha", "Apple", "alpha", "Older")
	r.view("Name")
	r.wantOrder("by date and name", "Today", "Apple", "alpha", "Fix login", "alpha", "Zebra", "beta", "Older")
	r.view("Date created")
	r.wantOrder("by date and creation", "Today", "Fix login", "alpha", "Apple", "alpha", "Last 30 days", "Older")
	r.view("No grouping")
	r.wantOrder("with no groups, newest first", "Fix login", "alpha", "Apple", "alpha", "Zebra", "beta", "Old news", "beta")
	r.view("Name")
	r.wantOrder("with no groups, by name", "Apple", "alpha", "Fix login", "alpha", "Old news", "beta", "Zebra", "beta")
	r.view("Folder", "Last updated")
	r.wantOrder("by folder again", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")
	r.view("Name")
	r.wantOrder("by folder and name", "alpha", "Apple", "Fix login", "beta", "Old news", "Zebra")
}

// The choices, and the folded groups, are kept in the preferences file, and
// a window that reads it again arranges the list the same.
func TestSideChoicesAreKept(t *testing.T) {
	r, path := sideRig(t)
	r.app.side.toggleFold(alphaDir)
	r.view("Date", "Date created", "Last 30 days")
	r.closePanel()
	got := loadPrefs(path)
	if got.SideGroup != groupDate || got.SideSort != sortCreated || got.SideShow != showMonth || !slices.Equal(got.Folded, []string{alphaDir}) {
		t.Errorf("the file keeps %+v", got)
	}
	again := New(Config{PrefsPath: path, Home: "/Users/sam", Now: r.app.cfg.Now})
	if again.prefs.Peek().SideGroup != groupDate {
		t.Errorf("a window that starts again groups by %q", again.prefs.Peek().SideGroup)
	}
}

// A file saved before the view existed loads with its defaults, a value the
// window does not know counts as the default, and the known ones are kept.
func TestSidePrefsOfOlderFiles(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		body string
		want Prefs
	}{
		"older.json":   {`{"theme":"dark","text_size":"large"}`, Prefs{Theme: "dark", TextSize: "large", WrapCode: true, SuggestSize: true}},
		"unknown.json": {`{"side_group":"rows","side_sort":"size","side_show":"yearly"}`, defaultPrefs()},
		"known.json": {`{"side_group":"date","side_sort":"name","side_show":"running","folded":["/a"]}`,
			Prefs{Theme: "system", TextSize: "default", WrapCode: true, SuggestSize: true, SideGroup: groupDate, SideSort: sortName, SideShow: showRunning, Folded: []string{"/a"}}},
	} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		got := loadPrefs(file)
		if got.SideGroup != c.want.SideGroup || got.SideSort != c.want.SideSort || got.SideShow != c.want.SideShow || !slices.Equal(got.Folded, c.want.Folded) || got.Theme != c.want.Theme {
			t.Errorf("%s gave %+v, want %+v", name, got, c.want)
		}
		for _, v := range viewSettings {
			if v.value(got) == "" {
				t.Errorf("%s: %s has no value", name, v.title)
			}
		}
	}
}

// A header's click folds its group and unfolds it, and a folded group shows
// how many conversations it holds.
func TestSideHeaderFolds(t *testing.T) {
	r, path := sideRig(t)
	if err := r.tt.Click("alpha"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.wantOrder("alpha folded", "beta", "Zebra", "Old news", "alpha")
	if !r.shows("2") || !slices.Equal(loadPrefs(path).Folded, []string{alphaDir}) {
		t.Errorf("the folded group shows %q, the file keeps %v", r.tt.Texts(), loadPrefs(path).Folded)
	}
	if err := r.tt.Click("alpha"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.wantOrder("alpha unfolded", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")
	if len(loadPrefs(path).Folded) != 0 {
		t.Errorf("the file keeps %v", loadPrefs(path).Folded)
	}
}

// A folded group with a conversation that runs shows the mark of a Run, and
// no count of its idle ones.
func TestSideFoldedGroupShowsARun(t *testing.T) {
	r, _ := sideRig(t)
	list := sideList()
	list[1].Running = true
	r.app.convs.sessions.hear(list)
	r.app.side.toggleFold(alphaDir)
	settle(r.tt)
	if r.tt.HasExactText("2") || !r.shows("1 running, 1 idle") {
		t.Errorf("a folded group with a Run does not say what goes on in it: %q", r.tt.Texts())
	}
	if !r.shows("Running") {
		t.Errorf("a folded group with a Run shows no mark: %q", r.tt.Texts())
	}
}

// The plus of a header starts an empty conversation that works in its
// folder, and its menu does the same, shows the folder, and copies its path.
func TestSideHeaderPlusAndMenu(t *testing.T) {
	r, _ := sideRig(t)
	var shown []string
	r.app.opener.reveal = func(path string) { shown = append(shown, path) }
	r.app.open("s1")
	settle(r.tt)
	if err := r.tt.Hover("alpha"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if err := r.tt.Click("New conversation here"); err != nil {
		t.Fatal(err)
	}
	if r.app.convs.selected.Peek() != "" || r.app.workspace.Peek() != betaDir {
		t.Errorf("the plus left %q open, working in %q", r.app.convs.selected.Peek(), r.app.workspace.Peek())
	}
	r.choose("alpha", "New conversation here")
	if r.app.workspace.Peek() != alphaDir || r.app.convs.selected.Peek() != "" {
		t.Errorf("the menu left %q open, working in %q", r.app.convs.selected.Peek(), r.app.workspace.Peek())
	}
	r.choose("alpha", "Copy path")
	if got := r.tt.Clipboard(); got != alphaDir {
		t.Errorf("the clipboard holds %q", got)
	}
	r.choose("beta", "Reveal in Finder")
	if !slices.Equal(shown, []string{betaDir}) {
		t.Errorf("Finder was asked to show %q", shown)
	}
}

// The group of a conversation that becomes the open one unfolds, and one the
// person folds after that stays folded.
func TestSideOpenConversationUnfoldsItsGroup(t *testing.T) {
	r, path := sideRig(t)
	r.app.side.toggleFold(alphaDir)
	r.app.side.toggleFold(betaDir)
	settle(r.tt)
	r.wantOrder("both folded", "beta", "alpha")
	r.app.open("s1")
	settle(r.tt)
	r.wantOrder("alpha opened", "beta", "alpha", "Fix login", "Apple")
	if got := loadPrefs(path).Folded; !slices.Equal(got, []string{betaDir}) {
		t.Errorf("the file keeps %v", got)
	}
	r.app.side.toggleFold(alphaDir)
	settle(r.tt)
	r.wantOrder("alpha folded under the open one", "beta", "alpha")
}

// A filter ends the list with how many it hides, which a click shows again;
// the open conversation and one that runs are never hidden.
func TestSideNotShownRow(t *testing.T) {
	r, _ := sideRig(t)
	list := sideList()
	list[0].Running = true
	r.app.convs.sessions.hear(list)
	r.app.open("s3")
	settle(r.tt)
	if r.shows("not shown") {
		t.Errorf("a list with no filter hides %q", r.tt.Texts())
	}
	r.view("Running")
	r.closePanel()
	r.wantOrder("running and open", "beta", "Zebra", "alpha", "Apple")
	if !r.shows("2 not shown") {
		t.Errorf("the list does not say what it hides: %q", r.tt.Texts())
	}
	if err := r.tt.Click("2 not shown"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.wantOrder("all again", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")
	if r.shows("not shown") {
		t.Errorf("the line stays after it was clicked: %q", r.tt.Texts())
	}
	r.view("Last 7 days")
	r.closePanel()
	r.wantOrder("a week", "beta", "Zebra", "alpha", "Fix login", "Apple")
	if !r.shows("1 not shown") {
		t.Errorf("the list does not say what it hides: %q", r.tt.Texts())
	}
}

// While a filter is on, the button of the view stays filled and its tooltip
// says what shows, so that a person who forgot the filter is told.
func TestSideFilterMarksItsButton(t *testing.T) {
	r, _ := sideRig(t)
	if got := r.app.side.viewTip(); got != "View" {
		t.Errorf("the tooltip of the button is %q", got)
	}
	r.view("Running")
	r.closePanel()
	if got := r.app.side.viewTip(); got != "Showing: Running" {
		t.Errorf("the tooltip of the button is %q", got)
	}
	button, ok := r.tt.Find("View")
	if !ok {
		t.Fatal("no button of the view")
	}
	r.tt.MoveTo(ui.Point{X: 1, Y: 1})
	settle(r.tt)
	on := rows(r.tt, button.Y, button.Y+button.H)
	r.view("All conversations")
	r.closePanel()
	r.tt.MoveTo(ui.Point{X: 1, Y: 1})
	settle(r.tt)
	if same(on, rows(r.tt, button.Y, button.Y+button.H)) {
		t.Error("the button looks the same with the filter on and off")
	}
}

// The row's menu, the field that renames, and the open row work in every way
// to group the list.
func TestSideRowsWorkInEveryGrouping(t *testing.T) {
	for _, g := range groupings {
		r, _ := sideRig(t)
		r.view(g.label)
		r.closePanel()
		r.choose("Apple", "Rename")
		if !r.app.rename.on(renameTarget{id: "s3"}) {
			t.Fatalf("%s: no field shows: %q", g.label, r.tt.Texts())
		}
		r.tt.Key(ui.Cmd, ui.KeyA)
		r.tt.Type("Pear")
		r.tt.Key(0, ui.KeyEnter)
		r.tt.Frame()
		r.until("the title reaches the Daemon", func() bool { return r.daemon.count(func() int { return len(r.daemon.renamed) }) == 1 })
		if r.daemon.renamed[0] != "s3: Pear" || !r.shows("Pear") {
			t.Errorf("%s: the Daemon was told %q, the window shows %q", g.label, r.daemon.renamed, r.tt.Texts())
		}
		if err := r.tt.Click("Zebra"); err != nil {
			t.Fatal(err)
		}
		if r.app.convs.selected.Peek() != "s2" {
			t.Errorf("%s: a click on a row opened %q", g.label, r.app.convs.selected.Peek())
		}
		if g.value == groupDate {
			// A day older than yesterday is folded until the person unfolds it.
			if err := r.tt.Click("Unfold Older"); err != nil {
				t.Fatal(err)
			}
			r.tt.Frame()
		}
		r.choose("Old news", "Delete")
		r.until("the Daemon is asked to delete", func() bool { return r.daemon.count(func() int { return r.daemon.deleted }) == 1 })
	}
}

// madeByChoosing is how many elements the sidebar builds as a list of n
// conversations is shown in other ways, and as the person types in the rest
// of the window.
func madeByChoosing(t *testing.T, n int) (chosen, typed int) {
	t.Helper()
	r, _ := sideRig(t)
	list := make([]contract.SessionInfo, n)
	for i := range list {
		list[i] = contract.SessionInfo{
			ID: "id" + strconv.Itoa(i), Title: "Conversation " + strconv.Itoa(i), Workspace: "/Users/sam/dir" + strconv.Itoa(i%40),
			UpdatedAt: fixedNow.Add(-time.Duration(i) * time.Minute), CreatedAt: fixedNow.Add(-time.Duration(i) * time.Hour),
		}
	}
	r.app.convs.sessions.hear(list)
	settle(r.tt)
	before := r.tt.Stats()
	r.view("Date")
	r.view("No grouping")
	r.view("Folder", "Name")
	r.closePanel()
	chosen = r.tt.Stats().Made - before.Made
	before = r.tt.Stats()
	r.tt.Type("hello")
	r.tt.Frame()
	return chosen, r.tt.Stats().Made - before.Made
}

// A person has thousands of conversations: choosing a way to group or typing
// in the rest of the window builds the rows in view, which a long list does
// not make more of than a short one.
func TestSideListIsVirtual(t *testing.T) {
	shortChosen, shortTyped := madeByChoosing(t, 300)
	longChosen, longTyped := madeByChoosing(t, 3000)
	if longChosen > shortChosen*3/2 || longTyped > shortTyped+10 {
		t.Errorf("3000 conversations built %d elements as the view changed and %d as a person typed; 300 built %d and %d",
			longChosen, longTyped, shortChosen, shortTyped)
	}
}

// The list moves on as the day ends, through one timer, and an idle window
// draws nothing between two changes.
func TestSideListMovesOnAtMidnight(t *testing.T) {
	midnight := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	start := midnight.Add(-20 * time.Minute)
	a := sampleApp()
	a.prefs.Set(Prefs{SideGroup: groupDate})
	a.convs.sessions.hear([]contract.SessionInfo{
		{ID: "s1", Title: "Early", UpdatedAt: start.Add(-5 * time.Hour), CreatedAt: start.Add(-9 * time.Hour)},
		{ID: "s2", Title: "Last week", UpdatedAt: start.Add(-6 * day), CreatedAt: start.Add(-9 * day)},
	})
	tt := ui.NewTesterWith(onTesterClock(a), snapWidth, snapHeight, ui.TesterOptions{Now: start})
	tt.SetFocused(false)
	tt.Advance(snapSettle + sceneTurn)
	heads := func() (today, yesterday, week bool) {
		_, today = tt.Find("Today")
		_, yesterday = tt.Find("Yesterday")
		_, week = tt.Find("Last 7 days")
		return today, yesterday, week
	}
	if today, yesterday, week := heads(); !today || yesterday || !week {
		t.Fatalf("before midnight the sidebar shows %q", tt.Texts())
	}
	before := tt.Stats()
	tt.Advance(15 * time.Minute)
	if after := tt.Stats(); after != before {
		t.Errorf("15 idle minutes before midnight drew %d frames, made %d elements and ran %d bindings",
			after.Frames-before.Frames, after.Made-before.Made, after.Bindings-before.Bindings)
	}
	tt.Advance(6 * time.Minute)
	if today, yesterday, week := heads(); today || !yesterday || !week {
		t.Errorf("after midnight the sidebar shows %q", tt.Texts())
	}
	before = tt.Stats()
	tt.Advance(10 * time.Hour)
	if after := tt.Stats(); after != before {
		t.Errorf("10 idle hours after midnight drew %d frames, made %d elements and ran %d bindings",
			after.Frames-before.Frames, after.Made-before.Made, after.Bindings-before.Bindings)
	}
}
