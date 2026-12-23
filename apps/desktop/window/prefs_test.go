package window

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Prefs kept in a file come back as they were, and nothing else is left in
// its folder.
func TestPrefsRoundTripThroughAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "window.json")
	want := Prefs{Theme: "dark", TextSize: "large", Detail: "verbose", Zoom: 1.25, WrapCode: true, SizesPutAway: []string{"anthropic/claude-opus-5-5"}}
	if err := savePrefs(path, want); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(path); !reflect.DeepEqual(got, want) {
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

// Preferences that are a link stay one, and the file it leads to holds what
// was saved, whether the window or the command wrote it.
func TestPrefsAreWrittenThroughALink(t *testing.T) {
	real := filepath.Join(t.TempDir(), "kept.json")
	if err := os.WriteFile(real, []byte("{}"), prefsLockMode); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "window.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := savePrefs(link, Prefs{Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(real).Theme; got != "dark" {
		t.Errorf("the file the link leads to holds the theme %q", got)
	}
	if err := updatePrefs(link, func(p *Prefs) error { p.Theme = "light"; return nil }); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(real).Theme; got != "light" {
		t.Errorf("the file the link leads to holds the theme %q", got)
	}
	if target, err := os.Readlink(link); err != nil || target != real {
		t.Errorf("the link leads to %q: %v", target, err)
	}
}

// A file that is missing, broken or holds values the window does not know
// gives the defaults.
func TestBrokenPrefsGiveTheDefaults(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"broken.json":  "{not json",
		"unknown.json": `{"theme":"sepia","text_size":"huge","zoom":1.3}`,
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := loadPrefs(path); !reflect.DeepEqual(got, defaultPrefs()) {
			t.Errorf("%s gave %+v", name, got)
		}
	}
	if got := loadPrefs(filepath.Join(dir, "missing.json")); !reflect.DeepEqual(got, defaultPrefs()) {
		t.Errorf("a missing file gave %+v", got)
	}
	if got := loadPrefs(""); !reflect.DeepEqual(got, defaultPrefs()) {
		t.Errorf("no file gave %+v", got)
	}
}

// The theme the person chose wins over the system's appearance.
func TestThemeChangesWhatIsDrawn(t *testing.T) {
	ground := func(theme string, dark bool) uint8 {
		a := sampleApp()
		p := a.prefs.Peek()
		p.Theme = theme
		a.prefs.Set(p)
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
		p := a.prefs.Peek()
		p.TextSize = size
		a.prefs.Set(p)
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
