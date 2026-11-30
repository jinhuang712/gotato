package window

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Prefs kept in a file come back as they were, and nothing else is left in
// its folder.
func TestPrefsRoundTripThroughAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "window.json")
	want := Prefs{Theme: "dark", TextSize: "large", WrapCode: true}
	if err := savePrefs(path, want); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(path); got != want {
		t.Errorf("read back %+v, want %+v", got, want)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("the folder holds %d files, want only the preferences", len(entries))
	}
}

// A file that is missing, broken or holds values the window does not know
// gives the defaults.
func TestBrokenPrefsGiveTheDefaults(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"broken.json":  "{not json",
		"unknown.json": `{"theme":"sepia","text_size":"huge"}`,
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := loadPrefs(path); got != defaultPrefs() {
			t.Errorf("%s gave %+v", name, got)
		}
	}
	if got := loadPrefs(filepath.Join(dir, "missing.json")); got != defaultPrefs() {
		t.Errorf("a missing file gave %+v", got)
	}
	if got := loadPrefs(""); got != defaultPrefs() {
		t.Errorf("no file gave %+v", got)
	}
}

// New reads the Prefs, and a change on the Appearance page is kept in the
// file at once.
func TestAppearanceChangeIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	if err := savePrefs(path, Prefs{Theme: "light", TextSize: "small"}); err != nil {
		t.Fatal(err)
	}
	a := New(Config{Post: func(fn func()) { fn() }, Home: "/Users/sam", PrefsPath: path})
	if a.prefs.Theme != "light" || a.prefs.TextSize != "small" {
		t.Fatalf("New read %+v", a.prefs)
	}
	a.settingsShown, a.settingsPage = true, pageAppearance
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
	tt.ClickAt(toggle.Bounds.X+toggle.Bounds.W/2, toggle.Bounds.Y+toggle.Bounds.H/2)
	tt.Frame()
	want := Prefs{Theme: "dark", TextSize: "large", WrapCode: true}
	if a.prefs != want {
		t.Errorf("the window applies %+v, want %+v", a.prefs, want)
	}
	if got := loadPrefs(path); got != want {
		t.Errorf("the file keeps %+v, want %+v", got, want)
	}
}

// The theme the person chose wins over the system's appearance.
func TestThemeChangesWhatIsDrawn(t *testing.T) {
	ground := func(theme string, dark bool) uint8 {
		a := sampleApp()
		a.prefs.Theme = theme
		tt := ui.NewTesterWith(a.View, rigWidth, rigHeight, ui.TesterOptions{Dark: dark})
		tt.Frame()
		return tt.Image().RGBAAt(rigWidth/2, rigHeight-2).R
	}
	const bright = 128
	if got := ground("dark", false); got >= bright {
		t.Errorf("a dark theme on a light system draws a ground of %d", got)
	}
	if got := ground("light", true); got < bright {
		t.Errorf("a light theme on a dark system draws a ground of %d", got)
	}
	if got := ground("system", true); got >= bright {
		t.Errorf("the system's theme on a dark system draws a ground of %d", got)
	}
}

// The text size changes the size of the person's message and of a reply.
func TestTextSizeChangesWhatIsDrawn(t *testing.T) {
	height := func(size, text string) float32 {
		a, _ := sampleConversation(t, nil)
		a.prefs.TextSize = size
		tt := ui.NewTester(a.View, snapWidth, snapHeight)
		tt.Advance(snapSettle)
		tt.Frame()
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("%q is not drawn; the window shows %q", text, tt.Texts())
		}
		return r.H
	}
	const message = "Split chat.go so the window only draws. Keep the tests green."
	const reply = "Scrolling keeps its place while a reply streams."
	for _, text := range []string{message, reply} {
		if small, large := height("small", text), height("large", text); small >= large {
			t.Errorf("%q is %v points high in small text and %v in large", text, small, large)
		}
	}
}
