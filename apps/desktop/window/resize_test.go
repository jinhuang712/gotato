package window

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestResizeEdges(t *testing.T) {
	for _, tc := range []struct {
		x, y float64
		want resizeEdge
	}{
		{0, 0, resizeEdge{-1, -1, 0}}, {801, -2, resizeEdge{1, -1, 0}},
		{1, 599, resizeEdge{-1, 1, 0}}, {800, 600, resizeEdge{1, 1, 0}},
		{-3, 100, resizeEdge{-1, 0, 100}}, {798, 400, resizeEdge{1, 0, 400}},
		{300, 1, resizeEdge{0, -1, 300}}, {520, 601, resizeEdge{0, 1, 520}},
		{50, 20, resizeEdge{}}, {790, 12, resizeEdge{}}, {399, 21, resizeEdge{}}, {110, 580, resizeEdge{}}, {815, 300, resizeEdge{}},
	} {
		if got := resizeAt(tc.x, tc.y, 800, 600); got != tc.want {
			t.Errorf("at %v,%v got %+v, want %+v", tc.x, tc.y, got, tc.want)
		}
	}
}

func TestResizeGrip(t *testing.T) {
	var g resizeGrip
	clicked := false
	tt := ui.NewTester(func() {
		ui.Box().Style(filling).OnClick(func() { clicked = true })
		g.view()
	}, 640, 480)
	tt.SetScale(2)
	tt.Frame()
	blank := bytes.Clone(tt.Image().Pix)
	edge := resizeAt(640, 480, 640, 480)
	g.hover(edge)
	tt.Advance(120 * time.Millisecond)
	if !bytes.Equal(blank, tt.Image().Pix) {
		t.Fatal("grip flashed on a passing pointer")
	}
	g.hover(resizeEdge{})
	tt.Advance(time.Second)
	if !bytes.Equal(blank, tt.Image().Pix) {
		t.Fatal("grip appeared after leaving")
	}
	g.hover(edge)
	tt.Advance(400 * time.Millisecond)
	hover := bytes.Clone(tt.Image().Pix)
	if bytes.Equal(blank, hover) {
		t.Fatal("no hover")
	}
	tt.ClickAt(ui.Point{X: 632, Y: 472})
	if !clicked {
		t.Fatal("grip swallowed a click")
	}
	g.start(edge)
	tt.Advance(time.Second)
	if bytes.Equal(hover, tt.Image().Pix) {
		t.Fatal("grip did not engage")
	}
	g.hover(resizeEdge{})
	tt.Resize(750, 540)
	tt.Advance(time.Second)
	if g.at != edge || g.press.Peek() != 1 {
		t.Fatal("lost grip during resize")
	}
	tt.Resize(640, 480)
	g.end()
	tt.Advance(75 * time.Millisecond)
	if bytes.Equal(blank, tt.Image().Pix) {
		t.Fatal("missing release fade")
	}
	tt.Advance(150 * time.Millisecond)
	if !bytes.Equal(blank, tt.Image().Pix) {
		t.Fatal("grip left a mark")
	}
}

func TestResizeGripTracksOneSideOfThePointer(t *testing.T) {
	var g resizeGrip
	tt := ui.NewTester(g.view, 640, 480)
	tt.Frame()
	g.hover(resizeAt(319, 480, 640, 480))
	tt.Advance(400 * time.Millisecond)
	x := g.at.pin
	g.hover(resizeAt(321, 480, 640, 480))
	if g.at.pin != x+2 {
		t.Fatalf("two-point move jumped from %v to %v", x, g.at.pin)
	}
	g.start(resizeAt(321, 480, 640, 480))
	if g.at.pin != x+2 {
		t.Fatalf("press moved the grip from %v to %v", x+2, g.at.pin)
	}
	g.end()
	tt.Advance(220 * time.Millisecond)
	g.hover(resizeAt(321, 480, 640, 480))
	tt.Advance(400 * time.Millisecond)
	if g.shown.Peek() != 1 {
		t.Fatal("same edge could not show again")
	}
}

func TestResizeGripZoomAndReducedMotion(t *testing.T) {
	var g resizeGrip
	tt := ui.NewTester(g.view, 640, 480)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetScale(2)
	tt.Frame()
	blank := bytes.Clone(tt.Image().Pix)
	g.start(resizeAt(640, 480, 640, 480))
	tt.Frame()
	held := bytes.Clone(tt.Image().Pix)
	if bytes.Equal(held, blank) || g.press.Peek() != 1 {
		t.Fatal("expected immediate grip")
	}
	tt.SetZoom(2)
	if !bytes.Equal(held, tt.Image().Pix) {
		t.Fatal("content zoom changed the grip")
	}
	g.end()
	tt.Frame()
	if !bytes.Equal(blank, tt.Image().Pix) {
		t.Fatal("expected immediate release")
	}
}
