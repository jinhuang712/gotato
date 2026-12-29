package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// edgeFade is how far, in points, the text fades as it scrolls under the
// header and behind the dock.
const edgeFade = 16

// straightDown is the angle of a gradient from top to bottom, in degrees.
const straightDown = 180

// toolBodyMax is the tallest a block of output gets before it scrolls, in
// points, and toolPad the room left and right in it.
const (
	toolBodyMax = 280
	toolPad     = 12
)

// fadeEdges fades a list's text out over edgeFade at its top and bottom
// edges, so that nothing is cut by a hard line, and fits the fade to the
// list's height as it changes.
func fadeEdges(list ui.Element) {
	size := list.Size()
	ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) { maskEnds(list, h, edgeFade, 1, 1) })
}

// fadeMore fades a list out over reach toward an end with more past it. An
// end that is in view stays clear, and the fade comes as the list scrolls
// away from it.
func fadeMore(list ui.Element, place *ui.ScrollState, reach float32) {
	type ends struct{ height, over, under float32 }
	size := list.Size()
	ui.Watch(func() ends {
		return ends{size.Get().Height, min(place.Y()/reach, 1), min((place.MaxY()-place.Y())/reach, 1)}
	}, func(e, _ ends) { maskEnds(list, e.height, reach, e.over, e.under) })
}

// scrolling builds a view of what fn builds that scrolls once it is taller
// than most, and fades toward an end with more past it.
func scrolling(most float32, fn func()) ui.Element {
	place := ui.NewScrollState()
	view := ui.ScrollView().Style(s.MaxHeight(most)).Children(fn)
	view.TrackScroll(place)
	fadeMore(view, place, edgeFade)
	return view
}

// maskEnds fades a list of the given height over reach at both ends: at 1
// nothing is left at the very edge, and at 0 nothing fades.
func maskEnds(list ui.Element, height, reach, over, under float32) {
	if height <= 2*reach {
		list.Mask()
		return
	}
	solid := s.RGB(0, 0, 0)
	at := reach / height
	list.Mask(ui.Mask{Image: ui.LinearGradient{Angle: straightDown, Stops: []ui.GradientStop{
		{Color: solid.Alpha(1 - over)}, {Color: solid, At: at}, {Color: solid, At: 1 - at}, {Color: solid.Alpha(1 - under), At: 1},
	}}})
}

// outputBlockLive builds a filled block of text in the code font that follows
// what text reads, can be selected, scrolls once it is taller than toolBodyMax,
// and follows the bottom edge while live reports true and the reader has not
// scrolled up.
func outputBlockLive(text func() string, live func() bool) *ui.ScrollState {
	view := ui.ScrollView().Style(s.MaxHeight(toolBodyMax), s.Radius(radiusBlock), s.Background(colors.fill))
	var place *ui.ScrollState
	if live != nil {
		type scrollPos struct{ y, maxY float32 }
		place = ui.NewScrollState()
		view.TrackScroll(place)
		following := true
		const endSlack = 8
		ui.Watch(func() scrollPos { return scrollPos{place.Y(), place.MaxY()} }, func(now, prev scrollPos) {
			if now.y != prev.y {
				following = now.maxY-now.y <= endSlack || (prev.maxY > 0 && prev.maxY-now.y <= endSlack)
			}
			if now.maxY > prev.maxY && following && ui.Untrack(live) {
				place.ScrollTo(0, now.maxY)
			}
		})
	}
	view.Children(func() {
		ui.Text(text).Selectable().Style(s.Font("monospace"), s.FontSize(sizeCode), s.LineHeight(lineHeight), s.TextColor(colors.text2), s.Padding(gapLoose+2, toolPad))
	})
	return place
}
