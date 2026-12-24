package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// shownAsItComes shows a reply's text the moment it arrives, with no pace
// and no fade that would lag behind the stream.
var shownAsItComes = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}

// replyLook is what a reply's Markdown is made with that changes while it
// shows: the size of its text, whether its code wraps, and the widest a
// column of its tables grows, in ems.
type replyLook struct {
	size   float32
	wrap   bool
	widest float32
}

// reply builds the model's reply as Markdown, which streams while the reply
// arrives. A reply cut off by an Interrupt is muted and says so. Its text
// is selected as one, and its menu copies and quotes it. Its tables fit the
// column, their cells wrapped. The Markdown reads its options as each block
// shows, so it is made anew when its look changes: the text size or the
// wrapping of code the person chose, or the widest its tables' columns may
// grow, as the toolkit lays a table out again only as a new view.
func (a *App) reply(v *streamView, it *timeline.Item) {
	cv := v.cv
	col := ui.Column().Style(s.Gap(gapLoose)).Selectable()
	a.replyMenu(col, cv, it)
	cutOff := func() bool {
		cv.state()
		return it.CutOff
	}
	widest := fitTables(col, func() string {
		cv.state()
		if it.Streaming {
			return ""
		}
		return it.Text
	}, v.theme)
	col.Children(func() {
		ui.DynamicOn(func() replyLook {
			size := a.prefs.bodySize()
			return replyLook{size: size, wrap: a.prefs.Get().WrapCode, widest: widest(size)}
		}, func(look replyLook) {
			theme := *v.theme
			theme.FontSize, theme.TableMaxColumn = look.size, look.widest
			opts := markdown.Options{Theme: &theme, Reveal: &shownAsItComes, ShareSelection: true, WrapCode: look.wrap}
			md := markdown.Stream(func() string {
				cv.state()
				return it.Text
			}, func() bool {
				cv.state()
				return !it.Streaming
			}, &opts)
			md.HighlightText(&ui.TextHighlight{
				Terms: func() []string { return v.spot.Get().search().needles },
				Current: func() int {
					if spot := v.spot.Get(); spot.item == it.ID && v.found.Get().move == a.find.moves.Get() {
						return spot.nth
					}
					return -1
				},
				Color: colors.found, CurrentColor: colors.foundNow,
			})
			md.Style(ui.LiveOpacity(func() float32 {
				if cutOff() {
					return alphaMuted
				}
				return 1
			}))
		})
		ui.Show(cutOff, func() { rule("Interrupted") })
	})
}
