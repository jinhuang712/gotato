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
	// running says a Run goes.
	running func() bool
	// folded runs fn once work that starts to fold is folded.
	folded func(fn func())

	// top is the message that has the room, and made is what each exchange
	// that is made is drawn in.
	top  *ui.Signal[string]
	made map[string]ui.Element
	// holds is the rows of each exchange that is made, as high as they are
	// whatever room the exchange has.
	holds map[string]ui.Element
	glide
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
	// stay is where the rows that come put a message, and left where the
	// person left the conversation as it stands for another version.
	stay, left spot
}

// spot is a message and how far it is under the top of the view.
type spot struct {
	key string
	y   float32
}

// atOnce is the glide of a list that keeps up with a fold.
var atOnce = ui.Animation{Duration: time.Nanosecond}

// newStanding returns the standing of a conversation not yet read.
func newStanding() *standing {
	return &standing{top: ui.NewSignal(""), made: map[string]ui.Element{}, holds: map[string]ui.Element{}, on: ui.NewSignal(false)}
}

// changed moves the stream as its rows change, before they are laid out.
func (p *standing) changed(ix streamIndex, read bool) {
	if p.stays(ix) {
		p.read = read
		return
	}
	was, stood := p.text, p.follows()
	came := p.arrived(ix, read)
	p.index, p.text = ix, lastText(ix.rows)
	switch {
	case came && (stood || p.sending):
		p.sending = false
		p.glideTo(p.newest)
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
				p.toTop(p.top.Peek())
			}
		})
	case !p.atTop():
	case p.text == "" && p.running():
		p.followEnd()
	default:
		p.list.HoldPlace()
	}
}

// leaves keeps where the person is, to come back to.
func (p *standing) leaves() {
	in := ui.Untrack(func() int {
		in, _ := p.inView()
		return in
	})
	p.left = spot{}
	if in < len(p.index.messages) {
		p.left.key = p.index.messages[in]
		p.left.y, _ = p.under(p.left.key)
	}
}

// keeps puts the message to, once its rows come, where the message from is.
func (p *standing) keeps(from, to string) {
	y, _ := p.under(from)
	p.stay = spot{key: to, y: y}
}

// returns puts the stream, once its rows come, where the person left it.
func (p *standing) returns() { p.stay = p.left }

// stays puts the message of stay at its place as its rows come, and reports
// whether it did. The newest message gets the room, so that a short version
// holds that place as a long one does.
func (p *standing) stays(ix streamIndex) bool {
	at, ok := ix.of(p.stay.key)
	if !ok {
		return false
	}
	y := p.stay.y
	p.stay = spot{}
	p.index, p.text, p.newest = ix, lastText(ix.rows), ix.newest()
	p.top.Set(p.newest)
	p.on.Set(false)
	p.list.HoldPlace()
	p.list.Reveal(at, -y, p.tall())
	return true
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
	if p.on.Peek() {
		return p.to == p.top.Peek()
	}
	return ui.Untrack(p.list.AtEnd) || p.atTop()
}

// goTo glides to the message of an exchange, as the person asked. The newest
// message gets the room, so that it can stand at the top as any other.
func (p *standing) goTo(in int) {
	if in >= len(p.index.messages) || !p.list.Valid() {
		return
	}
	p.top.Set(p.index.newest())
	p.glideTo(p.index.messages[in])
}

// reached is the exchange the stream is on its way to, or -1.
func (p *standing) reached() int {
	if in, ok := p.index.of(p.to); ok && p.on.Get() {
		return in
	}
	return -1
}

// inView is the exchange the top of the view is in, and whether its first row
// stands there.
func (p *standing) inView() (in int, stands bool) {
	first, last := p.list.Visible()
	in = first
	for i := first; i < last && i < len(p.index.messages); i++ {
		y, ok := p.under(p.index.messages[i])
		if !ok || y >= 1 {
			break
		}
		in, stands = i, y > -1
	}
	return in, stands
}

// atTop reports whether the message is at the top of the view.
func (p *standing) atTop() bool {
	y, ok := p.under(p.top.Peek())
	return ok && math.Abs(float64(y)) < 1
}

// under is how far a message is under the top of the view, where it is made.
func (p *standing) under(key string) (y float32, ok bool) {
	el := p.made[key]
	if !el.Valid() || !p.list.Valid() {
		return 0, false
	}
	return el.LayoutBounds().Y - p.list.LayoutBounds().Y - streamPad, true
}

// composerMoved holds the open conversation where it is in the layout that
// comes, while its message stands at the top of the view. What grows over the
// composer takes its room from the foot of the stream, and the message's room
// under it follows a layout later: a stream that follows its end would take
// the message up by as much, frame after frame, and glide it back.
func (a *App) composerMoved() {
	if cv := a.convs.current(); cv != nil {
		cv.stands.holdTop()
	}
}

// holdTop holds the stream where it is in the layout that comes, while the
// message stands at the top of the view with all that answers it in the room
// under it, and the stream is not on its way. Work that outgrew the room
// follows the end.
func (p *standing) holdTop() {
	if p.list == nil || !p.list.Valid() || p.on.Peek() || !p.atTop() {
		return
	}
	if rows := p.holds[p.top.Peek()]; rows.Valid() && rows.LayoutBounds().H <= p.tall()+1 {
		p.list.HoldPlace()
	}
}

// below is how far the stream's rows reach under the foot of the view, as
// place scrolls: the room under the newest message, which lets it stand at
// the top, is none of them.
func (p *standing) below(place *ui.ScrollState) float32 {
	below := place.MaxY() - place.Y()
	n := len(p.index.messages)
	if n == 0 || p.list == nil || !p.list.Valid() {
		return below
	}
	rows := p.holds[p.index.messages[n-1]]
	if !rows.Valid() {
		return below
	}
	r, view := rows.LayoutBounds(), p.list.LayoutBounds()
	return min(below, r.Y+r.H-(view.Y+view.H-streamPad))
}

// toTop puts a message at the top of the view at once.
func (p *standing) toTop(key string) {
	if at, ok := p.index.of(key); ok && p.list.Valid() {
		p.list.ScrollTo(at, s.Start)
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
	p.list = cv.list
	p.on.Set(false)
	p.way = ui.NewAnimated(0, ui.Animation{Duration: glideTime, Ease: ui.EaseOut})
	ui.Watch(p.way.Get, func(left, _ float32) { p.moveOn(left) })
	p.running = func() bool { return cv.live.Peek().Run().Running }
	folded := func() {}
	ui.OnCleanup(func() { folded() })
	p.folded = func(fn func()) {
		folded()
		folded = c.After(foldTime, fn)
	}
	ui.Effect(func() {
		ix, read := index.Get(), cv.read.Get()
		ui.Untrack(func() bool {
			p.changed(ix, read)
			return true
		})
	})
}
