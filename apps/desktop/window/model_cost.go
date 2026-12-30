package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The steps a cost is written in: as many $ as costSteps at most, one more
// from each of costBounds on, in dollars per million tokens of inputParts parts
// input to one part output, as a request of an agent reads far more than
// it writes.
const (
	costSteps  = 4
	inputParts = 3
)

var costBounds = [costSteps - 1]float64{1, 5, 10}

// costMarks builds what a model costs as one to four $, the exact rates in its
// tooltip; nothing when its rates are not known.
func costMarks(r *contract.Rates) {
	if r == nil {
		return
	}
	n := dollarSigns(*r)
	rates := tipWords{lead: "Per million tokens", values: []tipValue{{"Input", price(r.Input)}, {"Output", price(r.Output)}}}
	tellValues(ui.Row().Label(rates.String()), func() tipWords { return rates }).Children(func() {
		for i := range costSteps {
			ink := colors.text2
			if i >= n {
				ink = colors.line2
			}
			ui.Text("$").Style(s.FontSize(sizeCaption), s.TextColor(ink), s.SingleLine(true))
		}
	})
}

// dollarSigns is how many $ of costSteps a model's rates come to.
func dollarSigns(r contract.Rates) int {
	blend := (inputParts*r.Input + r.Output) / (inputParts + 1)
	n := 1
	for _, bound := range costBounds {
		if blend >= bound {
			n++
		}
	}
	return n
}
