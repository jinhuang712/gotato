package window

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the outline, in points.
const (
	// tickPitch is the room one line takes, ticksTall the most room the lines
	// take, and ticksLeast the fewest lines of a conversation with more
	// messages.
	tickPitch  = 10
	ticksTall  = 140
	ticksLeast = 3
	// ticksFade is how many lines fade at an end with messages past it.
	ticksFade = 3
	// tickWidth is how wide a line is, and tickHere that of the message in
	// view. tickInset is the room before both, and tickThick how thick they
	// are.
	tickWidth = 10
	tickHere  = 16
	tickInset = 9
	tickThick = 1.5
	// stepHeight is the height of a button under the lines, and stepIcon the
	// size of its icon.
	stepHeight = 22
	stepIcon   = 14
	// outlineLeft keeps the outline from the edge of the conversation,
	// outlineGap parts the lines from the buttons, and outlineInset is the
	// least room around the outline.
	outlineLeft  = 9
	outlineGap   = 6
	outlineInset = 24
	// dockRest is the height of the dock with an empty composer alone.
	dockRest = 108
	// outlineWidth is the width of the list of the messages, and outlineRows
	// the most rows it shows at once.
	outlineWidth = 280
	outlineRows  = 10
)

// How long the pointer rests on the outline before the list opens, so that
// one that passes by opens nothing, and how long the list waits for a pointer
// that left.
const (
	outlineOpens  = 120 * time.Millisecond
	outlineCloses = 200 * time.Millisecond
)

// ticksFor is how many lines stand for n messages in so much room: one for
// each, or as many as fit.
func ticksFor(n int, room float32) int {
	fit := int(min(room, ticksTall) / tickPitch)
	if n > fit && fit < ticksLeast {
		return 0
	}
	return min(n, fit)
}

// outline is the messages of the person in one conversation, as the view
// beside it shows them.
type outline struct {
	cv    *conversation
	index *ui.Memo[streamIndex]
	// size is the size of the stream, and window that of the window.
	size, window ui.Reader[ui.Size]
	// asked is the exchanges the messages start, and here the message in
	// view.
	asked *ui.Memo[[]int]
	here  *ui.Memo[int]
	// open says the list shows, and lit is the message whose line the pointer
	// is on, or -1.
	open *ui.Signal[bool]
	lit  *ui.Signal[int]
}

// outline builds the map of a conversation at the left of its column, once it
// has two messages: a line for each message of the person, the one in view
// darker, and under them the buttons to the message before and the next. The
// pointer on the lines opens the list of the messages.
func (a *App) outline(cv *conversation, index *ui.Memo[streamIndex], size ui.Reader[ui.Size]) {
	o := &outline{cv: cv, index: index, size: size, window: ui.Current().Size(), open: ui.NewSignal(false), lit: ui.NewSignal(-1)}
	o.asked = ui.NewMemoFunc(func() []int { return index.Get().asked() }, slices.Equal)
	o.here = ui.NewMemo(func() int {
		cv.place.Y()
		cv.place.MaxY()
		at, _ := o.at()
		return at
	})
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

// top is where the outline starts, in points from the top of the stream. It
// is in the middle over the dock at rest, and stays there as the dock grows,
// until the dock reaches it.
func (o *outline) top() float32 {
	tall := float32(o.ticks())*tickPitch + outlineGap + 2*stepHeight
	room := o.window.Get().Height - headerHeight - dockRest
	return min((room-tall)/2, o.size.Get().Height-outlineInset-tall)
}

// ticks is how many lines the outline draws: none where the margin beside
// the column has no room for them to stand clear of the text.
func (o *outline) ticks() int {
	size := o.size.Get()
	if (size.Width-columnWidth)/2 < outlineLeft+controlHeight+outlineInset {
		return 0
	}
	return ticksFor(len(o.asked.Get()), size.Height-2*(outlineInset+stepHeight)-outlineGap)
}

// first is the message of the first line. With more messages than lines, the
// one in view is in the middle, as far as the conversation goes.
func (o *outline) first() int {
	count := o.ticks()
	return max(0, min(o.here.Get()-count/2, len(o.asked.Get())-count))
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

// at is the message the top of the view is in, or on its way to, and whether
// the message itself stands there rather than what answers it.
func (o *outline) at() (message int, stands bool) {
	in, stands := ui.Untrack(o.cv.stands.reached), true
	if in < 0 {
		in, stands = o.cv.stands.inView()
	}
	message, _ = slices.BinarySearch(o.asked.Get(), in+1)
	return max(message-1, 0), stands
}

// step is the message one press goes to, up (-1) or down (1), and whether
// there is one. Within a long reply, up goes to its own message first.
func (o *outline) step(by int) (message int, ok bool) {
	at, stands := o.at()
	if by > 0 || stands {
		at += by
	}
	return at, at >= 0 && at < len(o.asked.Get())
}

// goTo glides to a message and closes the list.
func (o *outline) goTo(message int) {
	o.open.Set(false)
	if asked := o.asked.Peek(); message >= 0 && message < len(asked) {
		o.cv.stands.goTo(asked[message])
	}
}

// messageAt is the message of the line at y, in points from the first.
func (o *outline) messageAt(y float32) int {
	return o.first() + max(0, min(int(y/tickPitch), o.ticks()-1))
}

// click goes to the message of the line under the pointer, or opens the list
// when the keyboard pressed the lines.
func (o *outline) click() {
	if lit := o.lit.Peek(); lit >= 0 {
		o.goTo(lit)
		return
	}
	o.open.Set(true)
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
	ui.PopoverBase(lines, o.open, func(panel ui.Element) {
		a.floating(panel, radiusBlock).Style(s.Padding(panelPad), s.Width(outlineWidth), outlineMotion).OnHover(hover)
		a.outlineList(o)
	}, ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: panelGap})
}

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

// hover returns what the lines and the list tell of the pointer: the list
// opens once it rests on them, and closes once it has left both.
func (o *outline) hover() func(in bool) {
	c := ui.Current()
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	return func(in bool) {
		cancel()
		wait := outlineCloses
		if in {
			wait = outlineOpens
		}
		cancel = c.After(wait, func() { o.open.Set(in) })
	}
}

// outlineList builds the list of the messages, each as its first line. It
// opens with the one whose line is under the pointer in the middle, which is
// filled, or else the one in view, and fades toward an end with more.
func (a *App) outlineList(o *outline) {
	list := ui.List(o.asked.Get, func(in int) int { return in }, func(in int, row ui.ListRow) {
		here := func() bool { return o.here.Get() == row.Index() }
		ui.ButtonBase().Key("outline-"+o.index.Peek().messages[in]).
			Style(s.Width(s.Fill), s.Height(menuRow), s.Padding(0, menuPad), s.Radius(radiusControl-2), s.FontSize(sizeUI), s.TextColor(a.look.text2), rowGround,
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
			list.Reveal(lit, -menuRow, 3*menuRow)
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

// asked is the exchanges a message of the person starts, which is all but
// what stands before the first.
func (ix streamIndex) asked() []int {
	var out []int
	for i, e := range ix.exchanges {
		if ix.rows[e.from].asks() {
			out = append(out, i)
		}
	}
	return out
}

// title is the first line of the message of an exchange, as a person reads
// it.
func (ix streamIndex) title(in int) string {
	if in >= len(ix.exchanges) {
		return ""
	}
	it := ix.rows[ix.exchanges[in].from].item
	line, _, _ := strings.Cut(strings.TrimSpace(contract.PlainMarks(it.Text, it.Files)), "\n")
	return line
}

// upTo is the numbers from 0 up to n, not included.
func upTo(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}
