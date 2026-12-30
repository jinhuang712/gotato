package window

import (
	"fmt"
	"image"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"
)

// filterWords are the filters of the view, each with the word that names it on the
// View button.
var filterWords = []struct{ filter, word string }{
	{showRunning, "Running"}, {showWeek, "7 days"}, {showMonth, "30 days"},
}

// Where the parts of Search's row stand at 100%, in points from the left.
const (
	searchLabelX = 41
	splitX       = 118
	viewLeftX    = 126.5
	viewIconX    = 144
	viewLabelX   = 159.5
	viewRightX   = sidebarWidth - sidePad
	crossLeftX   = viewRightX - filterCrossWidth
)

// showOnly puts a filter on, or takes it off, and lets the window come to rest.
func (r *rig) showOnly(filter string) {
	r.app.prefs.change(func(p *Prefs) { p.SideShow = filter })
	settle(r.tt)
}

// named is what a screen reader reads of the control of this name, which has to show.
func (r *rig) named(name string) ui.AccessInfo {
	r.t.Helper()
	at, ok := r.tt.AccessNamed(name)
	if !ok {
		r.t.Fatalf("no control is named %q: %q", name, r.tt.Texts())
	}
	return at
}

// clickIn clicks x points from the left of the window, in the row of Search.
func (r *rig) clickIn(c roomCase, x float32) {
	r.t.Helper()
	r.tt.ClickAt(ui.Point{X: x * c.zoom, Y: r.named("Search").Bounds.Center().Y})
	settle(r.tt)
}

// New conversation has a row of its own. Search and View share the next one in equal
// parts, and a filter moves neither them nor the word of View, at any zoom. Every
// word shows whole and ends before the cross.
func TestSearchAndViewShareARowInEqualParts(t *testing.T) {
	r, _ := sideRig(t)
	// No filter hides a conversation that runs, so the list starts with it.
	sessions := sideList()
	sessions[0].Running = true
	r.app.convs.sessions.hear(sessions)
	for _, c := range roomCases {
		if !c.side {
			continue
		}
		r.room(c)
		r.showOnly(showAll)
		r.wantBox(c, "New conversation", sidePad, viewRightX)
		r.wantBox(c, "Search", sidePad, splitX-gapLoose-0.5)
		r.wantBox(c, "View", viewLeftX, viewRightX)
		r.wantWordAt(c, "Search", searchLabelX)
		fresh, still := r.named("New conversation").Bounds, r.sideTops()
		if gap := still[0].Y - fresh.Y - fresh.H; !aligned(gap, sideRowGap*c.zoom) {
			t.Errorf("%s: the rows are %v apart, want %v", c.name, gap, sideRowGap*c.zoom)
		}
		for _, f := range filterWords {
			r.showOnly(f.filter)
			if now := r.sideTops(); now != still {
				t.Errorf("%s: %q moved Search, View and the list from %v to %v", c.name, f.word, still, now)
			}
			r.wantWordAt(c, f.word, viewLabelX)
			r.wantBox(c, "Clear filter: "+f.word, crossLeftX, viewRightX)
			if word := boxOf(t, r.tt, f.word); !apart(word, r.named("Clear filter: "+f.word).Bounds) {
				t.Errorf("%s: the cross runs into %q at %v", c.name, f.word, word)
			}
		}
	}
}

// sideTops are the boxes of Search, of View and of the first conversation.
func (r *rig) sideTops() [3]ui.Rect {
	r.t.Helper()
	return [3]ui.Rect{r.named("Search").Bounds, r.named("View").Bounds, boxOf(r.t, r.tt, "Zebra")}
}

// wantBox fails the test when a control does not reach from left to right, in points
// at 100%, with the height of a row.
func (r *rig) wantBox(c roomCase, name string, left, right float32) {
	r.t.Helper()
	at := r.named(name)
	shownWhole(r.t, c.name+": "+name, at, left*c.zoom-1, right*c.zoom+1)
	if b := at.Bounds; !aligned(b.X, left*c.zoom) || !aligned(b.X+b.W, right*c.zoom) || !aligned(b.H, rowHeight*c.zoom) {
		r.t.Errorf("%s: %s stands at %v, want it from %v to %v", c.name, name, b, left*c.zoom, right*c.zoom)
	}
}

// wantWordAt fails the test when a word is cut or does not start x points from the left.
func (r *rig) wantWordAt(c roomCase, word string, x float32) {
	r.t.Helper()
	r.wantWhole(c, sizeUI, word)
	if at := boxOf(r.t, r.tt, word); !aligned(at.X, x*c.zoom) {
		r.t.Errorf("%s: %q starts at %v, want %v", c.name, word, at.X, x*c.zoom)
	}
}

