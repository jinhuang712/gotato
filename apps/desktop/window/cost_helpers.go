package window

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// iconHelpers is the sub-agents a conversation started: one that leads to two.
var iconHelpers = icon(`<circle cx="4" cy="8" r="1.9"/><circle cx="12" cy="4" r="1.9"/><circle cx="12" cy="12" r="1.9"/><path d="M5.7 7.2 10.3 4.8M5.7 8.8l4.6 2.4"/>`)

// helperCost is what the sub-agents of a conversation used together, which is no
// part of the conversation's own total.
type helperCost struct {
	count  int
	tokens uint64
	cost   float64
	// unpriced says a model of theirs has no rates, so cost is not all of it.
	unpriced bool
}

func helperCostOf(helpers []contract.Helper) helperCost {
	sum := helperCost{count: len(helpers)}
	for _, helper := range helpers {
		for _, usage := range helper.Usage {
			sum.tokens += usage.InputTokens + usage.OutputTokens
			sum.cost += usage.Cost
			sum.unpriced = sum.unpriced || !usage.Priced
		}
	}
	return sum
}

// followHelpers reads what the sub-agents used as the view opens, at every
// request of the conversation and once its Run settled. The last one known
// stands until the next arrives, and when that fails.
func (v *costView) followHelpers() {
	a, cv := v.a, v.cv
	if a.daemon.Backend == nil {
		return
	}
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	type moment struct {
		requests int
		running  bool
	}
	now := func() moment { return moment{len(v.series.Get().requests), cv.state().Run().Running} }
	ui.Watch(now, func(moment, moment) {
		cancel()
		ctx, stop := context.WithCancel(a.daemon.ctx)
		cancel = stop
		go func() {
			helpers, err := a.daemon.Helpers(ctx, cv.id)
			if err != nil {
				return
			}
			a.daemon.post(func() {
				// [DATA-LOSS] a superseded reading cannot replace a newer one.
				if ctx.Err() == nil {
					cv.helpers.Set(helperCostOf(helpers))
				}
			})
		}()
	})
}

// helpersLine says what the sub-agents used, under how the total splits, and
// nothing for a conversation that started none.
func (v *costView) helpersLine() {
	a := v.a
	ui.DynamicOn(v.cv.helpers.Get, func(sum helperCost) {
		if sum.count == 0 {
			return
		}
		ui.Row().Key("helpers").Label("Sub-agents").Tooltip("What the sub-agents this conversation started used, and those they started").
			Style(s.Height(controlHeight), s.Gap(gapLoose), s.NoShrink(true), s.Margin(gapTight-contextGap, 0, contextGap-gapTight, 0)).Children(func() {
			a.mark(iconHelpers, a.look.text2, iconSize)
			ui.Text("Sub-agents").Style(s.FontSize(sizeUI), s.SingleLine(true))
			a.figures(grouped(sum.count), a.look.muted)
			a.label("Not in the total")
			ui.Spacer()
			tokens := grouped(int(sum.tokens)) + " tokens"
			if sum.unpriced {
				a.figures("Price not known", a.look.muted)
				a.figures(tokens, a.look.text).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium))
				return
			}
			a.figures(tokens, a.look.muted)
			a.figures(money(sum.cost), a.look.text).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium))
		})
	})
}
