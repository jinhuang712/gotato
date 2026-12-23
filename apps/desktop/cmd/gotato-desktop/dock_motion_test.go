package main

import (
	"reflect"
	"testing"
	"time"
)

func TestDockMotionCyclesAndRestores(t *testing.T) {
	d, clock, images := testDockMotion(t)
	runs := dockState{running: true}
	d.follow(runs)
	d.follow(runs)
	for range dockFrameCount {
		clock.step()
	}
	d.follow(dockState{})
	d.follow(dockState{})
	clock.step()
	want := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "a", ""}
	if !reflect.DeepEqual(*images, want) {
		t.Fatalf("Dock images = %q, want %q", *images, want)
	}
}

func TestDockMotionAppearanceAndShutdown(t *testing.T) {
	d, clock, images := testDockMotion(t)
	light, dark := dockState{running: true}, dockState{running: true, dark: true}
	d.follow(dockState{reducedMotion: true})
	d.follow(dockState{running: true, reducedMotion: true})
	d.follow(light)
	d.follow(dark)
	clock.step() // Previously scheduled light frame.
	clock.step()
	d.follow(dockState{running: true, dark: true, reducedMotion: true})
	d.follow(dark)
	d.close()
	d.follow(dockState{dark: true})
	d.follow(dark)
	d.follow(light)
	clock.step()
	clock.step()
	want := []string{"a", "A", "B", "", "A", ""}
	if !reflect.DeepEqual(*images, want) {
		t.Fatalf("Dock images = %q, want %q", *images, want)
	}
}

func testDockMotion(t *testing.T) (*dockMotion, *dockTestClock, *[]string) {
	t.Helper()
	clock := &dockTestClock{}
	var images []string
	d := &dockMotion{
		after: func(delay time.Duration, fn func()) func() {
			if delay != 125*time.Millisecond {
				t.Errorf("Dock frame delay = %v, want 125 ms", delay)
			}
			clock.pending = append(clock.pending, fn)
			// Simulate the tick already waiting for the main thread.
			return func() {}
		},
		setIcon: func(png []byte) error {
			images = append(images, string(png))
			return nil
		},
	}
	for i := range dockFrameCount {
		d.light[i] = []byte{'a' + byte(i)}
		d.dark[i] = []byte{'A' + byte(i)}
	}
	return d, clock, &images
}

type dockTestClock struct{ pending []func() }

func (c *dockTestClock) step() {
	fn := c.pending[0]
	c.pending = c.pending[1:]
	fn()
}
