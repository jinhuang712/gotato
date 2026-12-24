package window

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// sizeHint builds the block over the composer that suggests a size: what it
// would change, what that would have saved and cost, and the two answers.
func (a *App) sizeHint() {
	hint := ui.NewMemoFunc(func() contract.SoftCeiling { size, _ := a.sizes.hinted(); return size }, func(x, y contract.SoftCeiling) bool {
		return x.Model == y.Model && x.Tokens == y.Tokens && (x.Suggested == y.Suggested || x.Suggested != nil && y.Suggested != nil && *x.Suggested == *y.Suggested)
	})
	ui.DynamicOn(hint.Get, func(size contract.SoftCeiling) {
		if size.Suggested == nil {
			return
		}
		f := a.newForm()
		use := func() {
			f.asks()
			a.sizes.set(size.Model, size.Suggested.Tokens, func(err error) {
				if err != nil {
					f.refused(sizeFailed, err)
				}
			})
		}
		block().Key("size-hint").Style(s.Padding(gapLoose, gapTight, gapLoose, blockPad)).Children(func() {
			ui.Row().Style(s.Gap(gapLoose)).Children(func() {
				ui.Icon(iconCompaction).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start), s.TextColor(colors.text2))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(sizeQuestion(a.catalog.name(size.Model), size)).Style(s.FontSize(sizeUI), s.TextColor(colors.text), s.MaxLines(2))
					ui.Row().Style(s.Gap(figureGap)).Children(func() { sizeFigures(*size.Suggested) })
					ui.Show(func() bool { return f.problem.Get() != "" }, func() {
						ui.Text(f.problem).Style(s.FontSize(sizeCaption), s.TextColor(colors.bad), s.MaxLines(2))
					})
				})
				textButton("use-size", "Use "+thousands(size.Suggested.Tokens), nil, nil).
					Style(s.NoShrink(true), s.TextColor(colors.text), s.Background(colors.fill2)).
					OnClick(use)
				iconButton("leave-size", iconClose, "Dismiss").Style(s.NoShrink(true)).OnClick(func() { a.sizes.putAway(size.Model) })
			})
		})
	})
}

// sizeQuestion asks for the size suggested in place of the one in force.
func sizeQuestion(name string, size contract.SoftCeiling) string {
	question := fmt.Sprintf("Compact %s at %s", name, thousands(size.Suggested.Tokens))
	if size.Tokens > 0 {
		question += " instead of " + thousands(size.Tokens)
	}
	return question + "?"
}

// figureGap is the room between two figures of a suggested size.
const figureGap = 14

// sizeFigures builds what the size would have changed in the person's past
// conversations, each a label and its figure. The saving is green.
func sizeFigures(suggested contract.SuggestedCeiling) {
	figure := func(label string, share float64, ink s.Color) {
		ui.Row().Style(s.Gap(gapTight), s.NoShrink(true)).Children(func() {
			ui.Text(label).Style(s.FontSize(sizeCaption), s.TextColor(colors.text2), s.SingleLine(true))
			ui.Text(changeOf(share)).Style(s.FontSize(sizeCaption), s.FontFeatures("tnum"), s.TextColor(ink), s.SingleLine(true))
		})
	}
	figure("Cost", -suggested.CostLess, colors.ok)
	figure("Time", suggested.TimeMore, colors.text)
	figure("Compactions", suggested.CompactionsMore, colors.text)
}
