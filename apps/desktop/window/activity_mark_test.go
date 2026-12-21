package window

import (
	"bytes"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
)

func TestActivityMarksPaintWithoutLayingOut(t *testing.T) {
	a := App{look: colors}
	cv := newConversation("s1", func() {})
	cv.state().Apply(core.RunStarted{})
	active := ui.NewSignal(true)
	tt := ui.NewTesterWith(func() {
		ui.Current().SetThemes(lightTheme, darkTheme)
		ui.Column().Children(func() {
			ui.Show(active.Get, func() {
				a.working(cv)
				a.stateMark(cardRunning)
			}, func() { a.stateMark(cardDone) })
		})
	}, 160, 48, ui.TesterOptions{Now: time.Unix(0, 0)})
	const scale = 2
	tt.SetScale(scale)
	area := func(label string) image.Rectangle {
		t.Helper()
		at, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return image.Rect(int(at.X*scale), int(at.Y*scale), int((at.X+at.W)*scale), int((at.Y+at.H)*scale))
	}
	stream := image.Rect(0, 0, 16*scale, toolRow*scale)
	working := area(wordWorking)
	twin := area(cardWords[cardRunning])
	if working.Min.X < stream.Max.X || twin.Dx() != headIcon*scale || twin.Dy() != headIcon*scale {
		t.Fatalf("expected a mark before Working and a full-size Running mark, got %v and %v", working, twin)
	}
	region := func(img *image.RGBA, rect image.Rectangle) []byte {
		var pixels []byte
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			pixels = append(pixels, img.Pix[img.PixOffset(rect.Min.X, y):img.PixOffset(rect.Max.X, y)]...)
		}
		return pixels
	}
	first, stats := tt.Image(), tt.Stats()
	tt.Advance(125 * time.Millisecond)
	second, later := tt.Image(), tt.Stats()
	if bytes.Equal(region(first, stream), region(second, stream)) || bytes.Equal(region(first, twin), region(second, twin)) {
		t.Error("both marks should move")
	}
	if !bytes.Equal(region(first, working), region(second, working)) {
		t.Error("the Working text changed while the marks moved")
	}
	if later.Measured != stats.Measured || later.Arranged != stats.Arranged || later.Made != stats.Made || later.Bindings != stats.Bindings {
		t.Errorf("motion ran layout or bindings: %+v -> %+v", stats, later)
	}

	tt.SetReduceMotion(true)
	tt.Advance(125 * time.Millisecond)
	still := tt.Image()
	cyan := color.RGBA{R: 0x00, G: 0xad, B: 0xd8, A: 0xff}
	if got := still.RGBAAt(28, 22); got != cyan {
		t.Errorf("reduced-motion Stream peak = %v, want %v", got, cyan)
	}
	if got := still.RGBAAt(twin.Min.X+14, twin.Min.Y+14); got != cyan {
		t.Errorf("Twin center = %v, want %v", got, cyan)
	}
	tt.Advance(125 * time.Millisecond)
	if tt.Timers() != 0 || !bytes.Equal(still.Pix, tt.Image().Pix) {
		t.Error("reduced motion should hold a still frame without scheduling a repaint")
	}
	tt.SetDark(true)
	if bytes.Equal(region(still, stream), region(tt.Image(), stream)) || bytes.Equal(region(still, twin), region(tt.Image(), twin)) {
		t.Error("both still marks should follow the live theme")
	}

	tt.SetReduceMotion(false)
	before := tt.Image()
	cv.state().Apply(core.CompactionStarted{})
	cv.live.Notify()
	tt.Advance(125 * time.Millisecond)
	if !tt.HasExactText(wordCompacting) || area(wordCompacting).Min.X != working.Min.X || bytes.Equal(region(before, stream), region(tt.Image(), stream)) {
		t.Error("Compacting should use the same animated mark and label position as Working")
	}
	active.Set(false)
	tt.Advance(125 * time.Millisecond)
	if !tt.HasExactText(cardWords[cardDone]) || tt.Timers() != 0 {
		t.Error("the completion mark should replace active work and leave no repaint pending")
	}
}
