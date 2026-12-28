package window

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// menuLabels are the labels of the entries of the menu that shows, as
// assistive technology reads them, in their order; nil while no menu shows.
func menuLabels(tt *ui.Tester) []string {
	nodes := tt.AccessAll()
	var out []string
	for _, node := range nodes {
		if node.Role != ui.RoleMenu {
			continue
		}
		out = []string{}
		for _, child := range nodes {
			if child.ParentID == node.ID && (child.Role == ui.RoleMenuItem || child.Role == ui.RoleMenuItemRadio) {
				out = append(out, child.Name)
			}
		}
	}
	return out
}

// sceneNamed is the scene of that name.
func sceneNamed(t *testing.T, name string) menuScene {
	t.Helper()
	for _, scene := range menuScenes() {
		if scene.name == name {
			return scene
		}
	}
	t.Fatalf("no scene %q", name)
	return menuScene{}
}

// menuOpen reports whether a menu shows.
func menuOpen(tt *ui.Tester) bool { return menuLabels(tt) != nil }

// lastIndex is the place of the last text in texts that is want, -1 for none:
// a menu, as a layer, comes last among the texts of the window.
func lastIndex(texts []string, want string) int {
	for at, text := range slices.Backward(texts) {
		if text == want {
			return at
		}
	}
	return -1
}

// Every menu of the window holds the entries of the design, each with its
// letter at its end, and no two entries of a menu share a letter.
func TestEveryMenuHasOneLetterForEachEntry(t *testing.T) {
	for _, scene := range menuScenes() {
		t.Run(scene.name, func(t *testing.T) {
			tt := scene.open(t)
			if got, want := menuLabels(tt), scene.labels(); !slices.Equal(got, want) {
				t.Fatalf("the menu holds %q, want %q", got, want)
			}
			texts := tt.Texts()
			seen := map[string]string{}
			for _, entry := range scene.entries {
				label, letter := split(entry)
				if at := lastIndex(texts, label); at < 0 || at+1 >= len(texts) || texts[at+1] != letter {
					t.Errorf("%q does not end in %q: %q", label, letter, texts)
				}
				if other, clash := seen[letter]; clash {
					t.Errorf("%q and %q both take %q", other, label, letter)
				}
				seen[letter] = label
				if len(letter) != 1 || letter[0] < 'A' || letter[0] > 'Z' {
					t.Errorf("the letter of %q is %q, not a capital", label, letter)
				}
			}
		})
	}
}

// The sizes of a card are radio entries, and the one that stands is marked.
func TestTheSizesOfACardAreRadioEntries(t *testing.T) {
	tt := sceneNamed(t, "file").open(t)
	var radios, checked []string
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleMenuItemRadio {
			radios = append(radios, node.Name)
			if tt.Checked(node.Name) {
				checked = append(checked, node.Name)
			}
		}
	}
	if want := []string{"Small", "Medium", "Large"}; !slices.Equal(radios, want) || !slices.Equal(checked, []string{"Large"}) {
		t.Errorf("radio entries %q, checked %q", radios, checked)
	}
}

// An entry whose key is a digit shows that digit, as one whose key is a
// letter shows its capital.
func TestAnEntryShowsItsDigit(t *testing.T) {
	for key, want := range map[ui.Key]string{ui.Key1: "1", ui.Key9: "9", ui.Key0: "0", ui.KeyA: "A", ui.KeyZ: "Z"} {
		if got := (&letterItem{key: key}).letter(); got != want {
			t.Errorf("letter of %v = %q, want %q", key, got, want)
		}
	}
}

// A blank mark, an SVG and a selected size all occupy the same column.
func TestMenuIconColumn(t *testing.T) {
	for _, tc := range []struct {
		name  string
		marks []string
	}{
		{"more", []string{"Rename", "Fork", "Export as Markdown…", "Open Context", "Delete"}},
		{"tool", []string{"Expand", "Copy command"}},
		{"progress", []string{"Copy checklist", "Composer card", "Show as panel card"}},
		{"task", []string{"Open log", "Copy command", "Stop", "Large"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scene := sceneNamed(t, tc.name)
			tt := scene.open(t)
			tt.Resize(rigWidth, rigHeight)
			tt.SetScale(snapScale)
			settle(tt)
			frame := tt.Image()
			var keyX float32
			for i, entry := range scene.entries {
				label, key := split(entry)
				row, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing row %q", label)
				}
				mark := ui.Rect{X: row.X + menuRowPadX, Y: row.Y, W: 14, H: row.H}
				if drawn := ink(frame, mark) > 0; drawn != slices.Contains(tc.marks, label) {
					t.Errorf("%s has a mark: %t", label, drawn)
				}
				text := ui.Rect{X: mark.X + mark.W + menuRowGap, Y: row.Y, W: 12, H: row.H}
				if ink(frame, text) == 0 {
					t.Errorf("%s is missing from the label column", label)
				}
				letter, ok := tt.Find(key)
				if i == 0 {
					keyX = letter.X
				}
				if !ok || letter.X != keyX {
					t.Errorf("letter for %q is at %v, want %v", label, letter.X, keyX)
				}
			}
		})
	}
}

// A disabled action loses its warning color as soon as a Run starts,
// even if the menu stays open.
func TestMenuDangerColor(t *testing.T) {
	for _, dark := range []bool{false, true} {
		r := sampledRig(t)
		r.tt.SetDark(dark)
		r.tt.SetScale(snapScale)
		r.pick("More")
		for _, busy := range []bool{false, true, false} {
			r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Running: busy}})
			settle(r.tt)
			row, ok := r.tt.Find("Delete")
			if !ok {
				t.Fatal("missing Delete")
			}
			mark := ui.Rect{X: row.X + menuRowPadX, Y: row.Y, W: menuMarkWidth, H: row.H}
			if red := menuRed(r.tt, mark); red == busy {
				t.Errorf("dark %v, busy %v: red Delete icon = %v", dark, busy, red)
			}
			label := mark
			label.X += mark.W + menuRowGap
			if red := menuRed(r.tt, label); red == busy {
				t.Errorf("dark %v, busy %v: red Delete label = %v", dark, busy, red)
			}
			if key, ok := r.tt.Find("D"); !ok || menuRed(r.tt, key) {
				t.Error("Delete needs a neutral shortcut")
			}
		}
	}
}

func menuRed(tt *ui.Tester, box ui.Rect) bool {
	img := cut(tt.Image(), box)
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			c := img.RGBAAt(x, y)
			if int(c.R)-int(c.G) > 32 {
				return true
			}
		}
	}
	return false
}
