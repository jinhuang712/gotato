package window

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The parts of the panel of the view the tests look for.
const (
	viewPanelName = "Conversation view"
	idleFirst     = "Idle conversations shrink first."
	alreadyLeast  = "Minimal is already one line."
)

// viewRows are the titles of the rows of the panel that open a menu, from the top.
var viewRows = []string{"Show", "Group by", "Sort by", "Details", "Size"}

// panel is the panel of the view, which has to show.
func (r *rig) panel() ui.AccessInfo {
	r.t.Helper()
	at, ok := r.tt.AccessNamed(viewPanelName)
	if !ok {
		r.t.Fatalf("no panel of the view shows: %q", r.tt.Texts())
	}
	return at
}

// offers are the choices of the menu that shows over the panel, and those with a
// check mark: one, or in the menu of the details any number.
func (r *rig) offers() (labels []string, checked string) {
	var on []string
	for _, a := range r.tt.AccessAll() {
		if a.Role != ui.RoleMenuItemRadio && a.Role != ui.RoleMenuItemCheckBox {
			continue
		}
		labels = append(labels, a.Name)
		if a.Checked {
			on = append(on, a.Name)
		}
	}
	return labels, strings.Join(on, ", ")
}

// wantOffers fails the test when the menu over the panel is not this one. A menu
// of no choices is one that is shut.
func (r *rig) wantOffers(what, checked string, want ...string) {
	r.t.Helper()
	if got, on := r.offers(); !slices.Equal(got, want) || on != checked {
		r.t.Errorf("%s: the menu offers %q with %q checked, want %q with %q", what, got, on, want, checked)
	}
}

// Each row says what is chosen and opens a menu of its own, with a check mark at
// the choice in use. Choosing is kept at once and closes that menu alone; a click
// on the row again, or on another row, closes it too, and one outside closes all.
func TestEachRowOfTheViewOpensItsMenu(t *testing.T) {
	r, path := sideRig(t)
	r.view()
	r.wantOffers("as the panel opens", "")
	for _, c := range []struct {
		row, checked string
		offers       []string
	}{
		{"Show", "All conversations", []string{"All conversations", "Running", "Last 7 days", "Last 30 days"}},
		{"Group by", "Folder", []string{"Folder", "Date", "No grouping"}},
		{"Sort by", "Last updated", []string{"Last updated", "Date created", "Name"}},
		{"Details", usualLabels, detailLabels},
		{"Size", "Full", []string{"Full", "Compact", "Minimal"}},
	} {
		// The menu of the row before is still open, and leaves the icons in view.
		row, _ := r.tt.AccessNamed(c.row)
		r.tt.ClickAt(ui.Point{X: row.Bounds.X + menuPad + viewIcon/2, Y: row.Bounds.Center().Y})
		settle(r.tt)
		r.wantOffers(c.row, c.checked, c.offers...)
	}
	r.clicks("Size")
	r.wantOffers("after a second click on its row", "")

	r.clicks("Group by")
	r.clicks("Date")
	r.wantOffers("after a choice", "")
	if row, _ := r.tt.AccessNamed("Group by"); !r.viewOpen() || row.Value != "Date" || loadPrefs(path).SideGroup != groupDate {
		t.Errorf("a choice left the panel open %v, the row at %q and %q in the file", r.viewOpen(), row.Value, loadPrefs(path).SideGroup)
	}
	r.clicks("Sort by")
	r.tt.ClickAt(ui.Point{X: rigWidth - 100, Y: rigHeight / 2})
	settle(r.tt)
	if r.wantOffers("after a click outside", ""); r.viewOpen() {
		t.Error("a click outside left the panel open")
	}
	r.view()
	r.clicks("Show")
	r.clicks("View")
	if r.wantOffers("after a click on View", ""); r.viewOpen() {
		t.Error("a click on View left the panel open")
	}
}

