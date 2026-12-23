package main

import (
	"embed"
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"
)

//go:embed dock/*.png
var dockFrames embed.FS

func prepareDockMotion() func(bool) {
	d := &dockMotion{
		after: func(delay time.Duration, fn func()) func() {
			timer := time.AfterFunc(delay, func() { mygo.RunOnMain(fn) })
			return func() { timer.Stop() }
		},
		setIcon: func(png []byte) error {
			err := mygo.App.Dock.SetIcon(png)
			if err != nil {
				log.Printf("gotato-desktop: update Dock icon: %v", err)
			}
			return err
		},
	}
	if err := d.loadFrames(); err != nil {
		log.Printf("gotato-desktop: load Dock animation: %v", err)
		return nil
	}
	mygo.App.WhenReady(func() {
		update := func() {
			d.follow(dockState{running: d.now.running, dark: mygo.Theme.IsDark(), reducedMotion: mygo.Theme.Preferences().ReduceMotion})
		}
		update()
		off := mygo.Theme.OnUpdated(update)
		mygo.App.OnQuit(func() {
			off()
			d.close()
		})
	})
	return func(running bool) {
		next := d.now
		next.running = running
		d.follow(next)
	}
}

func (d *dockMotion) loadFrames() error {
	for _, palette := range []struct {
		name   string
		frames *[dockFrameCount][]byte
	}{{"light", &d.light}, {"dark", &d.dark}} {
		for frame := range palette.frames {
			png, err := dockFrames.ReadFile(fmt.Sprintf("dock/%s-%02d.png", palette.name, frame))
			if err != nil {
				return err
			}
			palette.frames[frame] = png
		}
	}
	return nil
}
