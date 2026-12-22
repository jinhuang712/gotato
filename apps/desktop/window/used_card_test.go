package window

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// usedView is the usage conversation with the sidebar open, in which the window
// can open a path and show one in Finder, and the paths it was asked to.
type usedView struct {
	*cardRig
	opened, revealed []string
}

// usedRig is the usage conversation with the card of the given name large in the
// sidebar.
func usedRig(t *testing.T, card string) *usedView {
	t.Helper()
	r := &usedView{cardRig: usageRig(t)}
	r.app.cfg.OpenPath = func(path string) { r.opened = append(r.opened, path) }
	r.app.cfg.Reveal = func(path string) { r.revealed = append(r.revealed, path) }
	r.putCard(card, placeSidebar, cardLarge)
	return r
}

// groundOf is the color of a row at its left edge, where nothing but the ground
// of the row is drawn.
func (r *usedView) groundOf(label string) color.Color {
	box := r.mustFind(label)
	return r.tt.Image().At(int(box.X)+2, int(box.Y+box.H/2))
}

// inView reports whether a row of a list, which builds a few rows more than it
// shows, is among the first rows that are in view, counted from the row that
// starts the list.
func (r *cardRig) inView(first, row string, rows int) bool {
	top, box := r.mustFind(first), r.mustFind(row)
	return box.Y+box.H <= top.Y+float32(rows)*fileRow+1
}

// The page of a card groups its items under the kinds that hold something, each
// with its count, and says neither a total nor the kind on every row.
func TestUsedCardDetails(t *testing.T) {
	for _, c := range []struct {
		label  string
		inTurn []string
		absent []string
	}{
		{"Extensions card", []string{"Skills", "4", "notes", "docs", "invoice-check", "spreadsheet"}, []string{"4 skills", "Skill"}},
		{"Sources card", []string{"Web pages", "3", "Old files", "Invoice rules", "Searches", "5", "tax codes", "invoice header rules"}, []string{"8 sources", "Search"}},
	} {
		r := usageRig(t)
		if err := r.tt.Click(c.label); err != nil {
			t.Fatalf("%v: %q", err, r.tt.Texts())
		}
		settle(r.tt)
		if !r.shows("Collapse to card") || r.shows(c.label) {
			t.Errorf("%s did not expand: %q", c.label, r.tt.Texts())
		}
		page := r.tt.Texts()
		page = page[slices.Index(page, "Collapse to card")+1:]
		texts := page
		for _, want := range c.inTurn {
			at := slices.Index(texts, want)
			if at < 0 {
				t.Fatalf("%s: %q does not follow the lines before it: %q", c.label, want, r.tt.Texts())
			}
			texts = texts[at+1:]
		}
		for _, no := range c.absent {
			if slices.Contains(page, no) {
				t.Errorf("%s says %q: %q", c.label, no, page)
			}
		}
	}
}

// The request ledger is exclusive to Open usage on a reply. The expanded Cost has
// its own list of requests, with a column of that name.
func TestMeasurementCardDetails(t *testing.T) {
	for _, c := range []struct{ name, says string }{{cardCost, "Cost over time"}, {cardCache, "Total input"}, {cardSpeed, "Peak speed"}} {
		for _, place := range cardPlaces {
			r := usageRig(t)
			r.putCard(c.name, place, cardSmall)
			label := usageLabels[c.name]
			if r.shows(c.says) {
				t.Fatalf("%s shows %q small: %q", label, c.says, r.tt.Texts())
			}
			if err := r.tt.Click(label); err != nil {
				t.Fatalf("%v: %q", err, r.tt.Texts())
			}
			settle(r.tt)
			if !r.shows(c.says) || r.shows("Usage") || (c.name != cardCost && r.shows("Request")) || r.shows("Total") || r.shows("Breakdown") || r.shows(label) {
				t.Errorf("%s, %s: expanded measurement shows %q", label, place, r.tt.Texts())
			}
			r.tt.Key(0, ui.KeyEscape)
			settle(r.tt)
			if !r.shows(label) || r.shows("Collapse to card") {
				t.Errorf("%s, %s: Escape did not return to the card", label, place)
			}
		}
	}
}