// A row says All where the menu says All conversations, and every other choice in
// its own words.
func TestTheRowsOfTheViewSayWhatIsChosen(t *testing.T) {
	r, _ := sideRig(t)
	r.view()
	values := func() (got []string) {
		for _, name := range viewRows {
			row, _ := r.tt.AccessNamed(name)
			got = append(got, row.Value)
		}
		return got
	}
	if got, want := values(), []string{"All", "Folder", "Last updated", "3 selected", "Full"}; !slices.Equal(got, want) {
		t.Errorf("at first the rows say %q, want %q", got, want)
	}
	r.view("Last 30 days", "No grouping", "Date created", "Minimal")
	if got, want := values(), []string{"Last 30 days", "No grouping", "Date created", "3 selected", "Minimal"}; !slices.Equal(got, want) {
		t.Errorf("after the choices the rows say %q, want %q", got, want)
	}
}

// The arrows and Enter work the panel and its menus. Escape closes a menu, then
// the panel, and gives the focus back, and it stops no Run meanwhile.
func TestTheKeysWorkTheView(t *testing.T) {
	for name, escape := range map[string]ui.KeyShortcut{"Escape": {Key: ui.KeyEscape}, "CmdOrCtrl+G": {Mods: ui.Cmd, Key: ui.KeyG}} {
		r := keymapRig(t, map[string]string{"escape": name})
		cv := r.running()
		key := func(k ui.Key) {
			r.tt.Key(0, k)
			settle(r.tt)
		}
		leave := func() {
			r.tt.Key(escape.Mods, escape.Key)
			settle(r.tt)
		}
		if err := r.tt.Focus("View"); err != nil {
			t.Fatal(err)
		}
		key(ui.KeyEnter)
		if !r.viewOpen() || !r.tt.Focused("Show") {
			t.Fatalf("%s: Enter on View did not open the panel with the focus on its first row", name)
		}
		key(ui.KeyDown)
		key(ui.KeyEnter)
		if !r.tt.Focused("Folder") {
			t.Errorf("%s: the menu does not open with the focus on the choice in use", name)
		}
		key(ui.KeyDown)
		key(ui.KeyEnter)
		if got := viewGroup.value(r.app.prefs.Peek()); got != groupDate || !r.viewOpen() || !r.tt.Focused("Group by") {
			t.Errorf("%s: the keys chose %q, and left the panel open %v with the focus on its row %v", name, got, r.viewOpen(), r.tt.Focused("Group by"))
		}
		key(ui.KeyUp)
		key(ui.KeyUp)
		key(ui.KeySpace)
		if !r.app.prefs.Peek().SideFit {
			t.Errorf("%s: Up from the first row and Space did not turn the switch at the foot", name)
		}
		key(ui.KeyUp)
		key(ui.KeyEnter)
		r.wantOffers(name+": the menu of the size", "Full", "Full", "Compact", "Minimal")
		leave()
		if r.wantOffers(name+": after leaving the menu", ""); !r.viewOpen() || !r.tt.Focused("Max size") {
			t.Errorf("%s: leaving the menu left the panel open %v with the focus on its row %v", name, r.viewOpen(), r.tt.Focused("Max size"))
		}
		leave()
		if r.viewOpen() || !r.tt.Focused("View") {
			t.Errorf("%s: leaving the panel left it open %v with the focus on View %v", name, r.viewOpen(), r.tt.Focused("View"))
		}
		if cv.stopAsked.Peek() != "" {
			t.Errorf("%s: leaving the view stopped the Run", name)
		}
		leave()
		if cv.stopAsked.Peek() == "" {
			t.Errorf("%s: with the view shut the key does not stop the Run", name)
		}
	}
}

// Escape held down closes what is open and goes no further: the Run goes on until
// it is pressed again.
func TestEscapeHeldOverTheViewStopsNoRun(t *testing.T) {
	r := newRig(t)
	cv := r.running()
	r.view()
	r.clicks("Sort by")
	r.tt.KeyPress(0, ui.KeyEscape)
	for range 4 {
		settle(r.tt)
		r.tt.KeyRepeat(0, ui.KeyEscape)
	}
	r.tt.KeyRelease(0, ui.KeyEscape)
	settle(r.tt)
	if r.viewOpen() || cv.stopAsked.Peek() != "" {
		t.Errorf("Escape held down left the panel open %v and stopped the Run %q", r.viewOpen(), cv.stopAsked.Peek())
	}
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if cv.stopAsked.Peek() == "" {
		t.Error("Escape pressed again does not stop the Run")
	}
}

