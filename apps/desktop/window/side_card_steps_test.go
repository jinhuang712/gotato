package window

import (
	"image/color"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// cardEnd is where the text of the sidebar's cards ends, in points.
const cardEnd = sidebarWidth - sidePad - rowPad

// Up to nine steps have a square each. A longer plan fills the nearest share of
// nine: none before the first step is done, and all once the last one is.
func TestStepSquares(t *testing.T) {
	for all := 1; all <= 60; all++ {
		for n := range all + 1 {
			got := stepSquares(outOf{n, all}, stepsMost)
			if all <= 9 {
				if got != (outOf{n, all}) {
					t.Errorf("%d of %d steps fill %+v", n, all, got)
				}
				continue
			}
			share := 9 * float64(n) / float64(all)
			near := math.Abs(float64(got.n)-share) <= 0.5 || got.n == 1 && share < 1 || got.n == 8 && share > 8
			if got.all != 9 || (got.n == 0) != (n == 0) || (got.n == 9) != (n == all) || !near {
				t.Errorf("%d of %d steps fill %+v, a share of %.2f", n, all, got, share)
			}
		}
	}
	for squares, want := range map[int]int{1: 1, 2: 2, 3: 3, 4: 2, 5: 3, 6: 3, 7: 3, 8: 3, 9: 3} {
		if got := stepColumns(squares); got != want {
			t.Errorf("%d squares stand in %d columns, want %d", squares, got, want)
		}
	}
}

// blended is what a color shows as over a ground, at a share of its strength.
func blended(ink, ground color.RGBA, share float64) color.RGBA {
	mixed := func(ink, ground uint8) uint8 {
		return uint8(math.Round(float64(ground) + (float64(ink)-float64(ground))*share))
	}
	return color.RGBA{R: mixed(ink.R, ground.R), G: mixed(ink.G, ground.G), B: mixed(ink.B, ground.B), A: 0xff}
}

// closeTo reports whether two colors differ by no more than rounding.
func closeTo(a, b color.RGBA) bool {
	near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 2 }
	return near(a.R, b.R) && near(a.G, b.G) && near(a.B, b.B)
}

// The grid ends where the texts of the card do, whatever the number of its
// steps, with the steps done in the ink of a Run, the others faint, and nothing
// in the place of a step the plan does not have.
func TestCardStepsAreDrawnAsAGrid(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.tt.SetScale(snapScale)
	k.asks("A long task")
	for _, look := range []struct {
		dark  bool
		ink   color.RGBA
		faint float64
	}{{false, color.RGBA{R: 0x4b, G: 0x68, B: 0x89, A: 0xff}, 0.3}, {true, color.RGBA{R: 0x96, G: 0xb4, B: 0xd9, A: 0xff}, 0.34}} {
		k.tt.SetDark(look.dark)
		for _, c := range []struct{ done, all, filled, squares, columns, rows int }{
			{0, 1, 0, 1, 1, 1}, {1, 2, 1, 2, 2, 1}, {2, 3, 2, 3, 3, 1}, {3, 4, 3, 4, 2, 2}, {3, 5, 3, 5, 3, 2}, {1, 6, 1, 6, 3, 2},
			{4, 7, 4, 7, 3, 3}, {7, 8, 7, 8, 3, 3}, {9, 9, 9, 9, 3, 3}, {1, 40, 1, 9, 3, 3}, {39, 40, 8, 9, 3, 3}, {0, 40, 0, 9, 3, 3},
		} {
			k.reports(c.all, c.done)
			settle(k.tt)
			box := boxOf(t, k.tt, stepsSaid(outOf{c.done, c.all}))
			if wide, tall := float32(6*c.columns-2), float32(6*c.rows-2); box.W != wide || box.H != tall || box.X+box.W != cardEnd {
				t.Errorf("the grid of %d steps stands at %v, want %v by %v up to %v", c.all, box, wide, tall, cardEnd)
			}
			img := k.tt.Image()
			at := func(x, y float32) color.RGBA { return img.RGBAAt(int(x*snapScale), int(y*snapScale)) }
			ground := at(box.X-1, box.Y+2)
			for square := range c.columns * c.rows {
				want := ground
				switch {
				case square < c.filled:
					want = look.ink
				case square < c.squares:
					want = blended(look.ink, ground, look.faint)
				}
				if got := at(box.X+float32(6*(square%c.columns)+2), box.Y+float32(6*(square/c.columns)+2)); !closeTo(got, want) {
					t.Errorf("dark %v, %d of %d: the square %d is %v, want %v", look.dark, c.done, c.all, square+1, got, want)
				}
			}
		}
	}
}

