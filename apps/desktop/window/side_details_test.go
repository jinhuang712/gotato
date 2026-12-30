package window

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// detailLabels are the choices of the menu of the details, from the top.
var detailLabels = []string{"Run status", "Running for", "Last updated", "Created", "Exchanges", "Context"}

// usualLabels are those that are on until the person chooses.
const usualLabels = "Run status, Running for, Last updated"

// detailsRow is what the row of the details says is chosen.
func (r *rig) detailsRow() string {
	r.t.Helper()
	row, ok := r.tt.AccessByRole(ui.RolePopUpButton, "Details")
	if !ok {
		r.t.Fatalf("the panel has no row of the details: %q", r.tt.Texts())
	}
	return row.Value
}

// clickDetail clicks a choice of the open menu of the details.
func (r *rig) clickDetail(label string) {
	r.t.Helper()
	at, ok := r.tt.AccessByRole(ui.RoleMenuItemCheckBox, label)
	if !ok {
		r.t.Fatalf("no menu offers %q: %q", label, r.tt.Texts())
	}
	r.tt.ClickAt(at.Bounds.Center())
	settle(r.tt)
}

// Prefs that say nothing show the first three details, as those of a person who
// chose before there were any do, and none is a choice of its own.
func TestThePrefsSayWhichDetailsShow(t *testing.T) {
	const usual = showStatus | showElapsed | showUpdated
	for kept, want := range map[string]sideDetail{
		"":               usual,
		"none":           0,
		"context":        showContext,
		"context,status": showStatus | showContext,
		"status,running,updated,created,exchanges,context": usual | showCreated | showExchanges | showContext,
		"status,weather": usual,
		"none,status":    usual,
	} {
		if got := (Prefs{SideDetails: kept}).sideDetails(); got != want {
			t.Errorf("%q shows %v, want %v", kept, got, want)
		}
	}
	if got := defaultPrefs().sideDetails(); got != usual {
		t.Errorf("the defaults show %v", got)
	}
}

// Each detail has an icon of its own, and a set of several or of none has no icon.
func TestEachDetailHasItsIcon(t *testing.T) {
	seen := map[*ui.SVG]sideDetail{}
	for _, d := range []sideDetail{showStatus, showElapsed, showUpdated, showCreated, showExchanges, showContext} {
		svg := d.icon()
		if other, twice := seen[svg]; svg == nil || twice {
			t.Errorf("%v has the icon %p, which %v has too", d, svg, other)
		}
		seen[svg] = d
	}
	if (showStatus|showContext).icon() != nil || sideDetail(0).icon() != nil {
		t.Error("a set of details that is not one has an icon")
	}
}

// The command reads and writes the details as names in one order, whatever the order
// they are given in, and takes back what it was given.
func TestTheCommandKeepsTheDetails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	const usual = "status,running,updated"
	wants := func(what, want string) {
		t.Helper()
		values, err := Settings(path)
		if err != nil || values["side_details"] != want {
			t.Errorf("%s: the details are %q (%v), want %q", what, values["side_details"], err, want)
		}
	}
	wants("with no file", usual)
	if err := os.WriteFile(path, []byte(`{"theme":"dark","side_sort":"name"}`), prefsLockMode); err != nil {
		t.Fatal(err)
	}
	wants("in a file from before", usual)
	for _, c := range []struct{ set, want string }{
		{"context,created,status", "status,created,context"},
		{"none", "none"},
		{"exchanges", "exchanges"},
		{"context,exchanges,created,updated,running,status", "status,running,updated,created,exchanges,context"},
	} {
		if err := Configure(path, map[string]string{"side_details": c.set}); err != nil {
			t.Fatalf("%q: %v", c.set, err)
		}
		wants("after "+c.set, c.want)
		var kept map[string]any
		if data, err := os.ReadFile(path); err != nil || json.Unmarshal(data, &kept) != nil || kept["side_details"] != c.want || kept["side_sort"] != sortName {
			t.Errorf("after %q the file keeps %v (%v)", c.set, kept, err)
		}
	}
	for _, wrong := range []string{"", "weather", "status,weather", "none,status", "status,", "Run status"} {
		if err := Configure(path, map[string]string{"theme": themeLight, "side_details": wrong}); err == nil {
			t.Errorf("the command took %q", wrong)
		}
	}
	if got := loadPrefs(path); got.Theme != themeDark || got.sideDetails() != allDetails {
		t.Errorf("a refused edit left the theme %q and the details %v", got.Theme, got.sideDetails())
	}
	if err := Configure(path, nil, "side_details"); err != nil {
		t.Fatal(err)
	}
	wants("after a reset", usual)
	if help := SettingsHelp(); !strings.Contains(help, "side_details  none, or any of status,running,updated,created,exchanges,context\n") {
		t.Errorf("the help does not list the details:\n%s", help)
	}
}

