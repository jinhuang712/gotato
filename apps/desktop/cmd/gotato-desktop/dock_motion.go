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

	tick          *dockTick
	running       bool
	darkMode      bool
	reducedMotion bool
	customIcon    bool
	closed        bool
}

type dockTick struct{ cancel func() }

func (d *dockMotion) setRunning(running bool) {
	if d.closed || d.running == running {
		return
	}
	d.running = running
	d.refresh()
}

func (d *dockMotion) setAppearance(dark, reduced bool) {
	if d.closed || (d.darkMode == dark && d.reducedMotion == reduced) {
		return
	}
	d.darkMode, d.reducedMotion = dark, reduced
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
	if d.closed || !d.running || d.reducedMotion {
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
	if d.darkMode {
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
