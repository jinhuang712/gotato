package window

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The directories of the named Workspaces of the tests, under a
// configuration folder, as the Daemon keeps them.
const (
	taxesDir  = "/Users/sam/.config/gotato/workspaces/taxes"
	gardenDir = "/Users/sam/.config/gotato/workspaces/garden"
	boatDir   = "/Users/sam/.config/gotato/workspaces/boat"
)

// taxesSpace is the Workspace of the everyday example: three folders, one of
// them on a disk that is not plugged in, and a few rules.
func taxesSpace() contract.WorkspaceInfo {
	return contract.WorkspaceInfo{
		ID: "taxes", Name: "Taxes", Dir: taxesDir,
		Folders: []contract.WorkspaceFolder{{Path: "~/Receipts"}, {Path: "~/Downloads"}, {Path: "/Volumes/Backup/Scans", Missing: true}},
		Rules:   "Answer in plain words.\nNever move a file out of its folder.",
	}
}

// spaceSpaces are three named Workspaces: Taxes, Garden and Boat.
func spaceSpaces() []contract.WorkspaceInfo {
	return []contract.WorkspaceInfo{
		{ID: "boat", Name: "Boat", Dir: boatDir},
		{ID: "garden", Name: "Garden", Dir: gardenDir},
		taxesSpace(),
	}
}

// spaceSessions are conversations in Taxes and in two plain folders, as of
// fixedNow: Zebra is the most recent, then the two of Taxes, then Fix login.
func spaceSessions() []contract.SessionInfo {
	ago := func(d time.Duration) time.Time { return fixedNow.Add(-d) }
	return []contract.SessionInfo{
		{ID: "s2", Title: "Zebra", Workspace: betaDir, UpdatedAt: ago(10 * time.Minute), CreatedAt: ago(30 * day)},
		{ID: "t1", Title: "Sort the receipts", Workspace: taxesDir, UpdatedAt: ago(30 * time.Minute), CreatedAt: ago(3 * day)},
		{ID: "s1", Title: "Fix login", Workspace: alphaDir, UpdatedAt: ago(time.Hour), CreatedAt: ago(3 * time.Hour)},
		{ID: "t2", Title: "Find the forms", Workspace: taxesDir, UpdatedAt: ago(3 * time.Hour), CreatedAt: ago(9 * day)},
		{ID: "s4", Title: "Old news", Workspace: betaDir, UpdatedAt: ago(40 * day), CreatedAt: ago(50 * day)},
	}
}

// spaceWords are the words of the tests of the sidebar that stand in a list.
var spaceWords = []string{"Taxes", "Garden", "Boat", "alpha", "beta", "taxes", "Today", "Older", "Zebra", "Fix login", "Sort the receipts", "Find the forms", "Old news"}

// spaceSide is a rig on the Workspaces and conversations of the tests, at
// the time of fixedNow, with the sidebar showing.
func spaceSide(t *testing.T) *rig {
	t.Helper()
	r := newRigSpaces(t, spaceSessions(), spaceSpaces())
	r.app.prefs.path = filepath.Join(t.TempDir(), "window.json")
	r.app.cfg.Now = func() time.Time { return fixedNow }
	r.app.convs.sessions.hear(spaceSessions())
	r.app.cfg.PickFolder = func(string) (string, bool) { return "/Users/sam/Desktop", true }
	r.tt.Frame()
	settle(r.tt)
	return r
}

// sideOrder is the words of spaceWords the sidebar shows, from the top.
func (r *rig) sideOrder() []string {
	texts := r.tt.Texts()
	if end := slices.Index(texts, "Settings"); end >= 0 {
		texts = texts[:end]
	}
	var words []string
	for _, w := range texts {
		if slices.Contains(spaceWords, w) {
			words = append(words, w)
		}
	}
	return words
}

// wantSide fails the test when the sidebar's words are not these.
func (r *rig) wantSide(what string, want ...string) {
	r.t.Helper()
	if got := r.sideOrder(); !slices.Equal(got, want) {
		r.t.Errorf("%s: the sidebar shows %q, want %q", what, got, want)
	}
}

// The groups of the named Workspaces stand first, in the order of the sort,
// then the one with no conversation by its name, then the plain folders.
func TestNamedWorkspacesComeFirst(t *testing.T) {
	r := spaceSide(t)
	r.wantSide("by recent", "Taxes", "Sort the receipts", "Find the forms", "Boat", "Garden", "beta", "Zebra", "Old news", "alpha", "Fix login")
	r.view("Name")
	r.wantSide("by name", "Taxes", "Find the forms", "Sort the receipts", "Boat", "Garden", "alpha", "Fix login", "beta", "Old news", "Zebra")
	r.view("Date created")
	r.wantSide("by creation", "Taxes", "Sort the receipts", "Find the forms", "Boat", "Garden", "alpha", "Fix login", "beta", "Zebra", "Old news")
}

