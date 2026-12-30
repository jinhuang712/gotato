package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The grid that shows how far the plan of a running conversation is, a square
// for each step, in points and in squares.
const (
	stepSize  = 4
	stepRound = 1
	stepGap   = 2
	// stepsWide is the most squares in a row, and stepsMost in the grid.
	stepsWide = 3
	stepsMost = stepsWide * stepsWide
	// stepsSquare is how many stand in a square of their own, stepsPair by
	// stepsPair, and not three and one.
	stepsPair   = 2
	stepsSquare = stepsPair * stepsPair
	// stepsDrop puts the squares on whole points in the middle of their line.
	stepsDrop = 1
	// How strong the ink of a step still to come is.
	stepAlphaLight = 0.3
	stepAlphaDark  = 0.34
)

// stepToCome is the ink of a step that is not done.
var stepToCome = style.LightDark(lightColors.running.Alpha(stepAlphaLight), darkColors.running.Alpha(stepAlphaDark))

// stepsSaid says how far a plan is in words.
func stepsSaid(steps outOf) string {
	return steps.words() + " " + pluralWord(steps.all, "step") + " done"
}

// stepSquares is how many squares of the grid are filled, and how many it has. A
// plan with more steps than squares fills its share of them: a plan that began
// fills one at least, and only one that is done fills all.
func stepSquares(steps outOf) outOf {
	switch {
	case steps.all <= stepsMost:
		return steps
	case steps.n == 0 || steps.n == steps.all:
		return outOf{stepsMost * steps.n / steps.all, stepsMost}
	}
	nearest := (stepsMost*steps.n + steps.all/2) / steps.all
	return outOf{min(max(nearest, 1), stepsMost-1), stepsMost}
}

// stepColumns is how many squares stand in a row of the grid.
func stepColumns(squares int) int {
	if squares == stepsSquare {
		return stepsPair
	}
	return min(squares, stepsWide)
}

// stepSpan is how long a line of squares is, in points.
func stepSpan(squares int) float32 { return float32(squares*(stepSize+stepGap) - stepGap) }

// sideSteps builds the grid at the end of a card's line. Its words are its
// tooltip and what a screen reader reads.
func sideSteps(steps outOf) {
	squares, said := stepSquares(steps), stepsSaid(steps)
	columns := stepColumns(squares.all)
	rows := (squares.all + columns - 1) / columns
	besideSidebar(ui.Box().Label(said).Tooltip(said)).
		Style(style.Width(stepSpan(columns)), style.Height(stepSpan(rows)), style.Margin(stepsDrop, 0, 0, 0), style.NoShrink(true)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			for i := range squares.all {
				ink := stepToCome
				if i < squares.n {
					ink = colors.running
				}
				x, y := i%columns*(stepSize+stepGap), i/columns*(stepSize+stepGap)
				p.Fill(ui.Rect{X: r.X + float32(x), Y: r.Y + float32(y), W: stepSize, H: stepSize}, ink, stepRound)
			}
		})
}
