package window

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Each action of a row opens or reveals the path of that row.
func TestSettingsActionsOpenTheirPaths(t *testing.T) {
	// nth is which of the buttons of the label, from the top.
	cases := []struct {
		page                 settingsPage
		label                string
		nth                  int
		wantOpen, wantReveal string
	}{
		{pageAbout, "Open", 0, "/Users/sam/.gotato/sessions", ""},
		{pageAbout, "Open", 1, "/Users/sam/.gotato/logs", ""},
		{pageAbout, "Open", 2, "/Users/sam/.config/gotato", ""},
	}
	for _, tc := range cases {
		var opened, revealed []string
		a := settingsApp(tc.page, &opened, &revealed)
		tt := ui.NewTester(a.View, snapWidth, snapHeight)
		tt.Frame()
		if !clickNth(tt, tc.label, tc.nth) {
			t.Fatalf("%s on %s: no button %d of the label in %q", tc.label, settingsPages[tc.page].name, tc.nth, tt.Texts())
		}
		tt.Frame()
		if got := strings.Join(opened, ","); got != tc.wantOpen {
			t.Errorf("%s on %s opened %q, want %q", tc.label, settingsPages[tc.page].name, got, tc.wantOpen)
		}
		if got := strings.Join(revealed, ","); got != tc.wantReveal {
			t.Errorf("%s on %s revealed %q, want %q", tc.label, settingsPages[tc.page].name, got, tc.wantReveal)
		}
	}
}

// The Models page's menu opens the files the page writes.
func TestTheModelsMenuOpensItsFiles(t *testing.T) {
	var opened []string
	a := settingsApp(pageModels, &opened, new([]string))
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	tt.Frame()
	for _, key := range []ui.Key{ui.KeyM, ui.KeyK} {
		if err := tt.Click("More"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Key(0, key)
		tt.Frame()
	}
	if want := []string{"/Users/sam/.config/gotato/models.json", "/Users/sam/.config/gotato/env"}; !slices.Equal(opened, want) {
		t.Errorf("the menu opened %q, want %q", opened, want)
	}
}

// With no way to open a path, no row offers to.
func TestSettingsHideActionsItCannotDo(t *testing.T) {
	a := settingsApp(pageAbout, new([]string), new([]string))
	a.opener.open, a.opener.reveal = nil, nil
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	tt.Frame()
	if !slices.Contains(tt.Texts(), "Logs") {
		t.Fatalf("the About page is not open: %q", tt.Texts())
	}
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == "Open" {
			t.Errorf("the page offers an action it cannot do: %q", n.Name)
		}
	}
}

// clickNth clicks the nth button named label, from the top, and says
// whether there is one.
func clickNth(tt *ui.Tester, label string, nth int) bool {
	for _, n := range tt.AccessAll() {
		if n.Role != ui.RoleButton || n.Name != label {
			continue
		}
		if nth == 0 {
			tt.ClickAt(ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2})
			return true
		}
		nth--
	}
	return false
}
