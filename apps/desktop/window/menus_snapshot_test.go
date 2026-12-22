package window

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// menuMargin is the room, in points, that a snapshot of a menu keeps around
// the menu's entries.
const menuMargin = 24

// The menus of the window, each open, with no entry highlighted and with the
// second entry highlighted, in both appearances.
func TestSnapshotMenus(t *testing.T) {
	for _, scene := range menuScenes() {
		snapMenu(t, scene)
		snapHighlightedMenu(t, scene)
	}
}

// snapMenu draws the menu of a scene as it opens.
func snapMenu(t *testing.T, scene menuScene) {
	t.Helper()
	tt := scene.open(t)
	tt.SetScale(snapScale)
	snapOpenMenu(t, "menu-"+scene.name, tt, scene.labels())
}

// snapHighlightedMenu draws the menu of a scene with its second entry
// highlighted.
func snapHighlightedMenu(t *testing.T, scene menuScene) {
	t.Helper()
	tt := scene.open(t)
	tt.SetScale(snapScale)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	snapOpenMenu(t, "menu-"+scene.name+"-highlight", tt, scene.labels())
}

// snapOpenMenu draws the menu that shows, with the given entries, in both
// appearances, cropped to the menu, when snapshotDir is set.
func snapOpenMenu(t *testing.T, name string, tt *ui.Tester, entries []string) {
	t.Helper()
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		settle(tt)
		dir := os.Getenv(snapshotDir)
		if dir == "" {
			continue
		}
		suffix := "-light.png"
		if dark {
			suffix = "-dark.png"
		}
		writeCrop(t, filepath.Join(dir, name+suffix), tt, menuBounds(t, tt, entries))
	}
}

// menuBounds is the rectangle, in points, that holds the entries of a menu
// and a margin around them.
func menuBounds(t *testing.T, tt *ui.Tester, entries []string) image.Rectangle {
	t.Helper()
	var all ui.Rect
	for i, label := range entries {
		box, ok := tt.Find(label)
		if !ok {
			t.Fatalf("the menu shows no %q: %q", label, tt.Texts())
		}
		if i == 0 {
			all = box
			continue
		}
		x0, y0 := min(all.X, box.X), min(all.Y, box.Y)
		x1, y1 := max(all.X+all.W, box.X+box.W), max(all.Y+all.H, box.Y+box.H)
		all = ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	}
	scale := float32(snapScale)
	return image.Rect(int((all.X-menuMargin)*scale), int((all.Y-menuMargin)*scale), int((all.X+all.W+menuMargin)*scale), int((all.Y+all.H+menuMargin)*scale))
}

// writeCrop writes the part of the tester's frame inside bounds as a PNG.
func writeCrop(t *testing.T, path string, tt *ui.Tester, bounds image.Rectangle) {
	t.Helper()
	img := tt.Image()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img.SubImage(bounds.Intersect(img.Bounds()))); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