// Each click turns one detail and leaves the others and the menu as they are. The row
// counts those that are on, names the only one and says None for none.
func TestEachDetailTurnsOnItsOwn(t *testing.T) {
	r, path := sideRig(t)
	r.view()
	if got := r.detailsRow(); got != "3 selected" {
		t.Errorf("at first the row says %q", got)
	}
	r.clicks("Details")
	r.wantOffers("as the menu opens", usualLabels, detailLabels...)
	for _, c := range []struct{ click, checked, row, kept string }{
		{"Context", usualLabels + ", Context", "4 selected", "status,running,updated,context"},
		{"Running for", "Run status, Last updated, Context", "3 selected", "status,updated,context"},
		{"Run status", "Last updated, Context", "2 selected", "updated,context"},
		{"Context", "Last updated", "Last updated", "updated"},
		{"Last updated", "", "None", "none"},
		{"Created", "Created", "Created", "created"},
		{"Exchanges", "Created, Exchanges", "2 selected", "created,exchanges"},
	} {
		r.clickDetail(c.click)
		r.wantOffers("after a click on "+c.click, c.checked, detailLabels...)
		if got := r.detailsRow(); got != c.row || !r.viewOpen() || !r.tt.Focused(c.click) {
			t.Errorf("a click on %s left the row at %q, want %q, the panel open %v and the focus on it %v", c.click, got, c.row, r.viewOpen(), r.tt.Focused(c.click))
		}
		if got := loadPrefs(path).SideDetails; got != c.kept {
			t.Errorf("a click on %s keeps %q, want %q", c.click, got, c.kept)
		}
	}
	r.closePanel()
	if r.wantOffers("after Escape", ""); !r.viewOpen() || !r.tt.Focused("Details") {
		t.Errorf("Escape left the panel open %v and the focus on the row %v", r.viewOpen(), r.tt.Focused("Details"))
	}
	again := New(Config{PrefsPath: path, Home: "/Users/sam", Now: r.app.cfg.Now})
	if got := again.prefs.Peek().sideDetails(); got != showCreated|showExchanges {
		t.Errorf("a window that starts again shows %v", got)
	}
}

// The arrows, Enter and Space work the menu, which stays open with the focus where it
// is. Each Escape closes one level, and none stops a Run.
func TestTheKeysTurnTheDetails(t *testing.T) {
	r := newRig(t)
	cv := r.running()
	r.view()
	key := func(k ui.Key) {
		r.tt.Key(0, k)
		settle(r.tt)
	}
	for range 3 {
		key(ui.KeyDown)
	}
	key(ui.KeyEnter)
	if !r.tt.Focused("Run status") {
		t.Fatalf("three times Down and Enter did not open the details at the first: %q", r.tt.Texts())
	}
	wants := func(what, focus string, want sideDetail) {
		t.Helper()
		offers, _ := r.offers()
		if got := r.app.prefs.Peek().sideDetails(); got != want || !r.tt.Focused(focus) || len(offers) != len(detailLabels) {
			t.Errorf("%s: %v show, want %v, with the focus on %s %v and the menu at %q", what, got, want, focus, r.tt.Focused(focus), offers)
		}
	}
	key(ui.KeyEnter)
	wants("Enter", "Run status", showElapsed|showUpdated)
	key(ui.KeySpace)
	wants("Space", "Run status", usualDetails)
	key(ui.KeyUp)
	key(ui.KeySpace)
	wants("Up and Space", "Context", usualDetails|showContext)
	key(ui.KeyEnter)
	wants("Enter on the last", "Context", usualDetails)

	key(ui.KeyEscape)
	if r.wantOffers("after Escape", ""); !r.viewOpen() || !r.tt.Focused("Details") {
		t.Errorf("Escape left the panel open %v and the focus on the row %v", r.viewOpen(), r.tt.Focused("Details"))
	}
	key(ui.KeyEscape)
	if r.viewOpen() || !r.tt.Focused("View") || cv.stopAsked.Peek() != "" {
		t.Errorf("Escape again left the panel open %v, the focus on View %v and stopped the Run %q", r.viewOpen(), r.tt.Focused("View"), cv.stopAsked.Peek())
	}
}