// The filter keeps a Workspace only while a conversation it keeps stands in
// it, and a Workspace with no conversation goes with the others.
func TestTheFilterHidesWorkspacesWithNothingToShow(t *testing.T) {
	r := spaceSide(t)
	r.view("Last 30 days")
	r.wantSide("30 days", "Taxes", "Sort the receipts", "Find the forms", "beta", "Zebra", "alpha", "Fix login")
	r.view("Running")
	r.wantSide("running, none runs")
}

// By date, or with no groups, a conversation of a Workspace names it under
// its title, as one in a folder names the folder.
func TestAConversationNamesItsWorkspaceUnderItsTitle(t *testing.T) {
	r := spaceSide(t)
	r.view("No grouping")
	r.wantSide("with no groups", "Zebra", "beta", "Sort the receipts", "Taxes", "Fix login", "alpha", "Find the forms", "Taxes", "Old news", "beta")
	r.view("Date")
	r.wantSide("by date", "Today", "Zebra", "beta", "Sort the receipts", "Taxes", "Fix login", "alpha", "Find the forms", "Taxes", "Older")
}

// A click on the name opens the view and leaves the group as it is. The
// chevron folds the group, and unfolds it.
func TestTheChevronFoldsAndTheNameOpens(t *testing.T) {
	r := spaceSide(t)
	if err := r.tt.Click("Fold Taxes"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.wantSide("folded", "Taxes", "Boat", "Garden", "beta", "Zebra", "Old news", "alpha", "Fix login")
	if !slices.Contains(r.app.prefs.Peek().Folded, taxesDir) {
		t.Errorf("the folded groups are %q", r.app.prefs.Peek().Folded)
	}
	if r.app.panes.shown() == paneWorkspace {
		t.Error("the chevron opened the view")
	}
	if err := r.tt.Click("Unfold Taxes"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.wantSide("unfolded", "Taxes", "Sort the receipts", "Find the forms", "Boat", "Garden", "beta", "Zebra", "Old news", "alpha", "Fix login")
	if err := r.tt.Click("Taxes"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if !r.showsSpace("taxes") {
		t.Errorf("a click on the name opened %+v", r.app.panes.now.Peek().space)
	}
	r.wantSide("with the view open", "Taxes", "Sort the receipts", "Find the forms", "Boat", "Garden", "beta", "Zebra", "Old news", "alpha", "Fix login")
}

// The menu of a Workspace's header starts a conversation in it, renames it in
// its view, and goes to the second step of Delete there, which deletes
// nothing yet.
func TestTheMenuOfAWorkspace(t *testing.T) {
	r := spaceSide(t)
	rightClicked(t, r.tt, "Taxes").Key(0, ui.KeyN)
	settle(r.tt)
	if got := r.app.workspace.Peek(); got != taxesDir || r.app.convs.selected.Peek() != "" {
		t.Errorf("a new conversation works in %q with %q open, want it in %q", got, r.app.convs.selected.Peek(), taxesDir)
	}
	rightClicked(t, r.tt, "Taxes").Key(0, ui.KeyR)
	settle(r.tt)
	r.tt.Type("Taxes 2026")
	r.tt.Key(0, ui.KeyEnter)
	r.until("the new name shows", func() bool { w, _ := r.app.spaces.byID("taxes"); return w.Name == "Taxes 2026" })
	rightClicked(t, r.tt, "Boat").Key(0, ui.KeyD)
	settle(r.tt)
	if _, ok := r.app.spaces.byID("boat"); !ok || !r.shows("Its folders and conversations stay.") {
		t.Errorf("Delete of the menu shows %q, with the Workspace there: %v", r.tt.Texts(), ok)
	}
}

// A window with no Workspace arranges its list as it did: the same lines as
// a list given Workspaces that hold none of its conversations, and no line
// of a Workspace.
func TestNoWorkspaceChangesNothingInTheSidebar(t *testing.T) {
	l := listing{places: places{home: "/Users/sam"}, now: fixedNow}
	plain := arrange(sideList(), l)
	for _, it := range plain {
		if it.kind == itemWorkspace || it.space != "" {
			t.Errorf("a line of a Workspace in a list with none: %+v", it)
		}
	}
	l.places.spaces = []contract.WorkspaceInfo{{ID: "x", Name: "X", Dir: "/elsewhere"}}
	with := arrange(sideList(), l)
	keys := func(items []sideItem) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.key)
		}
		return out
	}
	if with[0].kind != itemWorkspace || !slices.Equal(keys(with[1:]), keys(plain)) {
		t.Fatalf("an empty Workspace should add one header at the top, got %q for %q", keys(with), keys(plain))
	}
	r, _ := sideRig(t)
	r.wantOrder("with no Workspace", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")
	if slices.ContainsFunc(r.tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "Fold ") }) {
		t.Error("a chevron of a Workspace shows with none")
	}
}

