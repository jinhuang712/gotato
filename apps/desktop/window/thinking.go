package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// thinkingLine builds the model's reasoning as one line that unfolds:
// "Thinking" while it arrives, and how long it took once the reply follows.
// Dots move after the word while the mark at is the one that moves. place builds
// the line it is given where the line stands.
func thinkingLine(v *streamView, it *timeline.Item, at markAt, place func(line func())) {
	cv := v.cv
	open := func() bool { return cv.open.Has(it.ID) }
	cv.fold(it.ID, open, func(*ui.Animated) {
		place(func() {
			line := ui.ButtonBase().Key("fold-"+it.ID).Style(s.AlignSelf(s.Start), s.Height(toolRow), s.Gap(gapTight), s.FontSize(sizeUI),
				s.TextColor(colors.text2), s.When(open, s.TextColor(colors.text)), s.Hover(s.TextColor(colors.text)))
			line.Children(func() {
				ui.Text(func() string {
					cv.state()
					return thoughtLabel(it)
				}).Style(s.SingleLine(true))
				movingSquares(v, at, motionThinking)
			})
			line.OnClick(func() {
				cv.toggle(it.ID)
			})
		})
	}, func() {
		ui.Text(func() string {
			cv.state()
			return it.Text
		}).Selectable().Style(s.FontSize(sizeUI), s.LineHeight(lineHeight), s.TextColor(colors.text2), s.Padding(gapLoose, toolPad), s.Radius(radiusBlock), s.Background(colors.fill))
	})
}

// thoughtLabel is the line of the model's reasoning.
func thoughtLabel(it *timeline.Item) string {
	if it.Streaming {
		return "Thinking"
	}
	if took := seconds(it.Elapsed); took != "" {
		return "Thought for " + took
	}
	return "Thought"
}