// Holding the close key must not take Search along with the two popup layers.
func TestHoldingEscapeOverViewKeepsSearch(t *testing.T) {
	r := keymapRig(t, map[string]string{"escape": "CmdOrCtrl+G"})
	r.app.OpenSearch()
	settle(r.tt)
	r.view()
	r.clicks("Group by")
	r.tt.KeyPress(ui.Cmd, ui.KeyG)
	for range 4 {
		settle(r.tt)
		r.tt.KeyRepeat(ui.Cmd, ui.KeyG)
	}
	r.tt.KeyRelease(ui.Cmd, ui.KeyG)
	settle(r.tt)
	if r.viewOpen() || r.app.panes.shown() != paneSearch {
		t.Fatal("holding the close key should dismiss View and leave Search open")
	}
	r.tt.Key(ui.Cmd, ui.KeyG)
	settle(r.tt)
	if r.app.panes.shown() != paneBody {
		t.Fatal("the next press should close Search")
	}
}

// The panel stands right of the sidebar, its top at the top of the button, or as
// far up as it needs to stand whole in a low window. Its menus stand whole too, and
// no text in either is cut, at any zoom.
func TestTheViewPanelHasRoomForItsWords(t *testing.T) {
	r, _ := sideRig(t)
	for _, c := range roomCases {
		if !c.side {
			continue
		}
		r.room(c)
		r.view("Last 30 days", "No grouping", "Last updated", "Compact")
		button, _ := r.tt.AccessNamed("View")
		at := r.panel()
		shownWhole(t, c.name+": the panel", at, (sidebarWidth+panelGap)*c.zoom, c.width)
		box, end := at.UnclippedBounds, c.height-panelGap/2*c.zoom
		if want := float32(sidebarWidth+panelGap) * c.zoom; !aligned(box.X, want) || !aligned(box.W, 240*c.zoom) || !aligned(box.H, 230*c.zoom) {
			t.Errorf("%s: the panel stands at %v, want 240 by 230 points from %v", c.name, box, want)
		}
		if want := min(button.UnclippedBounds.Y, end-box.H); !aligned(box.Y, want) {
			t.Errorf("%s: the top of the panel is at %v, want %v", c.name, box.Y, want)
		}
		r.wantWhole(c, sizeCaption, "Last 30 days", "No grouping", "Last updated", "Compact", idleFirst)
		r.wantWhole(c, sizeUI, "Shrink to fit")
		r.wantWhole(c, sizeUI, viewRows...)
		for _, row := range viewRows {
			r.clicks(row)
			offers, _ := r.offers()
			for _, choice := range r.tt.AccessAll() {
				if choice.Role == ui.RoleMenuItemRadio {
					shownWhole(t, c.name+": "+choice.Name, choice, 0, c.width)
				}
			}
			r.wantWhole(c, sizeUI, offers...)
			r.clicks(row)
		}
		r.view("Minimal")
		r.wantWhole(c, sizeCaption, alreadyLeast)
		r.closePanel()
	}
}

// aligned reports whether two places are the same but for how pixels round them.
func aligned(a, b float32) bool { return math.Abs(float64(a-b)) <= 1 }

// wantWhole fails the test when one of these texts, on the top layer that has it,
// is narrower than its words or leaves the window.
func (r *rig) wantWhole(c roomCase, size float32, texts ...string) {
	r.t.Helper()
	for _, text := range texts {
		at := boxOf(r.t, r.tt, text)
		if full := textWidth(text, size) * c.zoom; at.W < full-c.zoom || at.X+at.W > c.width || at.Y < 0 || at.Y+at.H > c.height {
			r.t.Errorf("%s: %q stands at %v, and its words are %v wide", c.name, text, at, full)
		}
	}
}

