package window

import (
	"fmt"
	"math"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The steps a cost is written in: as many $ as costSteps at most, one more
// past each of costBounds, in dollars per million tokens of inputParts parts
// input to one part output, as a request of an agent reads far more than
// it writes.
const (
	costSteps  = 4
	inputParts = 3
)

var costBounds = [costSteps - 1]float64{1, 5, 10}

// cost builds what a model costs as one to four $, the exact rates in its
// tooltip; nothing when its rates are not known.
func (m *modelsView) cost(r *contract.Rates) {
	if r == nil {
		return
	}
	n := costOf(*r)
	tip := fmt.Sprintf("%s in, %s out, per million tokens", dollars(r.Input), dollars(r.Output))
	ui.Row().Label(tip).Tooltip(tip).Children(func() {
		for i := range costSteps {
			ink := m.a.look.text2
			if i >= n {
				ink = m.a.look.line2
			}
			ui.Text("$").Style(s.FontSize(sizeCaption), s.TextColor(ink), s.SingleLine(true))
		}
	})
}

// costOf is how many $ of costSteps a model's rates come to.
func costOf(r contract.Rates) int {
	blend := (inputParts*r.Input + r.Output) / (inputParts + 1)
	n := 1
	for _, bound := range costBounds {
		if blend >= bound {
			n++
		}
	}
	return n
}

// dollars writes a price: whole dollars bare, cents with two places, and a
// smaller part as it is.
func dollars(v float64) string {
	cents := v * centsPerDollar
	switch {
	case math.Abs(v-math.Round(v)) < centsNear:
		return fmt.Sprintf("$%.0f", v)
	case math.Abs(cents-math.Round(cents)) < centsNear:
		return fmt.Sprintf("$%.2f", v)
	}
	return "$" + strconv.FormatFloat(v, 'f', -1, 64)
}

// The counts a price is written in: centsPerDollar finds whether a price is
// a whole number of cents, and centsNear is how near a whole number of cents
// counts as one.
const (
	centsPerDollar = 100
	centsNear      = 1e-6
)
