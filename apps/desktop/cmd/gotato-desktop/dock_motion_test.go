package main

import (
	"reflect"
	"testing"
	"time"
)

func TestDockMotionCyclesAndRestores(t *testing.T) {
	d, clock, images := testDockMotion(t)
	d.setRunning(true)
	d.setRunning(true)
	for range dockFrameCount {
		clock.step()
	}
	d.setRunning(false)
	d.setRunning(false)
	clock.step()
	want := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "a", ""}
	if !reflect.DeepEqual(*images, want) {
		t.Fatalf("Dock images = %q, want %q", *images, want)
	}
}

func TestDockMotionAppearanceAndShutdown(t *testing.T) {
	d, clock, images := testDockMotion(t)
	d.setAppearance(false, true)
	d.setRunning(true)
	d.setAppearance(false, false)
	d.setAppearance(true, false)
	clock.step() // Previously scheduled light frame.
	clock.step()
	d.setAppearance(true, true)
	d.setAppearance(true, false)
	d.close()
	d.setRunning(false)
	d.setRunning(true)
	d.setAppearance(false, false)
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
