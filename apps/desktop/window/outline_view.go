package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes the outline is drawn with, in points.
const (
	// ticksFade is how many lines fade at an end with messages past it.
	ticksFade = 3
	// tickWidth is how wide a line is, and tickHere that of the message in
	// view. tickInset is the room before both, and tickThick how thick they
	// are.
	tickWidth = 10
	tickHere  = 16
	tickInset = 9
	tickThick = 1.5
	// stepIcon is the size of the icon of a button under the lines.
	stepIcon = 14
	// outlineWidth is the width of the list of the messages, and outlineRows
	// the most rows it shows at once.
	outlineWidth = 280
	outlineRows  = 10
	// outlineClear is how many rows the list brings into view for the line
	// under the pointer: that of its message, and one on either side.
	outlineClear = 3
)

// alphaTick is how strong a line is drawn while its message is not in view.
const alphaTick = 0.2

// tickMotion is how the darker line moves on, and outlineMotion how the list
// comes out of the lines.
var (
	tickMotion    = ui.Animate(&ui.Transition{Animation: foldMotion, Opacity: true, Width: true})
	outlineMotion = s.Of(
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: panelTime, Ease: ui.EaseOut}, ExitDuration: panelExitTime, Opacity: true, Pose: true}),
		s.Enter(s.Opacity(0), s.X(-panelRise)),
		s.Exit(s.Opacity(0), s.X(-panelRise)),
	)
)

// outline builds the map of a conversation at the left of its column, once it
// has two messages: a line for each message of the person, the one in view
// darker, and under them the buttons to the message before and the next. The
// pointer on the lines opens the list of the messages.
func (a *App) outline(cv *conversation, index *ui.Memo[streamIndex], size ui.Reader[ui.Size]) {
	o := outlineOf(cv, index, size)
	ui.Show(func() bool { return len(o.asked.Get()) > 1 && o.ticks() > 0 }, func() {
		ui.Column().Key("outline").Style(s.Position(s.Absolute), s.Left(outlineLeft), s.Gap(outlineGap), s.Top(o.top)).OnScroll(func(ev ui.ScrollEvent) bool {
			_, dy := ev.Distance()
			return cv.list.ScrollBy(dy)
		}).Children(func() {
			a.outlineTicks(o)
			ui.Column().Children(func() {
				a.outlineStep(o, -1, iconFold, "Previous message")
				a.outlineStep(o, 1, iconDown, "Next message")
			})
		})
	})
}

// outlineTicks builds the lines. A click on one goes to its message; the
// keyboard opens the list.
func (a *App) outlineTicks(o *outline) {
	hover := o.hover()
	lines := ui.ButtonBase().Key("outline-lines").Label("Messages").Style(s.Direction(s.Vertical), s.Align(s.Start), s.Radius(radiusControl), s.Width(controlHeight))
	lines.OnPointerMove(func(_, y float32) { o.lit.Set(o.messageAt(y)) })
	lines.OnHover(func(in bool) {
		if !in {
			o.lit.Set(-1)
		}
		hover(in)
	})
	lines.OnClick(o.click)
	lines.Children(func() {
		ui.For(func() []int { return upTo(o.ticks()) }, func(tick int) int { return tick }, func(tick int) {
			ui.Row().Style(s.Height(tickPitch), s.Padding(0, 0, 0, tickInset)).Children(func() {
				ui.Box().Style(s.Height(tickThick), s.Radius(tickThick/2), s.Background(a.look.text), tickMotion,
					s.Opacity(func() float32 { return o.ink(tick) }), s.Width(func() float32 { return o.width(tick) }))
			})
		})
	})
	a.popups.popover(lines, o.open, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(s.Padding(panelPad), s.Width(outlineWidth), outlineMotion).OnHover(hover)
		a.outlineList(o)
	}, ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: panelGap})
}

// strength is how strong the line at tick is drawn, from 0 to 1: the lines
// fade toward an end with messages past it.
func (o *outline) strength(tick int) float32 {
	count, first := o.ticks(), o.first()
	out := ticksFade + 1
	if first > 0 {
		out = min(out, tick+1)
	}
	if first+count < len(o.asked.Get()) {
		out = min(out, count-tick)
	}
	return float32(out) / (ticksFade + 1)
}

// ink is how strong the line at tick is drawn.
func (o *outline) ink(tick int) float32 {
	switch o.first() + tick {
	case o.here.Get():
		return 1
	case o.lit.Get():
		return alphaSecond
	}
	return alphaTick * o.strength(tick)
}

// width is how wide the line at tick is.
func (o *outline) width(tick int) float32 {
	if o.first()+tick == o.here.Get() {
		return tickHere
	}
	return tickWidth
}

// outlineList builds the list of the messages, each as its first line. It
// opens with the one whose line is under the pointer in the middle, which is
// filled, or else the one in view, and fades toward an end with more.
func (a *App) outlineList(o *outline) {
	list := ui.List(o.asked.Get, func(in int) int { return in }, func(in int, row ui.ListRow) {
		here := func() bool { return o.here.Get() == row.Index() }
		ui.ButtonBase().Key("outline-"+o.index.Peek().messages[in]).
			Style(s.Width(s.Fill), s.Height(menuRow), s.Padding(0, menuPad), s.Radius(radiusPick), s.FontSize(sizeUI), s.TextColor(a.look.text2), rowGround,
				s.When(here, s.TextColor(a.look.text), s.FontWeight(weightMedium)), s.When(func() bool { return o.lit.Get() == row.Index() }, s.Background(a.look.fill2))).
			FocusRing(false).OnClick(func() { o.goTo(row.Index()) }).
			Children(func() {
				ui.Text(func() string { return o.index.Get().title(in) }).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextAlign(s.Start))
			})
	}).RowHeight(menuRow)
	list.Style(s.Height(func() float32 { return float32(min(len(o.asked.Get()), outlineRows)) * menuRow }))
	place := ui.NewScrollState()
	list.TrackScroll(place)
	fadeMore(list.Element, place, menuRow)
	ui.Watch(o.lit.Get, func(lit, _ int) {
		if lit >= 0 {
			// With a row on either side, it is clear of the fade.
			list.Reveal(lit, -menuRow, outlineClear*menuRow)
		}
	})
	// The watch scrolls as it is made, and the last scroll counts.
	at := o.lit.Peek()
	if at < 0 {
		at = o.here.Peek()
	}
	list.ScrollTo(at, s.Center)
}

// outlineStep builds the button that goes one message up or down.
func (a *App) outlineStep(o *outline, by int, svg *ui.SVG, label string) {
	none := func() bool {
		o.here.Get()
		o.cv.place.Y()
		_, ok := o.step(by)
		return !ok
	}
	a.iconButtonOf(label, svg, label, stepHeight, stepIcon).Disabled(none).Style(s.TextColor(a.look.muted), s.Hover(s.TextColor(a.look.text2)), s.Disabled(s.Opacity(alphaMuted))).
		OnClick(func() {
			if to, ok := o.step(by); ok {
				o.goTo(to)
			}
		})
}