// five kinds of file, each with a count of two digits, are in a conversation that
// reads them.
func fiveKinds() []string {
	var reads []string
	for ending, n := range map[string]int{"txt": 10, "csv": 11, "png": 11, "go": 13, "bin": 14} {
		for i := range n {
			reads = append(reads, fmt.Sprintf("/Users/sam/dev/gotato/data/f%d.%s", i, ending))
		}
	}
	slices.Sort(reads)
	return reads
}

// A small card with more kinds than it has room for shows the three largest,
// and the larger sizes the rest. The icons of the kinds it shows fit inside it.
func TestFiveKindsOfTwoDigitsFitTheSmallCard(t *testing.T) {
	a, _ := usageAppOf(t, fiveKinds())
	r := rigOf(t, a)
	card, texts := r.cardBox("Files card"), r.cardTexts("Files card")
	for _, want := range []string{"60", "12", "13", "14"} {
		if !slices.Contains(texts, want) {
			t.Errorf("the small card shows %q, want %q", texts, want)
		}
	}
	for _, unwanted := range []string{"10", "11"} {
		if slices.Contains(texts, unwanted) {
			t.Errorf("the small card shows the count %s of a small kind: %q", unwanted, texts)
		}
	}
	last := r.mustFind("14")
	if right := card.X + card.W - 1 - cardPadX; last.X+last.W > right {
		t.Errorf("the last count ends at %v, past the card's inside at %v", last.X+last.W, right)
	}
	r.putCard(cardFiles, placeSidebar, cardMedium)
	if got := strings.Join(r.cardTexts("Files card"), " "); !strings.Contains(got, "Documents") || !strings.Contains(got, "Spreadsheets") {
		t.Errorf("the medium card shows %q, want every kind", got)
	}
}

// smallFits keeps every kind where they fit, and the three largest, in their
// order, where they do not.
func TestSmallFits(t *testing.T) {
	kinds := func(counts ...int) []tally {
		var out []tally
		for i, n := range counts {
			out = append(out, tally{word: fmt.Sprint("kind", i), n: n})
		}
		return out
	}
	for _, c := range []struct {
		counts []int
		total  int
		want   []int
	}{
		{[]int{3, 2, 1}, 6, []int{3, 2, 1}},
		{[]int{9, 8, 7, 6}, 30, []int{9, 8, 7, 6}},
		{[]int{10, 11, 12, 13, 14}, 60, []int{12, 13, 14}},
		{[]int{14, 11, 13, 10, 12}, 60, []int{14, 13, 12}},
		{[]int{9, 8, 7, 6, 5}, 35, []int{9, 8, 7}},
	} {
		var got []int
		fit, _, _ := smallFits(kinds(c.counts...), c.total)
		for _, t := range fit {
			got = append(got, t.n)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("smallFits(%v) = %v, want %v", c.counts, got, c.want)
		}
	}
}

// The wide cards stand over the composer in a line of one: the title and the
// icons with counts of every kind.
func TestTheLineOfAUsedCardHoldsEveryKind(t *testing.T) {
	r := usageRig(t)
	r.putCard(cardFiles, placeComposer, cardSmall)
	texts := r.cardTexts("Files card")
	for _, want := range []string{"Files", "3", "2", "1", "6"} {
		if !slices.Contains(texts, want) {
			t.Errorf("the line says %q, want %q", texts, want)
		}
	}
}

// A skill carries the same mark in the cards as on the conversation's tool line,
// and no card marks it with a sparkle.
func TestASkillHasOneMark(t *testing.T) {
	if usedMarks[extensionSkills] != iconToolSkill {
		t.Error("the cards mark a skill with another icon than the tool line does")
	}
}
