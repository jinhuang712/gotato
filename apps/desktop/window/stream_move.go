package window

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// This file moves a conversation's stream by itself. A message that arrives
// glides to the top of the view, with room under it for what comes. The view
// follows the work once it outgrows that room. When the model speaks, the
// work folds, the message is at the top again and the text is written under
// it; a text longer than the view runs on below it, so that a person reads it
// from its start. Once the person scrolls, nothing moves until they come back
// to the end, or to the message while the text is written under it, or send a
// message.

// spot is a message and how far it is under the top of the view.
type spot struct {
	key string
	y   float32
}

// atOnce is the glide of a list that keeps up with a fold.
var atOnce = ui.Animation{Duration: time.Nanosecond}

// followRows moves the stream as its rows change, for as long as it shows.
func (v *streamView) followRows() {
	c := ui.Current()
	var fold pause
	ui.OnCleanup(fold.end)
	v.onceFolded = func(fn func()) { fold.after(c, foldTime, fn) }
	ui.Watch(v.cv.place.scroll.Y, func(_, _ float32) { v.noteLeft() })
	ui.WatchFunc(v.index.Get, func(ix, _ streamIndex) {
		// The rows of a history that is read anew say nothing until it is whole.
		if v.cv.read.Peek() {
			v.rowsChanged(ix)
		}
	}, nil)
}

// rowsChanged moves the stream as its rows change, before they are laid out.
func (v *streamView) rowsChanged(ix streamIndex) {
	if v.restoreStay(ix) {
		return
	}
	was, stood, place := v.text, v.follows(), v.cv.place
	came := v.noteArrival(ix)
	v.text = lastText(ix.rows)
	v.noteLeft()
	switch {
	case came && (stood || place.sending):
		place.sending, place.stands = false, true
		v.glideTo(place.newest)
	case !stood:
	case v.text != "" && v.text != was:
		v.standAsWorkFolds()
	case !v.atTop():
	case v.text == "" && ui.Untrack(v.cv.run).Running:
		v.followEnd()
	default:
		v.list.HoldPlace()
	}
}

// standAsWorkFolds puts the message at the top as the model speaks and the
// work under it folds away.
func (v *streamView) standAsWorkFolds() {
	// Following its end while the work folds away brings the message down to
	// the top. A glide would lag behind the fold, and take the text out of view
	// and back.
	v.followEnd()
	v.list.FollowAnimation(atOnce)
	text := v.text
	v.onceFolded(func() {
		v.list.FollowAnimation(ui.Smooth)
		if v.text == text && v.follows() {
			v.cv.place.stands = true
			v.jumpTo(v.cv.place.top.Peek())
		}
	})
}

// keepBefore keeps where the person is, to come back to from another version.
func (v *streamView) keepBefore() {
	in := ui.Untrack(func() int {
		in, _ := v.inView()
		return in
	})
	v.cv.place.before = spot{}
	if messages := v.index.Peek().messages; in < len(messages) {
		y, _ := v.under(messages[in])
		v.cv.place.before = spot{key: messages[in], y: y}
	}
}

// stayAt puts the message to, once its rows come, where the message from is.
func (v *streamView) stayAt(from, to string) {
	y, _ := v.under(from)
	v.stay = spot{key: to, y: y}
}

// restoreStay puts the message of stay at its place as its rows come, and
// reports whether it did. The newest message gets the room, so that a short
// version holds that place as a long one does.
func (v *streamView) restoreStay(ix streamIndex) bool {
	at, ok := ix.exchangeOf(v.stay.key)
	if !ok {
		return false
	}
	y, place := v.stay.y, v.cv.place
	v.stay, v.text = spot{}, lastText(ix.rows)
	place.newest, place.seen = ix.newest(), true
	place.top.Set(place.newest)
	v.on.Set(false)
	v.list.HoldPlace()
	v.list.Reveal(at, -y, v.tall())
	return true
}

// noteArrival reports whether a message of the person came, or the conversation
// opened while its Run goes, and gives the message the room.
func (v *streamView) noteArrival(ix streamIndex) bool {
	newest, place := ix.newest(), v.cv.place
	// A conversation that went back shows an earlier message as its last,
	// which did not arrive.
	_, here := ix.at[place.newest]
	came := newest != "" && newest != place.newest && (ui.Untrack(v.cv.run).Running || place.seen && (here || place.newest == ""))
	place.newest, place.seen = newest, true
	if came {
		place.top.Set(newest)
		place.stands = false
	}
	return came
}

