package window

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// roomCase is a window of a test of the layout: its size, its zoom, and
// whether the sidebar shows.
type roomCase struct {
	name          string
	width, height float32
	zoom          float32
	side          bool
}

// roomCases are a wide window, one of the usual sizes, and the smallest one at
// each zoom, whose sidebar the person can show although it is narrow.
var roomCases = []roomCase{
	{"wide", snapWidth, snapHeight, 1, true},
	{"wide at 200%", 2 * snapWidth, 2 * snapHeight, 2, true},
	{"800", 800, 600, 1, true},
	{"smallest", minWidth, minHeight, 1, false},
	{"smallest with the sidebar", minWidth, minHeight, 1, true},
	{"smallest at 125%", minWidth, minHeight, 1.25, false},
	{"smallest at 125% with the sidebar", minWidth, minHeight, 1.25, true},
	{"smallest at 200%", 1022, minHeight, 2, false},
	{"smallest at 200% with the sidebar", 1022, minHeight, 2, true},
}

// room gives the window of the rig the size, the zoom and the sidebar of c.
func (r *rig) room(c roomCase) {
	r.t.Helper()
	r.app.room.zoomTo(c.zoom)
	r.tt.Resize(c.width, c.height)
	settle(r.tt)
	if r.app.room.sideShown() != c.side {
		r.app.ToggleSidebar()
		settle(r.tt)
	}
	if w, h := r.app.MinSize(); float32(w) > c.width || float32(h) > c.height || r.app.room.sideShown() != c.side {
		r.t.Fatalf("%s: the window can not be so: it is at least %d by %d, and the sidebar shows: %v", c.name, w, h, r.app.room.sideShown())
	}
}

// pane is where the view beside the sidebar starts and ends across the
// window, inside pad points of room at each end.
func (c roomCase) pane(pad float32) (left, right float32) {
	if c.side {
		left = sidebarWidth + 1
	}
	return (left + pad) * c.zoom, c.width - pad*c.zoom
}

// shownWhole fails the test unless all of a control shows, between left and
// right.
func shownWhole(t *testing.T, what string, a ui.AccessInfo, left, right float32) {
	t.Helper()
	const slack = 0.5
	at, shown := a.UnclippedBounds, a.Bounds
	if at.W <= 0 || shown.W < at.W-slack || shown.H < at.H-slack || at.X < left-slack || at.X+at.W > right+slack {
		t.Errorf("%s stands at %v and shows %v, want all of it from %v to %v", what, at, shown, left, right)
	}
}

// apart reports whether two boxes share no point.
func apart(a, b ui.Rect) bool {
	return a.X+a.W <= b.X || b.X+b.W <= a.X || a.Y+a.H <= b.Y || b.Y+b.H <= a.Y
}

// pillNames are the names of the buttons under the search field, in order.
var pillNames = []string{"Sort by", "Updated", "Said by", "Where"}

// pillsShown are the boxes of the buttons under the search field, all of which
// show whole, inside the column and apart from each other.
func (r *rig) pillsShown(c roomCase) []ui.Rect {
	r.t.Helper()
	left, right := c.pane(inspectionPad)
	boxes := make([]ui.Rect, len(pillNames))
	for i, name := range pillNames {
		a, ok := r.tt.AccessNamed(name)
		if !ok {
			r.t.Fatalf("%s: no button is named %s", c.name, name)
		}
		shownWhole(r.t, c.name+": "+name, a, left, right)
		boxes[i] = a.Bounds
		for j, other := range boxes[:i] {
			if !apart(other, a.Bounds) {
				r.t.Errorf("%s: %s at %v covers %s at %v", c.name, name, a.Bounds, pillNames[j], other)
			}
		}
	}
	return boxes
}

// The buttons of the search that a line has no room for stand on the next, a
// folder's name longer than its button is cut there and whole in the menu, and
// the full column holds all four on one line, whatever they are set to.
func TestTheButtonsOfASearchStayInReach(t *testing.T) {
	for _, dir := range []string{"/work/customer-experience-platform-migration", "/work/" + strings.Repeat("customer_experience_platform_", 4) + "migration"} {
		list := []contract.SessionInfo{{ID: "s1", Title: "A task", Workspace: dir, UpdatedAt: time.Now().Add(-time.Hour)}}
		r := newRigListing(t, list)
		r.daemon.found = []contract.SessionFound{{Session: list[0], Count: 4}}
		r.app.OpenSearch()
		r.tt.Frame()
		r.tt.Type("chat.go")
		r.tt.Advance(searchPause)
		r.until("the search answers", func() bool { return r.shows("4 matches in messages") })
		place := r.app.spaces.places().name(dir)
		for _, c := range roomCases {
			r.room(c)
			r.app.search.setFilter(func(f *searchFilter) { *f = newSearchFilter() })
			settle(r.tt)
			if at := r.pillsShown(c); c.width >= 800*c.zoom && at[0].Y != at[3].Y {
				t.Errorf("%s: the buttons at rest stand on two lines: %v", c.name, at)
			}

			r.app.search.setFilter(func(f *searchFilter) {
				*f = searchFilter{sort: sortMatches, within: monthDays, placed: true, place: dir}
			})
			settle(r.tt)
			if at := r.pillsShown(c); c.width >= snapWidth*c.zoom && at[0].Y != at[3].Y {
				t.Errorf("%s: the wide column holds the buttons on two lines: %v", c.name, at)
			}
			r.clickNamed("Where")
			settle(r.tt)
			entry, ok := r.tt.AccessByRole(ui.RoleMenuItemRadio, place)
			if !ok || !entry.Checked {
				t.Fatalf("%s: a click on Where shows no entry of %s in use: %q", c.name, place, r.tt.Texts())
			}
			shownWhole(t, c.name+": the entry of the folder", entry, 0, c.width)
			r.tt.Key(0, ui.KeyEscape)
			settle(r.tt)
		}
	}
}

