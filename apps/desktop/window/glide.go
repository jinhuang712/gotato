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

// glideTo takes the stream to a message, from the frame after the one that
// lays out the rows that changed.
func (p *standing) glideTo(key string) {
	p.list.HoldPlace()
	p.to, p.from, p.near = key, 0, false
	p.on.Set(true)
	p.setOff()
}

// setOff starts the way over.
func (p *standing) setOff() {
	p.way.Jump(1)
	p.way.Set(0)
}

// moveOn scrolls the stream to where it is on its way, with left of it to go.
// It ends at the message, or where the person scrolls.
func (p *standing) moveOn(left float32) {
	// A whole way left is no frame yet.
	if !p.on.Peek() || left == 1 {
		return
	}
	// Work that arrives meanwhile does not take the list back to its end.
	p.list.HoldPlace()
	y, made := p.under(p.to)
	switch {
	case p.from == 0:
		p.leave(y, made)
	case !made || math.Abs(float64(y-p.at)) > 1:
		p.on.Set(false)
	default:
		p.at = p.from * left
		p.show(p.at)
		p.on.Set(left > 0)
	}
}

// leave sets the stream off to a message that is y away. One that is farther
// than the view is tall is brought near first, and glides the rest.
func (p *standing) leave(y float32, made bool) {
	switch in, ok := p.index.of(p.to); {
	case made && (p.near || math.Abs(float64(y)) <= float64(p.tall())):
		p.from, p.at = y, y
		p.on.Set(y != 0)
	case ok && !p.near:
		p.near = true
		away := p.tall() / 2
		if first, _ := p.list.Visible(); in <= first {
			away = -away
		}
		p.show(away)
	default:
		p.toTop(p.to)
		p.on.Set(false)
	}
	if p.on.Peek() {
		p.setOff()
	}
}

// show scrolls the stream so that the message is y under the top of the view.
func (p *standing) show(y float32) {
	if in, ok := p.index.of(p.to); ok {
		p.list.Reveal(in, -y, p.tall())
	}
}

// tall is how tall the view is, without the room at its edges.
func (p *standing) tall() float32 { return p.list.LayoutBounds().H - 2*streamPad }
