package window

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// standing moves a conversation's stream by itself. A message that arrives
// glides to the top of the view, with room under it for what comes. The view
// follows the work once it outgrows that room. When the model speaks, the
// work folds, the message is at the top again and the text is written under
// it; a text longer than the view runs on below it, so that a person reads it
// from its start. Once the person scrolls, nothing moves until they come back
// or send a message.
type standing struct {
	list *ui.ListElement[string, string]
	// scroll is how far the stream is scrolled.
	scroll *ui.ScrollState
	// running says a Run goes.
	running func() bool
	// soon runs fn once the rows that changed are laid out, and folded once
	// work that starts to fold is folded.
	soon, folded func(fn func())

	// top is the message at the top, which has the room, and el is what its
	// exchange is drawn in while it is made.
	top *ui.Signal[string]
	el  ui.Element
	// coming says a message arrived and is about to glide there.
	coming *ui.Signal[bool]
	// sending says the person sent a message that has not arrived: it goes to
	// the top wherever they scrolled.
	sending bool
	// newest is the last message of the person, and read says the history
	// was read when it was last seen, so that another one arrived since.
	newest string
	read   bool
	// index is the rows as they last were, and text is the text the model
	// writes or wrote last, when it does not work on under it.
	index streamIndex
	text  string
}

// atOnce is the glide of a list that keeps up with a fold.
var atOnce = ui.Animation{Duration: time.Nanosecond}

// newStanding returns the standing of a conversation not yet read.
func newStanding() *standing { return &standing{top: ui.NewSignal(""), coming: ui.NewSignal(false)} }

// changed moves the stream as its rows change, before they are laid out.
func (p *standing) changed(ix streamIndex, read bool) {
	was, stood := p.text, p.follows()
	came := p.arrived(ix, read)
	p.index, p.text = ix, lastText(ix.rows)
	switch {
	case came && (stood || p.sending):
		p.sending = false
		p.list.HoldPlace()
		p.coming.Set(true)
		p.soon(func() {
			p.toTop(ui.Smooth)
			p.coming.Set(false)
		})
	case !stood:
	case p.text != "" && p.text != was:
		// Following its end while the work folds away brings the message
		// down to the top. A glide would lag behind the fold, and take the
		// text out of view and back.
		p.followEnd()
		p.list.FollowAnimation(atOnce)
		text := p.text
		p.folded(func() {
			p.list.FollowAnimation(ui.Smooth)
			if p.text == text && p.follows() {
				p.toTop()
			}
		})
	case !p.atTop():
	case p.text == "" && p.running():
		p.followEnd()
	default:
		p.list.HoldPlace()
	}
}

// arrived reports whether a message of the person came, or the conversation
// opened while its Run goes, and gives the message the room.
func (p *standing) arrived(ix streamIndex, read bool) bool {
	newest := ix.newest()
	// A conversation that went back shows an earlier message as its last,
	// which did not arrive.
	_, here := ix.at[p.newest]
	came := newest != "" && newest != p.newest && (p.running() || p.read && (here || p.newest == ""))
	p.newest, p.read = newest, read
	if came {
		p.top.Set(newest)
	}
	return came
}

// follows reports whether the stream moves by itself: it shows its end, or
// the message at the top, or is on its way there.
func (p *standing) follows() bool {
	return ui.Untrack(p.list.AtEnd) || ui.Untrack(p.scroll.Scrolling) || p.atTop()
}

// moves reports whether the stream is on its way to a message that arrived.
func (p *standing) moves() bool { return p.coming.Get() || p.scroll.Scrolling() }

// atTop reports whether the message is at the top of the view.
func (p *standing) atTop() bool {
	if !p.el.Valid() || !p.list.Valid() {
		return false
	}
	return math.Abs(float64(p.el.LayoutBounds().Y-p.list.LayoutBounds().Y-streamPad)) < 1
}

// toTop puts the message at the top of the view.
func (p *standing) toTop(a ...ui.Animation) {
	if at, ok := p.index.of(p.top.Peek()); ok && p.list.Valid() {
		p.list.ScrollTo(at, s.Start, a...)
	}
}

// followEnd shows the end of the stream, and follows it from then on.
func (p *standing) followEnd() {
	// [IMPORTANT] the list's own ScrollToEnd goes to the row that is last as it is called: what arrives before the next frame then lies past it, and the list stops following.
	if p.list != nil && p.list.Valid() {
		p.list.FollowEnd()
	}
}

// lastText is the key of the text at the end of the rows, or "" when the
// model works on under it. What a Run does after its answer is no work.
func lastText(rows []streamRow) string {
	n := len(rows)
	if n > 1 && rows[n-1].live && len(rows[n-1].work) == 0 && rows[n-2].item != nil && stands(rows[n-2].item) {
		n--
	}
	if n > 0 && rows[n-1].item != nil && isText(rows[n-1].item) {
		return rows[n-1].key()
	}
	return ""
}

// stand lets the conversation's standing move the list as its rows change.
func (a *App) stand(cv *conversation, index *ui.Memo[streamIndex]) {
	c, p := ui.Current(), cv.stands
	p.list, p.scroll = cv.list, cv.place
	p.running = func() bool { return cv.live.Peek().Run().Running }
	p.soon = func(fn func()) { c.After(0, fn) }
	p.folded = func(fn func()) { c.After(foldTime, fn) }
	ui.Effect(func() {
		ix, read := index.Get(), cv.read.Get()
		ui.Untrack(func() bool {
			p.changed(ix, read)
			return true
		})
	})
}