// noteLeft notes that the stream stands at its message no more, once the model
// works and the message is not at the top of the view.
func (v *streamView) noteLeft() {
	if lastText(v.index.Peek().rows) == "" && !v.on.Peek() && len(v.made) > 0 && !v.atTop() {
		v.cv.place.stands = false
	}
}

// follows reports whether the stream moves by itself: it shows its end, or
// the message it stands at, or is on its way there.
func (v *streamView) follows() bool {
	stands := v.cv.place.stands
	if v.on.Peek() {
		return stands
	}
	return ui.Untrack(v.list.AtEnd) || stands && v.atTop()
}

// goTo glides to a message, as the person asked, who reads there from then on.
// The newest message gets the room, so that it can stand at the top as any other.
func (v *streamView) goTo(message string) {
	v.cv.place.top.Set(v.index.Peek().newest())
	v.cv.place.stands = false
	v.glideTo(message)
}

// headedFor is the exchange the stream is on its way to, or -1.
func (v *streamView) headedFor() int {
	if in, ok := v.index.Peek().exchangeOf(v.to); ok && v.on.Get() {
		return in
	}
	return -1
}

// inView is the exchange the top of the view is in, and whether its first row
// stands there.
func (v *streamView) inView() (in int, stands bool) {
	messages := v.index.Peek().messages
	first, last := v.list.Visible()
	in = first
	for i := first; i < last && i < len(messages); i++ {
		y, ok := v.under(messages[i])
		if !ok || y >= 1 {
			break
		}
		in, stands = i, y > -1
	}
	return in, stands
}

// atTop reports whether the message with the room is at the top of the view.
func (v *streamView) atTop() bool {
	y, ok := v.under(v.cv.place.top.Peek())
	return ok && math.Abs(float64(y)) < 1
}

// under is how far a message is under the top of the view, where it is made.
func (v *streamView) under(key string) (y float32, ok bool) {
	el := v.made[key].whole
	if !el.Valid() {
		return 0, false
	}
	return el.LayoutBounds().Y - v.list.LayoutBounds().Y - streamPad, true
}

// composerMoved holds the open conversation where it is in the layout that
// comes, while its message stands at the top of the view. What grows over the
// composer takes its room from the foot of the stream, and the message's room
// under it follows a layout later: a stream that follows its end would take
// the message up by as much, frame after frame, and glide it back.
func (a *App) composerMoved() {
	if cv := a.convs.currentPeek(); cv != nil && cv.view != nil {
		cv.view.holdTop()
	}
}

// holdTop holds the stream where it is in the layout that comes, while the
// message stands at the top of the view with all that answers it in the room
// under it, and the stream is not on its way. Work that outgrew the room
// follows the end.
func (v *streamView) holdTop() {
	if v.on.Peek() || !v.atTop() {
		return
	}
	if rows := v.made[v.cv.place.top.Peek()].rows; rows.Valid() && rows.LayoutBounds().H <= v.tall()+1 {
		v.list.HoldPlace()
	}
}

// below is how far the stream's rows reach under the foot of the view: the
// room under the newest message, which lets it stand at the top, is none of
// them.
func (v *streamView) below() float32 {
	scroll := v.cv.place.scroll
	below, messages := scroll.MaxY()-scroll.Y(), v.index.Peek().messages
	if len(messages) == 0 {
		return below
	}
	rows := v.made[messages[len(messages)-1]].rows
	if !rows.Valid() {
		return below
	}
	r, view := rows.LayoutBounds(), v.list.LayoutBounds()
	return min(below, r.Y+r.H-(view.Y+view.H-streamPad))
}

// jumpTo puts a message at the top of the view at once.
func (v *streamView) jumpTo(key string) {
	if at, ok := v.index.Peek().exchangeOf(key); ok {
		v.list.ScrollTo(at, s.Start)
	}
}

// followEnd shows the end of the stream, and follows it from then on.
func (v *streamView) followEnd() {
	// [IMPORTANT] the list's own ScrollToEnd goes to the row that is last as it is called: what arrives before the next frame then lies past it, and the list stops following.
	v.list.FollowEnd()
}

// lastText is the key of the text at the end of the rows, or "" when the
// model works on under it. What a Run does after its answer is no work.
func lastText(rows []streamRow) string {
	n := len(rows)
	if n > 1 && rows[n-1].live && len(rows[n-1].work) == 0 && rows[n-2].kind == rowItem && (rows[n-2].asks() || stands(rows[n-2].item)) {
		n--
	}
	if n > 0 && rows[n-1].answers() {
		return rows[n-1].key()
	}
	return ""
}
