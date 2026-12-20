package window

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestOverviewCardIcons(t *testing.T) {
	seen := make(map[*ui.SVG]string)
	for _, name := range cardNames {
		mark := cardIcon(name)
		if mark == nil {
			t.Fatalf("%s has no card icon", name)
		}
		if other, ok := seen[mark]; ok {
			t.Errorf("%s shares its icon with %s", name, other)
		}
		seen[mark] = name
	}
	seen[cardGear], seen[cardDots], seen[cardGrip] = "settings", "move", "resize"
	for mark, name := range seen {
		if bad := mark.Unsupported(); len(bad) > 0 {
			t.Errorf("%s icon: %v", name, bad)
		}
	}
}

// The action and the resize grip need separate space even on one line.
func TestOverviewCardActionRoom(t *testing.T) {
	for _, activate := range []func(*ui.Tester, string) error{(*ui.Tester).Hover, (*ui.Tester).Focus} {
		r := newCardRig(t)
		r.putCard(cardProgress, placeComposer, cardSmall)
		if err := activate(r.tt, "Progress card"); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		box, count := r.cardBox("Progress card"), r.mustFind("2 / 3")
		if gap := box.X + box.W - count.X - count.W; gap < cornerSize+cardIconSlot {
			t.Errorf("count leaves %v for the action and resize grip", gap)
		}
	}
}

func TestResizeProgressOverComposer(t *testing.T) {
	r := newCardRig(t)
	r.putCard(cardProgress, placeComposer, cardSmall)
	for _, size := range []string{cardLarge, cardSmall} {
		box := r.cardBox("Progress card")
		start := ui.Point{X: box.X + box.W - cornerSize/2, Y: box.Y + box.H - cornerSize/2}
		end := start
		if size == cardSmall {
			end.X -= 2 * cornerSize
		} else {
			end.X += 2 * cornerSize
		}
		r.tt.Press(start, 0)
		r.tt.MoveTo(end)
		r.tt.Release(end)
		settle(r.tt)
		if got := r.app.prefs.Peek().card(cardProgress); got.Size != size {
			t.Errorf("drag from %v to %v gave %v, want %s", start, end, got, size)
		}
	}
}
