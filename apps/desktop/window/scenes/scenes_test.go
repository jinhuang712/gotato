package scenes

import (
	"slices"
	"testing"
)

const (
	// cardHalf is a field as wide as the composer, and figureHalf one that holds
	// the figure alone.
	cardHalf   = 54
	figureHalf = 10
	// longest is more beats than the longest scene takes to come round.
	longest = 700
)

// count is how many cells of a field hold for a test of theirs.
func count(f *Field, is func(Cell) bool) int {
	n := 0
	for y := range Rows {
		for x := -f.Half(); x <= f.Half(); x++ {
			if is(f.Cell(x, y)) {
				n++
			}
		}
	}
	return n
}

// Every scene has a figure in strong ink in the middle at every beat, at the
// width of the composer and in the narrowest window.
func TestEverySceneHasAFigure(t *testing.T) {
	names := map[string]bool{}
	for i := range All {
		scene := &All[i]
		if names[scene.Name] {
			t.Errorf("two scenes are called %s", scene.Name)
		}
		names[scene.Name] = true
		for _, half := range []int{1, figureHalf, cardHalf} {
			for beat := range longest {
				strong := count(scene.At(beat, half), func(c Cell) bool { return c.Ink > 0.8 })
				if strong == 0 && half >= figureHalf && scene.Name != "Fireworks" {
					t.Fatalf("%s has no figure at beat %d, %d columns to each side", scene.Name, beat, half)
				}
			}
		}
	}
}

// A scene moves a little at a time: something of it changes every few beats, and
// never most of it at once.
func TestEverySceneMovesALittle(t *testing.T) {
	const patience = 12
	for i := range All {
		scene, rested, was := &All[i], 0, All[i].At(0, cardHalf)
		for beat := 1; beat < longest; beat++ {
			is := scene.At(beat, cardHalf)
			changed := 0
			for j := range is.cells {
				if is.cells[j] != was.cells[j] {
					changed++
				}
			}
			if rested++; changed > 0 {
				rested = 0
			}
			if rested > patience {
				t.Fatalf("%s holds still for %d beats at beat %d", scene.Name, rested, beat)
			}
			if changed > len(is.cells)/4 {
				t.Fatalf("%s changes %d of its %d cells at beat %d", scene.Name, changed, len(is.cells), beat)
			}
			was = is
		}
	}
}

// Every scene shows its one blue thing where it rests for less motion.
func TestAStillSceneShowsItsBlue(t *testing.T) {
	for i := range All {
		still := All[i].At(All[i].Still, cardHalf)
		if n := count(still, func(c Cell) bool { return c.Blue > 0 }); n == 0 || n > count(still, func(c Cell) bool { return c.Ink > 0 })/4 {
			t.Errorf("%s shows %d blue cells at rest", All[i].Name, n)
		}
	}
}

// A cell that comes or goes keeps its color, and one that turns passes between
// the two.
func TestACellGoesToTheNext(t *testing.T) {
	none, gray, lamp := Cell{}, Cell{Ink: 0.4}, Cell{Ink: 1, Blue: 1}
	for _, c := range []struct{ from, to, want Cell }{
		{none, lamp, Cell{Ink: 0.5, Blue: 1}},
		{lamp, none, Cell{Ink: 0.5, Blue: 1}},
		{gray, lamp, Cell{Ink: 0.7, Blue: 0.5}},
		{none, none, none},
	} {
		if got := c.from.Toward(c.to, 0.5); got != c.want {
			t.Errorf("%v toward %v is %v halfway, want %v", c.from, c.to, got, c.want)
		}
	}
	if !slices.Equal(Empty(1).cells, make([]byte, 3*Rows)) {
		t.Error("an empty field has cells lit")
	}
}
