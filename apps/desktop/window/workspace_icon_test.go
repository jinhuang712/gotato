package window

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Drawing an SVG with Icon would silently tint the entire grid one color.
func TestWorkspaceGridShowsNineColoredTiles(t *testing.T) {
	for _, id := range []string{"taxes", "garden", "passport"} {
		tiles := workspaceTiles(id)
		mark := workspaceMarks{}.forID(id)
		tt := ui.NewTester(func() { mark.draw(headIcon) }, headIcon, headIcon)
		tt.SetScale(2)
		tt.Frame()
		frame := tt.Image()
		for i, hex := range tiles {
			got := frame.RGBAAt(6+8*(i%3), 6+8*(i/3))
			want := style.Hex(hex)
			if got.R != want.R || got.G != want.G || got.B != want.B {
				t.Errorf("%s tile %d: got %v, want %s", id, i, got, hex)
			}
		}
		if tiles == workspaceTiles("another") {
			t.Errorf("%s repeats another Workspace's pattern", id)
		}
	}
}

func TestWorkspaceMarkFollowsTheID(t *testing.T) {
	a := spaceSnapApp(Prefs{})
	s := a.spaces
	mark := s.places().icon(taxesDir)
	a.workspace.Set(taxesDir)
	if !mark.colored || mark.svg == nil || s.currentMark() != mark {
		t.Fatal("the header does not show the Workspace mark")
	}
	w := taxesSpace()
	w.Name = "Renamed"
	s.replace(w)
	rows, _ := s.offered(taxesDir)
	i := slices.IndexFunc(rows, func(r pickRow) bool { return r.dir == taxesDir })
	if i < 0 || rows[i].icon != mark || rows[i].label != w.Name || s.places().groupIcon(taxesDir) != mark {
		t.Fatal("renaming changed the mark shown in the picker or sidebar")
	}
	a.workspace.Set(gardenDir)
	if other := s.currentMark(); other.svg == nil || other == mark {
		t.Fatal("switching Workspaces kept the previous mark")
	}
	s.drop(w.ID)
	if _, ok := s.marks[w.ID]; ok || s.places().icon(taxesDir) != mono(iconFolder) {
		t.Fatal("a removed Workspace left its mark behind")
	}
}

// A translucent icon must take its tint once, even where strokes overlap.
func TestMonochromeSymbolsKeepOneTint(t *testing.T) {
	render := func(draw func()) []byte {
		tt := ui.NewTester(draw, iconSize, iconSize)
		tt.SetScale(2)
		tt.Frame()
		return tt.Image().Pix
	}
	for _, svg := range []*ui.SVG{iconFolder, iconKey, iconHelpers, iconWorkspace} {
		want := render(func() { iconIn(svg, colors.text2, iconSize) })
		got := render(func() { mono(svg).draw(iconSize).Style(style.TextColor(colors.text2)) })
		if !slices.Equal(got, want) {
			t.Fatal("monochrome icon changed in a row that also accepts color marks")
		}
	}
}