// While shrink to fit is on, the size is the largest a card gets, and the row says
// so. The whole row of the switch turns it, and the line under it says what
// shrinks, or that nothing is left to.
func TestTheViewSaysWhatShrinkToFitDoes(t *testing.T) {
	r, path := sideRig(t)
	r.view()
	if !r.tt.HasExactText("Size") || !r.tt.HasExactText(idleFirst) {
		t.Errorf("with the switch off the panel shows %q", r.tt.Texts())
	}
	at := boxOf(t, r.tt, idleFirst)
	r.tt.ClickAt(ui.Point{X: at.X + 2, Y: at.Y - 10})
	settle(r.tt)
	if on, _ := r.tt.AccessByRole(ui.RoleSwitch, "Shrink to fit"); !loadPrefs(path).SideFit || !on.Checked {
		t.Errorf("a click at the start of the row left the switch %v, and %v in the file", on.Checked, loadPrefs(path).SideFit)
	}
	if !r.tt.HasExactText("Max size") || r.tt.HasExactText("Size") {
		t.Errorf("with the switch on the panel shows %q", r.tt.Texts())
	}
	r.view("Minimal")
	if !r.tt.HasExactText(alreadyLeast) || r.tt.HasExactText(idleFirst) {
		t.Errorf("at the least size the panel shows %q", r.tt.Texts())
	}
	r.view("Shrink to fit")
	if !r.tt.HasExactText("Size") || loadPrefs(path).SideFit {
		t.Errorf("with the switch off again the panel shows %q", r.tt.Texts())
	}
}

// A filter names itself in a pill beside Search. The pill and the line at the foot
// of the list both end the filter in one click, or by the keyboard, open no search,
// and hand the focus to View.
func TestTheFilterEndsInOneClick(t *testing.T) {
	r, path := sideRig(t)
	click := func(label string) func() { return func() { r.clicks(label) } }
	enter := func(label string) func() {
		return func() {
			if err := r.tt.Focus(label); err != nil {
				t.Fatal(err)
			}
			r.tt.Key(0, ui.KeyEnter)
			settle(r.tt)
		}
	}
	for _, c := range []struct {
		filter, pill string
		clear        func()
	}{
		{"Running", "Running", click("Clear filter: Running")},
		{"Last 7 days", "7 days", click("Clear filter: 7 days")},
		{"Last 30 days", "30 days", enter("Clear filter: 30 days")},
		{"Last 7 days", "7 days", click("1 not shown")},
		{"Last 7 days", "7 days", enter("1 not shown")},
		{"Last 7 days", "7 days", click("Show all")},
	} {
		if r.shows("not shown") {
			t.Fatalf("the list is filtered before %q is chosen: %q", c.filter, r.tt.Texts())
		}
		r.view(c.filter)
		r.closePanel()
		pill, ok := r.tt.AccessNamed("Clear filter: " + c.pill)
		search, _ := r.tt.AccessNamed("Search")
		if !ok || !r.tt.HasExactText(c.pill) || !r.tt.HasExactText("Show all") {
			t.Fatalf("no pill says %q, or no line Show all: %q", c.pill, r.tt.Texts())
		}
		if a, b := search.Bounds, pill.Bounds; !apart(a, b) || b.X < a.X || !aligned(a.Y+a.H/2, b.Y+b.H/2) || !aligned(b.X+b.W, sidebarWidth-sidePad) {
			t.Errorf("the pill %q stands at %v, and Search at %v", c.pill, b, a)
		}
		c.clear()
		if _, still := r.tt.AccessNamed("Clear filter: " + c.pill); still || r.shows("not shown") || loadPrefs(path).SideShow != showAll {
			t.Errorf("%q was not cleared: the file keeps %q", c.filter, loadPrefs(path).SideShow)
		}
		if r.app.panes.shown() != paneBody || !r.tt.Focused("View") {
			t.Errorf("clearing %q showed the pane %v and left the focus on View %v", c.filter, r.app.panes.shown(), r.tt.Focused("View"))
		}
	}
}

