package window

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes that place the outline and say how many lines it has, in points.
const (
	// tickPitch is the room one line takes, ticksTall the most room the lines
	// take, and ticksLeast the fewest lines of a conversation with more
	// messages.
	tickPitch  = 10
	ticksTall  = 140
	ticksLeast = 3
	// stepHeight is the height of a button under the lines.
	stepHeight = 22
	// outlineLeft keeps the outline from the edge of the conversation,
	// outlineGap parts the lines from the buttons, and outlineInset is the
	// least room around the outline.
	outlineLeft  = 9
	outlineGap   = 6
	outlineInset = 24
	// dockRest is the height of the dock with an empty composer alone.
	dockRest = 108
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

// outlineOf returns the outline of a conversation in a stream of size, with its
// list closed.
func outlineOf(cv *conversation, index *ui.Memo[streamIndex], size ui.Reader[ui.Size]) *outline {
	o := &outline{cv: cv, index: index, size: size, window: ui.Current().Size(), open: ui.NewSignal(false), lit: ui.NewSignal(-1)}
	o.asked = ui.NewMemoFunc(func() []int { return index.Get().asked() }, slices.Equal)
	o.here = ui.NewMemo(func() int {
		cv.place.Y()
		cv.place.MaxY()
		at, _ := o.at()
		return at
	})
	return o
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
