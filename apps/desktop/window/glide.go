package window

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// glideTime is how long the stream takes to a message, as long as a fold
// takes, since a glide answers the person's click or send as a fold does.
const glideTime = foldTime

// glide is the stream on its way to a message. It goes by where the message
// is laid out, frame by frame.
//
// [WORKAROUND] the list's own glide goes by the heights it guesses for the rows it has not made, and stands still at first in a long conversation. This can go once the toolkit glides by rows.
type glide struct {
	// on says the stream is on its way, and to is the message.
	on *ui.Signal[bool]
	to string
	// way is the part of the way that is left, from 1 to 0.
	way *ui.Animated
	// from is how far the message was as the stream set off, and at how far
	// it was left in the last frame. Both are 0 before it set off.
	from, at float32
	// near says a message far away was brought near.
	near bool
}

// newGlide returns a stream that is not on its way.
func newGlide() glide {
	return glide{on: ui.NewSignal(false), way: ui.NewAnimated(0, ui.Animation{Duration: glideTime, Ease: ui.EaseOut})}
}

// glideTo takes the stream to a message, from the frame after the one that
// lays out the rows that changed.
func (v *streamView) glideTo(key string) {
	v.list.HoldPlace()
	v.to, v.from, v.near = key, 0, false
	v.on.Set(true)
	v.setOff()
}

// setOff starts the way over.
func (v *streamView) setOff() {
	v.way.Jump(1)
	v.way.Set(0)
}

// moveOn scrolls the stream to where it is on its way, with left of it to go.
// It ends at the message, or where the person scrolls.
func (v *streamView) moveOn(left float32) {
	// A whole way left is no frame yet.
	if !v.on.Peek() || left == 1 {
		return
	}
	// Work that arrives meanwhile does not take the list back to its end.
	v.list.HoldPlace()
	y, made := v.under(v.to)
	switch {
	case v.from == 0:
		v.leave(y, made)
	case !made || math.Abs(float64(y-v.at)) > 1:
		v.on.Set(false)
	default:
		v.at = v.from * left
		v.show(v.at)
		v.on.Set(left > 0)
	}
}

// leave sets the stream off to a message that is y away. One that is farther
// than the view is tall is brought near first, and glides the rest.
func (v *streamView) leave(y float32, made bool) {
	switch in, ok := v.index.Peek().exchangeOf(v.to); {
	case made && (v.near || math.Abs(float64(y)) <= float64(v.tall())):
		v.from, v.at = y, y
		v.on.Set(y != 0)
	case ok && !v.near:
		v.near = true
		away := v.tall() / 2
		if first, _ := v.list.Visible(); in <= first {
			away = -away
		}
		v.show(away)
	default:
		v.jumpTo(v.to)
		v.on.Set(false)
	}
	if v.on.Peek() {
		v.setOff()
	}
}

// show scrolls the stream so that the message is y under the top of the view.
func (v *streamView) show(y float32) {
	if in, ok := v.index.Peek().exchangeOf(v.to); ok {
		v.list.Reveal(in, -y, v.tall())
	}
}

// tall is how tall the view is, without the room at its edges.
func (v *streamView) tall() float32 { return v.list.LayoutBounds().H - 2*streamPad }
