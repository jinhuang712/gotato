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

// helpersOf returns what the sub-agents of a conversation used as the Daemon last
// said it, made the first time its Cost view opens.
func helpersOf(d *daemon, cv *conversation) *mirror[helperCost] {
	if cv.helpers == nil {
		// [LIMITATION] what could not be read stays as it was, and is asked for again with the next request.
		cv.helpers = newMirror(d, always(func(daemon Backend, ctx context.Context) (helperCost, error) {
			helpers, err := daemon.Helpers(ctx, cv.id)
			return helperCostOf(helpers), err
		}), func(error) {})
	}
	return cv.helpers
}

// followHelpers reads what the sub-agents of a conversation used as the view
// opens, at every request of the conversation and once its Run settled.
func followHelpers(d *daemon, cv *conversation, requests func() int) {
	helpers := helpersOf(d, cv)
	ui.OnCleanup(helpers.leave)
	type moment struct {
		requests int
		running  bool
	}
	now := func() moment { return moment{requests(), cv.run().Running} }
	ui.Watch(now, func(moment, moment) { helpers.reload() })
}

// helpersLine says what the sub-agents used, under how the total splits, and
// nothing for a conversation that started none.
func (v *costView) helpersLine() {
	ui.DynamicOn(v.cv.helpers.Get, func(sum helperCost) {
		if sum.count == 0 {
			return
		}
		ui.Row().Key("helpers").Label("Sub-agents").Tooltip("What the sub-agents this conversation started used, and those they started").
			Style(s.Height(controlHeight), s.Gap(gapLoose), s.NoShrink(true), s.Margin(gapTight-inspectionGap, 0, inspectionGap-gapTight, 0)).Children(func() {
			iconIn(iconHelpers, colors.text2, iconSize)
			ui.Text("Sub-agents").Style(s.FontSize(sizeUI), s.SingleLine(true))
			figures(grouped(sum.count), colors.muted)
			label("Not in the total")
			ui.Spacer()
			tokens := grouped(int(sum.tokens)) + " tokens"
			if sum.unpriced {
				figures("Price not known", colors.muted)
				figures(tokens, colors.text).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium))
				return
			}
			figures(tokens, colors.muted)
			figures(money(sum.cost), colors.text).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium))
		})
	})
}
