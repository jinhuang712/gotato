package window

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// compaction builds the rule of a compaction. A click unfolds the Recap the
// model wrote of what was closed, when there is one; what the model is sent
// in full stays in the Context view.
func (a *App) compaction(v *streamView, it *timeline.Item) {
	cv, text := v.cv, compactionText(it.Compaction)
	if it.Text == "" {
		a.compactionMenu(a.ruleWith(iconCompaction, text), cv, it)
		return
	}
	open := func() bool { return cv.open.Has(it.ID) }
	a.fold(folding{key: it.ID, open: open, cv: cv}, func(*ui.Animated) {
		line := ui.ButtonBase().Key("fold-" + it.ID).Label(text).Group().Children(func() {
			a.ruleWith(iconCompaction, text).Style(s.When(open, s.TextColor(a.look.text2)), s.GroupHover(s.TextColor(a.look.text2)))
		}).OnClick(func() { cv.toggle(it.ID) })
		a.compactionMenu(line, cv, it)
	}, func() { a.recapBlock(v, it.Text) })
}

// recapBlock builds the Recap the model wrote of what a compaction closed, as
// a quiet note in a filled block: its text in the secondary color at the size
// of the window's words, and its headings no larger, so that it does not read
// as a reply.
func (a *App) recapBlock(v *streamView, recap string) {
	theme := *v.theme
	theme.FontSize, theme.Text = sizeUI, a.look.text2
	for i := range theme.Headings {
		theme.Headings[i] = markdown.HeadingStyle{Size: 1, Weight: s.Weight(weightMedium), Color: a.look.text, Top: recapHeadTop, Bottom: recapHeadBottom}
	}
	opts := markdown.Options{Theme: &theme, Reveal: &shownAsItComes, ShareSelection: true}
	ui.Column().Selectable().Style(s.Radius(radiusBlock), s.Background(a.look.fill), s.Padding(gapLoose+2, toolPad)).Children(func() {
		markdown.Stream(func() string { return recap }, func() bool { return true }, &opts)
	})
}

// The room above and below a heading of a Recap, in ems: more above, so that
// a heading stands with what follows it.
const (
	recapHeadTop    = 0.9
	recapHeadBottom = 0.3
)

// compactionText says what a compaction did to the Context.
func compactionText(k *core.Compaction) string {
	if k == nil {
		return "Context compacted"
	}
	return fmt.Sprintf("Context compacted, %s to %s tokens", thousands(k.TokensBefore), thousands(k.TokensAfter))
}