// A short line parts Search from View, and a filter changes nothing left of View.
func TestAShortLinePartsSearchFromView(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt := ui.NewTesterWith(sideApp(sideSample(), Prefs{}).View, rigWidth, rigHeight, ui.TesterOptions{Dark: dark})
		settle(tt)
		search, ok := tt.AccessNamed("Search")
		if !ok {
			t.Fatalf("no Search: %q", tt.Texts())
		}
		img, middle := tt.Image(), int(search.Bounds.Center().Y)
		ground := img.At(splitX-4, middle)
		if ground != img.At(splitX+4, middle) || !lineAt(img, middle, ground) {
			t.Errorf("dark %v: no line stands %d points from the left", dark, splitX)
		}
		for _, y := range []int{middle - viewSplitHeight/2 - 2, middle + viewSplitHeight/2 + 2} {
			if lineAt(img, y, ground) {
				t.Errorf("dark %v: the line reaches %d, from its middle at %d", dark, y, middle)
			}
		}
	}

	r, _ := sideRig(t)
	left := func() *image.RGBA {
		at := r.named("Search").Bounds
		row := rows(r.tt, at.Y, at.Y+at.H)
		cut := image.NewRGBA(image.Rect(0, 0, int(float32(row.Bounds().Dx())*viewLeftX/rigWidth), row.Bounds().Dy()))
		draw.Draw(cut, cut.Bounds(), row, image.Point{}, draw.Src)
		return cut
	}
	before := left()
	for _, f := range filterWords {
		if r.showOnly(f.filter); !same(before, left()) {
			t.Errorf("%q changes what stands left of View", f.word)
		}
	}
}

// lineAt reports whether the line between Search and View crosses this row of pixels.
func lineAt(img image.Image, y int, ground any) bool {
	return img.At(splitX-1, y) != ground || img.At(splitX, y) != ground
}

// viewStands is what a click or a key on the View control leaves: whether the panel
// shows, the filter in the file, and whether View has the focus.
type viewStands struct {
	panel   bool
	filter  string
	focused bool
}

// cleared is the View control after its filter ended.
var cleared = viewStands{filter: showAll, focused: true}

// wantView fails the test when the View control does not stand so.
func (r *rig) wantView(what, path string, want viewStands) {
	r.t.Helper()
	if got := (viewStands{r.viewOpen(), loadPrefs(path).SideShow, r.tt.Focused("View")}); got != want {
		r.t.Errorf("%s left %+v, want %+v", what, got, want)
	}
}

// Every point of View but the cross opens the panel, and every point of the cross
// ends the filter and opens nothing. With no filter the whole of View opens the panel,
// and the room between Search and View does nothing.
func TestTheTargetsOfTheViewControl(t *testing.T) {
	r, path := sideRig(t)
	for _, c := range []roomCase{{"100%", rigWidth, rigHeight, 1, true}, {"200%", 2 * snapWidth, 2 * snapHeight, 2, true}} {
		r.room(c)
		for _, f := range filterWords {
			for _, x := range []float32{viewLeftX + 1.5, viewIconX, viewLabelX + 5, crossLeftX - 1} {
				what := fmt.Sprintf("%s: a click at %v under %q", c.name, x, f.word)
				r.showOnly(f.filter)
				r.clickIn(c, x)
				r.wantView(what, path, viewStands{panel: true, filter: f.filter})
				r.clickIn(c, x)
				r.wantView(what+", twice,", path, viewStands{filter: f.filter, focused: true})
			}
			for _, x := range []float32{crossLeftX + 1, viewRightX - filterCrossWidth/2, viewRightX - 1} {
				r.showOnly(f.filter)
				r.clickIn(c, x)
				r.wantView(fmt.Sprintf("%s: a click at %v on the cross of %q", c.name, x, f.word), path, cleared)
			}
		}
		if r.clickIn(c, splitX); r.viewOpen() || r.app.panes.shown() != paneBody {
			t.Errorf("%s: a click on the line opened the panel %v or the pane %v", c.name, r.viewOpen(), r.app.panes.shown())
		}
		r.clickIn(c, viewRightX-1)
		r.wantView(c.name+": a click at the end of View with no filter", path, viewStands{panel: true, filter: showAll})
		r.closePanel()
	}
}

// The panel stays where it is as a filter comes and goes in it. A click on the cross
// while the panel shows closes it and ends the filter.
func TestTheFilterLeavesTheOpenPanelInPlace(t *testing.T) {
	r, path := sideRig(t)
	r.view()
	at := r.panel().Bounds
	for _, choice := range []string{"Last 7 days", "All conversations", "Last 30 days"} {
		if r.view(choice); r.panel().Bounds != at {
			t.Errorf("%q moved the panel from %v to %v", choice, at, r.panel().Bounds)
		}
	}
	r.clicks("Clear filter: 30 days")
	r.wantView("the cross", path, cleared)
}

// A screen reader hears View with the filter as its value and whether the panel
// shows, and the cross as a button of its own. Tab goes from Search over View to it,
// and Space on it ends the filter.
func TestTheViewControlForAssistiveTechnology(t *testing.T) {
	r, path := sideRig(t)
	if view := r.named("View"); view.Role != ui.RoleButton || view.Value != "" || view.Expanded {
		t.Errorf("at rest View reads as %+v", view)
	}
	for _, f := range filterWords {
		r.showOnly(f.filter)
		if view, cross := r.named("View"), r.named("Clear filter: "+f.word); view.Value != f.word || cross.Role != ui.RoleButton {
			t.Errorf("under %q View has the value %q, and the cross the role %v", f.word, view.Value, cross.Role)
		}
	}
	if r.clicks("View"); !r.named("View").Expanded {
		t.Error("View does not say that its panel shows")
	}
	r.closePanel()
	if err := r.tt.Focus("Search"); err != nil {
		t.Fatal(err)
	}
	for _, next := range []string{"View", "Clear filter: 30 days"} {
		if r.tt.Key(0, ui.KeyTab); !r.tt.Focused(next) {
			t.Errorf("Tab does not go on to %q", next)
		}
	}
	r.tt.Key(0, ui.KeySpace)
	settle(r.tt)
	r.wantView("Space on the cross", path, cleared)
}
