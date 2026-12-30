package window

import (
	"testing"

	s "github.com/egoist/mygo/style"
)

// Each kind of file has its icon, and a file handed over keeps that of its kind.
func TestReferenceIcon(t *testing.T) {
	for path, want := range map[string]any{
		"a/index.html": iconHTML, "README.MD": iconMarkdown, "shot.png": iconToolView, "x.go": iconGo, "x.rs": iconCode, "x.json": iconData, "LICENSE": iconFile,
	} {
		if got := referenceIcon(handed{Path: path}); got != want {
			t.Errorf("%s has another icon", path)
		}
	}
	if referenceIcon(handed{Label: "Folder #1", Path: "/a/b.go"}) != iconFolder {
		t.Error("a folder has the icon of a file")
	}
	if referenceIcon(handed{Label: "Image #1"}) != iconToolView {
		t.Error("a pasted image has the icon of a file")
	}
}

// The inks of a reference are readable in both appearances, on the canvas and on
// a message.
func TestTheInkOfAReferenceIsReadable(t *testing.T) {
	for name, l := range map[string]*look{"light": lightColors, "dark": darkColors} {
		theme := map[string]interface{ Resolve(c s.Color) s.Color }{"light": lightTheme, "dark": darkTheme}[name]
		for _, ink := range []s.Color{referenceInk, referenceInkOver} {
			for _, ground := range []s.Color{l.canvas, l.fill2.Over(l.canvas)} {
				if got := contrast(theme.Resolve(ink), ground); got < readable {
					t.Errorf("%s: a contrast of %.2f", name, got)
				}
			}
		}
	}
}
