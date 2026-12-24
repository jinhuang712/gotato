package window

import (
	"image"
	"image/draw"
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
	a.panes.showPage(pageAppearance)
	tt := ui.NewTester(a.View, rigWidth, rigHeight)
	for _, label := range []string{"Dark", "Large", "Wrap", "Brief"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	want := Prefs{Theme: "dark", TextSize: "large", Detail: "brief", Zoom: 1, WrapCode: true}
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
	a.panes.showPage(pageKeymap)
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	tt.Frame()
	keys := []string{"⌘", "N", "⇧", "↩", "esc"}
	if ui.Cmd == ui.Ctrl {
		keys = []string{"Ctrl", "N", "Shift", "Enter", "Escape"}
	}
	for _, key := range keys {
		if !slices.Contains(tt.Texts(), key) {
			t.Errorf("no cap shows %q: %q", key, tt.Texts())
		}
	}
	if slices.Contains(tt.Texts(), ui.ShortcutText(ui.Cmd, ui.KeyN)) {
		t.Error("two keys share one cap")
	}
}

// A segmented control's thumb slides under the names it passes: the name of
// the way it leaves stays drawn over it all the way.
func TestASegmentThumbSlidesUnderTheNames(t *testing.T) {
	r := newRig(t)
	r.app.panes.showPage(pageAppearance)
	settle(r.tt)
	first, ok := r.tt.Find("Brief")
	last, found := r.tt.Find("Verbose")
	if !ok || !found {
		t.Fatalf("the page shows no tool calls control: %q", r.tt.Texts())
	}
	// Default, between the two, which holds the thumb until the click.
	slidesUnder(t, r.tt, "Default", ui.Rect{X: first.X + first.W, Y: last.Y, W: last.X - first.X - first.W, H: last.H}, "Verbose")
}

// The thumb of a choice of the sidebar's view panel slides under the name
// between the two ways too.
func TestAViewThumbSlidesUnderTheNames(t *testing.T) {
	r, _ := sideRig(t)
	r.view()
	between, ok := r.tt.Find("Created")
	if !ok {
		t.Fatalf("the panel shows no sort: %q", r.tt.Texts())
	}
	slidesUnder(t, r.tt, "Created", between, "Name")
}

// A thumb slides within its own control: the other controls of the panel
// stay still all the way, as a thumb never comes from another's.
func TestAThumbSlidesWithinItsControl(t *testing.T) {
	r, _ := sideRig(t)
	r.view()
	group, ok := r.tt.Find("Group by")
	sort, found := r.tt.Find("Sort by")
	show, shown := r.tt.Find("Show")
	if !ok || !found || !shown {
		t.Fatalf("the panel shows no view settings: %q", r.tt.Texts())
	}
	wide := float32(viewWidth)
	above := ui.Rect{X: group.X, Y: group.Y, W: wide, H: sort.Y - group.Y}
	below := ui.Rect{X: show.X, Y: show.Y, W: wide, H: 2 * (show.Y - sort.Y)}
	if err := r.tt.Click("Name"); err != nil {
		t.Fatal(err)
	}
	var frames [][2]*image.RGBA
	for range foldTime / frameStep {
		r.tt.Frame()
		frames = append(frames, [2]*image.RGBA{cut(r.tt.Image(), above), cut(r.tt.Image(), below)})
	}
	settle(r.tt)
	rest := [2]*image.RGBA{cut(r.tt.Image(), above), cut(r.tt.Image(), below)}
	for i, f := range frames {
		if !same(f[0], rest[0]) || !same(f[1], rest[1]) {
			t.Fatalf("frame %d: the other controls move as the thumb of the sort slides", i)
		}
	}
}

// cut copies a place of a frame, in DIPs.
func cut(img *image.RGBA, at ui.Rect) *image.RGBA {
	s := float32(img.Bounds().Dx()) / rigWidth
	out := image.NewRGBA(image.Rect(0, 0, int(at.W*s), int(at.H*s)))
	draw.Draw(out, out.Bounds(), img, image.Pt(int(at.X*s), int(at.Y*s)), draw.Src)
	return out
}

// slidesUnder clicks a way and fails unless the name at a place stays drawn,
// with at least half its ink at rest, on every frame of the thumb's slide.
func slidesUnder(t *testing.T, tt *ui.Tester, name string, at ui.Rect, way string) {
	t.Helper()
	if err := tt.Click(way); err != nil {
		t.Fatal(err)
	}
	least := -1
	for range foldTime / frameStep {
		tt.Frame()
		if n := ink(tt.Image(), at); least < 0 || n < least {
			least = n
		}
	}
	settle(tt)
	if rest := ink(tt.Image(), at); rest == 0 || least < rest/2 {
		t.Errorf("%s shows %d pixels of ink as the thumb slides to %s, and %d at rest", name, least, way, rest)
	}
}

// ink counts the pixels of a place, in DIPs, that stand apart from its most
// common color: the strokes of what is drawn on a plain ground.
func ink(img *image.RGBA, at ui.Rect) int {
	s := float32(img.Bounds().Dx()) / rigWidth
	cut := image.Rect(int(at.X*s), int(at.Y*s), int((at.X+at.W)*s), int((at.Y+at.H)*s))
	seen := map[[3]uint8]int{}
	var ground [3]uint8
	for y := cut.Min.Y; y < cut.Max.Y; y++ {
		for x := cut.Min.X; x < cut.Max.X; x++ {
			c := img.RGBAAt(x, y)
			k := [3]uint8{c.R, c.G, c.B}
			seen[k]++
			if seen[k] > seen[ground] {
				ground = k
			}
		}
	}
	n := 0
	for k, count := range seen {
		if colorsApart(k, ground) > inkApart {
			n += count
		}
	}
	return n
}

// inkApart is how far, in the sum of three channels, a stroke stands from
// its ground.
const inkApart = 96

// colorsApart is the sum of how far two colors stand apart in each channel.
func colorsApart(a, b [3]uint8) int {
	d := 0
	for i := range a {
		d += max(int(a[i]), int(b[i])) - min(int(a[i]), int(b[i]))
	}
	return d
}

// The controls of Appearance start and end at the same places, and the ways of
// each share its width evenly.
func TestTheControlsOfAppearanceLineUp(t *testing.T) {
	var none []string
	a := settingsApp(pageAppearance, &none, &none)
	tt := ui.NewTester(a.View, rigWidth, rigHeight)
	settle(tt)
	var rows [][]ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleRadio {
			continue
		}
		if n := len(rows); n == 0 || rows[n-1][0].Y != info.Bounds.Y {
			rows = append(rows, nil)
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], info.Bounds)
	}
	if len(rows) != 4 {
		t.Fatalf("the page has the controls %v, want 4", rows)
	}
	end := func(row []ui.Rect) float32 { return row[len(row)-1].X + row[len(row)-1].W }
	for _, row := range rows {
		if row[0].X != rows[0][0].X || end(row) != end(rows[0]) {
			t.Errorf("a control stands from %v to %v, and the first from %v to %v", row[0].X, end(row), rows[0][0].X, end(rows[0]))
		}
		if slices.ContainsFunc(row, func(way ui.Rect) bool { return way.W != row[0].W }) {
			t.Errorf("the ways of a control are not even: %v", row)
		}
	}
}

// Every text size that is offered has a size in points.
func TestEveryTextSizeHasASize(t *testing.T) {
	for _, c := range lookText.choices {
		if bodySizes[c.value] <= 0 {
			t.Errorf("the text size %q is %v points", c.value, bodySizes[c.value])
		}
	}
}