// A key held down opens the menu and turns nothing in it, and turns a detail once.
func TestAKeyHeldOnTheDetailsTurnsOnce(t *testing.T) {
	for name, k := range map[string]ui.Key{"Enter": ui.KeyEnter, "Space": ui.KeySpace} {
		r, _ := sideRig(t)
		holds := func() {
			r.tt.KeyPress(0, k)
			for range 5 {
				r.tt.Advance(40 * time.Millisecond)
				r.tt.KeyRepeat(0, k)
			}
			r.tt.KeyRelease(0, k)
			settle(r.tt)
		}
		r.view()
		if err := r.tt.Focus("Details"); err != nil {
			t.Fatal(err)
		}
		holds()
		r.wantOffers(name+" held on the row", usualLabels, detailLabels...)
		holds()
		r.wantOffers(name+" held on the first", "Running for, Last updated", detailLabels...)
	}
}

// More clicks at the place of one that opened the menu, or that chose in the menu of
// another row, turn no detail. A click of its own there does what stands there.
func TestMoreClicksTurnNoDetail(t *testing.T) {
	r, _ := sideRig(t)
	r.room(roomCase{"smallest at 200%", 1022, minHeight, 2, true})
	r.view()
	at := boxOf(t, r.tt, "Details").Center()
	r.tt.ClickCount(at, 1)
	settle(r.tt)
	r.wantOffers("after a click on the row", usualLabels, detailLabels...)
	r.tt.ClickCount(at, 2)
	settle(r.tt)
	if got := r.app.prefs.Peek(); got.sideDetails() != usualDetails || !r.viewOpen() {
		t.Errorf("a double click on the row left %v and the panel open %v", got.sideDetails(), r.viewOpen())
	}
	r.closePanel()

	r, _ = sideRig(t)
	r.view()
	r.clicks("Sort by")
	at = boxOf(t, r.tt, "Last updated").Center()
	for clicks := 1; clicks <= 3; clicks++ {
		r.tt.ClickCount(at, clicks)
		r.tt.Advance(80 * time.Millisecond)
	}
	settle(r.tt)
	r.wantOffers("after more clicks on a choice over the row", "")
	r.tt.ClickAt(at)
	settle(r.tt)
	r.wantOffers("after a click of its own there", usualLabels, detailLabels...)
}

// The window and the command each keep the details that the other turned, since a click
// says what one detail is to be.
func TestADetailKeepsWhatTheCommandChose(t *testing.T) {
	r, path := sideRig(t)
	r.view()
	r.clicks("Details")
	if err := Configure(path, map[string]string{"side_details": "status,context", "side_sort": sortName}); err != nil {
		t.Fatal(err)
	}
	r.clickDetail("Exchanges")
	r.clickDetail("Run status")
	if got := loadPrefs(path); got.SideDetails != "exchanges,context" || got.SideSort != sortName {
		t.Errorf("the file keeps the details %q and sorts by %q", got.SideDetails, got.SideSort)
	}
	if got := r.app.prefs.Peek().sideDetails(); got != showElapsed|showUpdated|showExchanges {
		t.Errorf("the window shows %v", got)
	}
}

// The menu of the details stands whole beside the panel in every window, over none of
// its rows, and no word in it is cut.
func TestTheDetailsMenuStandsWholeBesideThePanel(t *testing.T) {
	r, _ := sideRig(t)
	for _, c := range roomCases {
		if !c.side {
			continue
		}
		r.room(c)
		r.view()
		r.wantWhole(c, sizeCaption, "3 selected")
		panel := r.panel().UnclippedBounds
		r.clicks("Details")
		for _, a := range r.tt.AccessAll() {
			if a.Role != ui.RoleMenuItemCheckBox {
				continue
			}
			shownWhole(t, c.name+": "+a.Name, a, 0, c.width)
			if at := a.UnclippedBounds; !aligned(at.H, menuRow*c.zoom) || at.Y < 0 || at.Y+at.H > c.height || !apart(at, panel) {
				t.Errorf("%s: %s stands at %v, and the panel at %v", c.name, a.Name, at, panel)
			}
		}
		if offers, _ := r.offers(); !slices.Equal(offers, detailLabels) {
			t.Errorf("%s: the menu offers %q", c.name, offers)
		}
		r.wantWhole(c, sizeUI, detailLabels...)
		r.closePanel()
		r.closePanel()
	}
}