// A line stands over the first group of each section that shows, and only there.
// The first of them is the toolbar's. Sorting, folding, dragging and filtering can
// all move the others.
func TestSectionBoundaries(t *testing.T) {
	const pinned, taxes, alpha, beta, loose = "pinned", "workspace:" + taxesDir, "folder:" + alphaDir, "folder:" + betaDir, "folder:"
	pins := map[string]time.Time{"s2": fixedNow}
	everywhere := append(spaceSessions(), at("free", "", 0, 0))
	l := listing{places: places{spaces: spaceSpaces()}, now: fixedNow}
	for _, c := range []struct {
		name  string
		list  []contract.SessionInfo
		prefs Prefs
		want  []string
	}{
		{"every section", everywhere, Prefs{Pinned: pins}, []string{pinned, taxes, alpha, loose}},
		{"no Conversations", spaceSessions(), Prefs{}, []string{taxes, beta}},
		{"all folded, by name", everywhere, Prefs{Pinned: pins, PinnedFolded: true, SideSort: sortName, Folded: []string{taxesDir, alphaDir, betaDir, ""}}, []string{pinned, taxes, alpha, loose}},
		{"dragged", everywhere, Prefs{SideOrder: []string{"", alphaDir, betaDir}}, []string{taxes, alpha, loose}},
		{"Conversations under the Workspaces", everywhere[len(everywhere)-1:], Prefs{}, []string{"workspace:" + boatDir, loose}},
		{"by date", everywhere, Prefs{SideGroup: groupDate}, []string{"day:today"}},
		{"by date, under Pinned", everywhere, Prefs{SideGroup: groupDate, Pinned: pins}, []string{pinned, "day:today"}},
		{"no groups", everywhere, Prefs{SideGroup: groupNone}, []string{"free"}},
		{"no groups, under a folded Pinned", everywhere, Prefs{SideGroup: groupNone, Pinned: pins, PinnedFolded: true}, []string{pinned, "free"}},
		{"Pinned over what the filter hides", everywhere, Prefs{Pinned: pins, SideShow: showRunning}, []string{pinned}},
		{"all hidden", everywhere, Prefs{SideShow: showRunning}, nil},
	} {
		l.prefs = c.prefs
		if got := sectionStarts(arrange(c.list, l)); !slices.Equal(got, c.want) {
			t.Errorf("%s: the sections start at %q, want %q", c.name, got, c.want)
		}
	}
	if got := sectionStarts(nil); got != nil {
		t.Errorf("an empty list has sections at %q", got)
	}
}

// Outside their own group the cards carry the same place marks, even when
// a Workspace and a folder share a name.
func TestSidebarPlaceMarks(t *testing.T) {
	a := spaceSnapApp(Prefs{})
	places := a.spaces.places()
	if places.groupIcon("") != mono(iconConversations) || places.icon("") != mono(iconNoFolder) {
		t.Error("the Conversations group and the folder picker need distinct marks")
	}
	list := []contract.SessionInfo{
		at("named", taxesDir, day, time.Hour),
		at("plain", "/Users/sam/Taxes", day, time.Hour),
		at("free", "", day, time.Hour),
	}
	a.convs.sessions.hear(list)
	pins := map[string]time.Time{"named": fixedNow, "plain": fixedNow, "free": fixedNow}
	for _, p := range []Prefs{{SideGroup: groupNone}, {SideGroup: groupDate}, {Pinned: pins}} {
		a.prefs.Set(p)
		tick := ui.NewSignal(0)
		got := map[string]symbol{}
		for _, it := range a.side.sideLines(tick) {
			if it.kind != itemRow {
				continue
			}
			f := a.side.cardSourceOf(it, tick).facts(sideCompact)
			line := f.lines[0]
			if line.kind != linePlace || line.text != map[string]string{"named": "Taxes", "plain": "Taxes", "free": "Conversations"}[it.session] {
				t.Errorf("place of %s: %+v", it.session, line)
			}
			got[it.session] = line.icon
		}
		if got["named"] != places.marks.forID("taxes") || got["plain"] != mono(iconFolder) || got["free"] != mono(iconConversations) {
			t.Errorf("wrong place marks for %q, %d pinned", p.SideGroup, len(p.Pinned))
		}
	}
}
