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
	cv.foldAround(key, open, func(shown *ui.Animated) {
		head(shown)
		folded(shown, s.Padding(gapTight, 0, 0, 0), body)
	})
}

// foldAround is a fold that build lays out, given how far it is open: what stays is
// built as it is, and what opens and closes with folded.
func (cv *conversation) foldAround(key string, open func() bool, build func(shown *ui.Animated)) {
	shown := ui.AnimateTo(func() float32 {
		if open() {
			return 1
		}
		return 0
	}, foldMotion)
	ui.Column().Key("unfold-" + key).Children(func() { build(shown) })
	// [IMPORTANT] a fold the person turned keeps the line they clicked under the pointer: without it a list that follows its end slides as the fold grows.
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

// folded builds what is as high as shown says a fold is open, and is gone once it is
// closed. room is the room around body, which opens and closes with it.
func folded(shown *ui.Animated, room s.Attr, body func()) {
	ui.Show(func() bool { return shown.Get() > 0 }, func() {
		var inner ui.Element
		clip := ui.Column().Style(s.NoShrink(true)).Children(func() {
			inner = ui.Column().Style(s.NoShrink(true), room).Children(body)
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
}

// foldChevronSize is the size of a fold chevron icon, in points, and quarterTurn
// how far it turns as what it folds opens, in degrees.
const (
	foldChevronSize = iconSize - 4
	quarterTurn     = 90
)

// foldChevron builds the chevron of a line that work folds to, which turns
// as far as shown says the lines are open.
func foldChevron(shown *ui.Animated) {
	ui.Icon(iconChevronRight).Style(s.Width(foldChevronSize), s.Height(foldChevronSize), ui.LivePose(func() s.Transform {
		return s.Transform{Rotate: quarterTurn * shown.Get()}
	}))
}