// A provider's name, what is said of it and its button stand apart whatever
// the length of the name: the words that do not fit beside the name go under
// it, and the button opens the key's field, whose own buttons show.
func TestALongProviderKeepsItsNoteAndItsButton(t *testing.T) {
	const refused = "The key could not be saved: the source answered 503."
	r, _ := newModelsRig(t)
	for _, name := range []string{
		"OpenRouter",
		"Tencent Token Plan (International)",
		"Customer Experience Platform Shared Inference Gateway (Singapore)",
		strings.Repeat("customer_experience_platform_", 4) + "gateway",
	} {
		r.app.catalog.learn(func(c contract.Catalog) contract.Catalog {
			c.Providers = []contract.ProviderInfo{{ID: "long", Name: name, Added: true}}
			return c
		})
		for _, c := range roomCases {
			r.room(c)
			left, right := c.pane(inspectionPad)
			for _, note := range []string{"No key yet", refused} {
				if note == refused {
					r.app.models.problemAt.Set("long")
					r.app.models.form.problem.Set(refused)
				}
				settle(r.tt)
				what := c.name + ": " + name + ": "
				add, ok := r.tt.AccessNamed("Add key")
				if !ok {
					t.Fatalf("%sno button adds a key: %q", what, r.tt.Texts())
				}
				shownWhole(t, what+"Add key", add, left, right)
				title, words := findIn(t, r.tt, name), findIn(t, r.tt, note)
				if title.W < 40*c.zoom || title.X < left || !apart(title, add.Bounds) {
					t.Errorf("%sthe name at %v is not legible beside the button at %v", what, title, add.Bounds)
				}
				if words.W < 40*c.zoom || !apart(words, add.Bounds) || !apart(words, title) || words.X+words.W > add.Bounds.X {
					t.Errorf("%s%q at %v is not legible beside the name at %v and the button at %v", what, note, words, title, add.Bounds)
				}
				if full := textWidth(note, sizeCaption) * c.zoom; note != refused && words.W < full-6*c.zoom {
					t.Errorf("%s%q is cut to %v of %v", what, note, words.W, full)
				}
				if name == "OpenRouter" && note != refused && c.width >= minWidth*c.zoom && words.X < title.X+title.W {
					t.Errorf("%sthe note at %v does not stand beside the short name at %v", what, words, title)
				}
			}
			r.clickNamed("Add key")
			settle(r.tt)
			if r.app.models.keyOpen.Peek() != "long" {
				t.Fatalf("%s: a click on Add key opened no field for %s", c.name, name)
			}
			for _, label := range []string{"Key", "Add", "Cancel"} {
				a, ok := r.tt.AccessNamed(label)
				if !ok {
					t.Fatalf("%s: the key's field has no %s", c.name, label)
				}
				shownWhole(t, c.name+": "+name+": "+label, a, left, right)
			}
			r.clickNamed("Cancel")
			settle(r.tt)
		}
	}
}

// The button of the folder of a new conversation ends where the composer does,
// cuts a name that is longer, and opens the panel that picks another.
func TestALongWorkspaceKeepsItsButton(t *testing.T) {
	const name = "Customer experience platform migration and shared inference gateway of 2026"
	const dir = "/Users/sam/.config/gotato/workspaces/customer"
	r := newRigSpaces(t, nil, []contract.WorkspaceInfo{{ID: "customer", Name: name, Dir: dir}})
	r.app.workspace.Set(dir)
	check := func(c roomCase, right float32) {
		t.Helper()
		left, _ := c.pane(dockPad)
		button := func() (at ui.AccessInfo) {
			// The sidebar names the Workspace too.
			for _, a := range r.tt.AccessAll() {
				if a.Role == ui.RoleButton && a.Name == name && a.UnclippedBounds.X >= left {
					at = a
				}
			}
			return at
		}
		at := button()
		shownWhole(t, c.name+": the button of the folder", at, left, right)
		if full := textWidth(name, sizeCaption) * c.zoom; c.width >= snapWidth*c.zoom && at.Bounds.W < full {
			t.Errorf("%s: the button is %v wide, less than the %v of its name, though the composer has room", c.name, at.Bounds.W, full)
		}
		r.tt.ClickAt(at.Bounds.Center())
		settle(r.tt)
		row, ok := r.tt.AccessNamed("New Workspace…")
		if !ok {
			t.Fatalf("%s: a click on the button of the folder opened no panel: %q", c.name, r.tt.Texts())
		}
		shownWhole(t, c.name+": New Workspace…", row, 0, c.width)
		r.tt.Key(0, ui.KeyEscape)
		settle(r.tt)
	}
	for _, c := range roomCases {
		r.room(c)
		_, right := c.pane(dockPad)
		check(c, right)
	}
	beside := roomCase{"smallest beside the Overview", minWidth, minHeight, 1, false}
	r.room(beside)
	r.app.ToggleOverview()
	settle(r.tt)
	check(beside, minWidth-overviewWidth-1-dockPad)
}
