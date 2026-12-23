package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// fold builds what opens and closes under a line of the conversation: key names
// it among its siblings, open says whether it is open, which the fold follows,
// and head builds the line, given how far the fold is open, from 0 to 1, to turn
// its chevron. body builds what the fold holds, which grows into view as it opens
// and shrinks away as it closes, and runs each time the fold starts to open.
func (cv *conversation) fold(key string, open func() bool, head func(shown *ui.Animated), body func()) {
	shown := ui.AnimateTo(func() float32 {
		if open() {
			return 1
		}
		return 0
	}, foldMotion)
	ui.Column().Key("unfold-" + key).Children(func() {
		head(shown)
		ui.Show(func() bool { return shown.Get() > 0 }, func() {
			var inner ui.Element
			clip := ui.Column().Style(s.NoShrink(true)).Children(func() {
				inner = ui.Column().Style(s.NoShrink(true), s.Padding(gapTight, 0, 0, 0)).Children(body)
			})
			height := inner.Size()
			clip.Style(s.Dynamic(func() s.Attr {
				at := shown.Get()
				if at >= 1 {
					return s.Attr{}
				}
				return s.Of(s.Overflow(s.ClipY), s.Height(at*height.Get().Height))
			}))
		})
	})
	// [IMPORTANT] a fold the person turned keeps the line they clicked
	// under the pointer: without it a list that follows its end slides as
	// the fold grows.
	ui.Effect(func() {
		at, target := shown.Get(), shown.Target()
		switch {
		case !cv.held[key]:
		case at == target:
			delete(cv.held, key)
		default:
			cv.holdPlace()
		}
	})
}