// The second click of a double click goes with the first, though what the first was on
// is gone: it reaches neither what stands there now nor the focus. A click of its own
// at the same place does.
func TestADoubleClickOnTheViewEndsWithItsFirst(t *testing.T) {
	for _, c := range []struct{ row, choice, focus string }{
		{"", "Clear filter: 7 days", "View"},
		{"", "1 not shown", "View"},
		{"Show", "Running", "Show"},
		{"Group by", "Date", "Group by"},
		{"Group by", "No grouping", "Group by"},
		{"Sort by", "Date created", "Sort by"},
		{"Sort by", "Name", "Sort by"},
		{"Size", "Full", "Size"},
		{"Size", "Minimal", "Size"},
	} {
		r, _ := sideRig(t)
		r.view()
		if c.row != "" {
			r.clicks(c.row)
		} else {
			r.view("Last 7 days")
			r.closePanel()
		}
		at := boxOf(t, r.tt, c.choice).Center()
		r.tt.ClickCount(at, 1)
		chosen := r.app.prefs.Peek()
		for clicks := 2; clicks <= 3; clicks++ {
			r.tt.Advance(80 * time.Millisecond)
			r.tt.ClickCount(at, clicks)
		}
		settle(r.tt)
		now := r.app.prefs.Peek()
		if offers, _ := r.offers(); len(offers) != 0 || r.viewOpen() != (c.row != "") || !r.tt.Focused(c.focus) {
			t.Errorf("%s: more clicks left the menu %q, the panel open %v and the focus on %q %v", c.choice, offers, r.viewOpen(), c.focus, r.tt.Focused(c.focus))
		}
		if now.SideFit || viewShow.value(now) != viewShow.value(chosen) || len(now.Folded) != 0 || r.app.panes.shown() != paneBody || r.app.convs.selected.Peek() != "" {
			t.Errorf("%s: more clicks went on to the window: %+v, the pane %v and %q open", c.choice, now, r.app.panes.shown(), r.app.convs.selected.Peek())
		}
		r.tt.ClickAt(at)
		settle(r.tt)
		switch c.choice {
		case "Clear filter: 7 days":
			if r.app.panes.shown() != paneSearch {
				t.Error("a click of its own where the pill was does not open Search")
			}
		case "Name":
			if !r.app.prefs.Peek().SideFit {
				t.Error("a click of its own on the switch does not turn it")
			}
		}
	}
}

// Enter held down clicks once: it opens nothing again that it closed, and chooses
// nothing in what it opened.
func TestEnterHeldOnTheViewClicksOnce(t *testing.T) {
	r, _ := sideRig(t)
	holds := func(label string) {
		t.Helper()
		if label != "" {
			if err := r.tt.Focus(label); err != nil {
				t.Fatal(err)
			}
		}
		r.tt.KeyPress(0, ui.KeyEnter)
		for range 5 {
			r.tt.Advance(40 * time.Millisecond)
			r.tt.KeyRepeat(0, ui.KeyEnter)
		}
		r.tt.KeyRelease(0, ui.KeyEnter)
		settle(r.tt)
	}
	for _, label := range []string{"Clear filter: 7 days", "1 not shown"} {
		r.view("Last 7 days")
		r.closePanel()
		if holds(label); r.viewOpen() || !r.tt.Focused("View") || viewShow.value(r.app.prefs.Peek()) != showAll {
			t.Errorf("Enter held on %q left the panel open %v and the focus on View %v", label, r.viewOpen(), r.tt.Focused("View"))
		}
	}
	// View has the focus, and its tooltip its name.
	if holds(""); !r.viewOpen() || !r.tt.Focused("Show") {
		t.Errorf("Enter held on View left the panel open %v", r.viewOpen())
	}
	r.wantOffers("after Enter was held on View", "")
	holds("Sort by")
	r.wantOffers("after Enter was held on a row", "Last updated", "Last updated", "Date created", "Name")
	r.tt.Key(0, ui.KeyDown)
	holds("")
	if r.wantOffers("after Enter was held on a choice", ""); viewSort.value(r.app.prefs.Peek()) != sortCreated || !r.tt.Focused("Sort by") {
		t.Errorf("Enter held on a choice sorts by %q", viewSort.value(r.app.prefs.Peek()))
	}
	if holds("Shrink to fit"); !r.app.prefs.Peek().SideFit {
		t.Error("Enter held on the switch turned it more than once")
	}
}