// The count of the steps is in words for the pointer, the keyboard and a screen
// reader, never in figures on the card, and a click on the grid opens the card.
func TestCardStepsAreSaidInWords(t *testing.T) {
	const said = "3 of 5 steps done"
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.asks("A long task")
	k.reports(5, 3)
	k.app.startNew()
	settle(k.tt)
	fraction := regexp.MustCompile(`\d\s*/\s*\d`)
	for _, size := range sideSizes {
		k.app.prefs.change(func(p *Prefs) { p.SideSize = size.value })
		settle(k.tt)
		for _, text := range sideSays(k.rig) {
			if fraction.MatchString(text) {
				t.Errorf("%s: the sidebar shows %q", size.value, text)
			}
		}
		card, ok := cardButton(k.tt, "A task")
		if !ok || !strings.Contains(card.Description, said) {
			t.Errorf("%s: the card is described as %q", size.value, card.Description)
		}
		if grid := size.value != sideMinimal; strings.Contains(card.Name, "Step 4 "+said) != grid || k.tt.HasExactText(said) != grid {
			t.Errorf("%s: the card reads %q", size.value, card.Name)
		}
	}
	k.app.prefs.change(func(p *Prefs) { p.SideSize = sideCompact })
	settle(k.tt)
	grid := boxOf(t, k.tt, said).Center()
	k.tt.MoveTo(grid)
	k.tt.Advance(time.Second)
	k.tt.Frame()
	if n := countText(k.tt.Texts(), said); n != 2 {
		t.Errorf("%d texts say the steps with the pointer on the grid, want its label and its tooltip: %q", n, k.tt.Texts())
	}
	k.tt.ClickAt(grid)
	if got := k.app.convs.selected.Peek(); got != "s1" {
		t.Errorf("a click on the grid opened %q", got)
	}
}

// cardButton is the card of a title as a screen reader finds it.
func cardButton(tt *ui.Tester, title string) (ui.AccessInfo, bool) {
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && strings.Contains(n.Name, title) && strings.HasPrefix(n.Name, cardSigns[cardRunning].name) {
			return n, true
		}
	}
	return ui.AccessInfo{}, false
}

// A card with no plan has no grid, also while a background task runs, and the name
// of a long step makes room for its grid.
func TestCardStepsStandBesideTheirLabel(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.asks("A long task")
	k.app.tasks.hear([]contract.TaskInfo{{ID: "t1", Session: "s1", Running: true}})
	settle(k.tt)
	if says := strings.Join(sideSays(k.rig), "\n"); strings.Contains(says, "steps done") || !strings.Contains(says, "1 background task") {
		t.Errorf("a card with no plan says %q", says)
	}
	long := "Read" + strings.Repeat(" every page of the report", 6)
	k.updates(contract.SessionUpdate{Title: "A task", Steps: []contract.Step{{Label: long, State: contract.StepInProgress}, {Label: "Answer", State: contract.StepPending}}})
	settle(k.tt)
	grid, label := boxOf(t, k.tt, "0 of 2 steps done"), boxOf(t, k.tt, long)
	if label.X+label.W != grid.X-gapTight || label.H != sideCaptionHeight || grid.X+grid.W != cardEnd {
		t.Errorf("a long step stands at %v beside its grid at %v", label, grid)
	}
}

// The grid follows the plan. Once every step is done the card says what the Run
// does in the place of the last step's name.
func TestCardStepsFollowThePlan(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.asks("A long task")
	for done, line := range []string{"Step 1", "Step 2", "Step 3", wordWorking} {
		k.reports(3, done)
		settle(k.tt)
		says := sideSays(k.rig)
		at := slices.Index(says, strconv.Itoa(done)+" of 3 steps done")
		if at < 1 || says[at-1] != line {
			t.Errorf("with %d of 3 steps done the sidebar says %q, want %q before its grid", done, says, line)
		}
	}
}
