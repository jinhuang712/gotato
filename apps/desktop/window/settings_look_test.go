package window

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// New reads the Prefs, and a change on the Appearance page is kept in the
// file at once.
func TestAppearanceChangeIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	if err := savePrefs(path, Prefs{Theme: "light", TextSize: "small"}); err != nil {
		t.Fatal(err)
	}
	a := New(Config{Post: func(fn func()) { fn() }, Home: "/Users/sam", PrefsPath: path})
	if got := a.prefs.Peek(); got.Theme != "light" || got.TextSize != "small" {
		t.Fatalf("New read %+v", got)
	}
	a.settingsShown.Set(true)
	a.settingsPage.Set(pageAppearance)
	tt := ui.NewTester(a.View, rigWidth, rigHeight)
	for _, label := range []string{"Dark", "Large"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	toggle, ok := tt.AccessByRole(ui.RoleSwitch, "Wrap long code lines")
	if !ok {
		t.Fatal("the page has no switch to wrap code")
	}
	tt.ClickAt(ui.Point{X: toggle.Bounds.X + toggle.Bounds.W/2, Y: toggle.Bounds.Y + toggle.Bounds.H/2})
	want := Prefs{Theme: "dark", TextSize: "large", WrapCode: true, SuggestSize: true}
	if got := a.prefs.Peek(); !reflect.DeepEqual(got, want) {
		t.Errorf("the window applies %+v, want %+v", got, want)
	}
	if got := loadPrefs(path); !reflect.DeepEqual(got, want) {
		t.Errorf("the file keeps %+v, want %+v", got, want)
	}
}

// Every key of a shortcut is drawn on a cap of its own.
func TestShortcutsDrawOneCapPerKey(t *testing.T) {
	a := sampleApp()
	a.settingsShown.Set(true)
	a.settingsPage.Set(pageShortcuts)
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	tt.Frame()
	for _, key := range []string{"⌘", "N", "⇧", "↩", "esc"} {
		if !slices.Contains(tt.Texts(), key) {
			t.Errorf("no cap shows %q: %q", key, tt.Texts())
		}
	}
	if slices.Contains(tt.Texts(), "⌘N") {
		t.Errorf("two keys share one cap")
	}
}
