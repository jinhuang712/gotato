package main

import "time"

const (
	dockFrameCount = 12
	dockFrameDelay = 125 * time.Millisecond
)

// dockMotion owns the app's running animation. Its methods and timer callbacks
// run on the UI thread.
type dockMotion struct {
	light, dark [dockFrameCount][]byte
	after       func(time.Duration, func()) (cancel func())
	setIcon     func([]byte) error

	tick       *dockTick
	now        dockState
	customIcon bool
	closed     bool
}

// dockState is what the animation follows: whether a conversation runs, and the
// appearance and the motion that the person set in the system.
type dockState struct{ running, dark, reducedMotion bool }

type dockTick struct{ cancel func() }

// follow shows the icon as another state has it.
func (d *dockMotion) follow(next dockState) {
	if d.closed || d.now == next {
		return
	}
	d.now = next
	d.refresh()
}

func (d *dockMotion) close() {
	d.closed = true
	d.refresh()
}

func (d *dockMotion) refresh() {
	if d.tick != nil {
		d.tick.cancel()
		d.tick = nil
	}
	if d.closed || !d.now.running || d.now.reducedMotion {
		d.restore()
		return
	}
	d.showFrame(0)
}

func (d *dockMotion) restore() {
	if d.customIcon && d.setIcon(nil) == nil {
		d.customIcon = false
	}
}

func (d *dockMotion) showFrame(frame int) {
	png := d.light[frame]
	if d.now.dark {
		png = d.dark[frame]
	}
	if d.setIcon(png) != nil {
		d.restore()
		return
	}
	d.customIcon = true
	tick := &dockTick{}
	tick.cancel = d.after(dockFrameDelay, func() {
		// [LIVENESS] A canceled tick may already be queued on the UI thread.
		if d.tick != tick {
			return
		}
		d.tick = nil
		d.showFrame((frame + 1) % dockFrameCount)
	})
	d.tick = tick
}
