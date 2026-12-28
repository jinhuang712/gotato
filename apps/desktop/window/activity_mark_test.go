package window

import (
	"bytes"
	"image"
	"image/color"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
)

// markScale is the scale the running mark is drawn at.
const markScale = 2

// markScene is the live header and running sidebar mark, offscreen. active
// ends the work, which leaves the mark of a done card alone.
type markScene struct {
	t      *testing.T
	cv     *conversation
	active *ui.Signal[bool]
	tt     *ui.Tester
}

func newMarkScene(t *testing.T) *markScene {
	t.Helper()
	a := App{}
	cv := newConversation("s1", func() {})
	cv.state().Apply(core.RunStarted{})
	active := ui.NewSignal(true)
	tt := ui.NewTesterWith(func() {
		ui.Current().SetThemes(lightTheme, darkTheme)
		ui.Column().Children(func() {
			ui.Show(active.Get, func() {
				a.working(cv)
				stateMark(cardRunning)
			}, func() { stateMark(cardDone) })
		})
	}, 160, 48, ui.TesterOptions{Now: time.Unix(0, 0)})
	tt.SetScale(markScale)
	return &markScene{t: t, cv: cv, active: active, tt: tt}
}

// area is the pixels of the picture that the element of the label covers.
func (s *markScene) area(label string) image.Rectangle {
	s.t.Helper()
	at, ok := s.tt.Find(label)
	if !ok {
		s.t.Fatalf("missing %q", label)
	}
	return image.Rect(int(at.X*markScale), int(at.Y*markScale), int((at.X+at.W)*markScale), int((at.Y+at.H)*markScale))
}

// pixelsIn are the pixels of a part of a picture, row after row.
func pixelsIn(img *image.RGBA, rect image.Rectangle) []byte {
	var pixels []byte
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		pixels = append(pixels, img.Pix[img.PixOffset(rect.Min.X, y):img.PixOffset(rect.Max.X, y)]...)
	}
	return pixels
}

// holdsStill checks the sidebar mark with reduced motion: a still frame in each
// theme. It leaves the dark theme on and the motion reduced.
func (s *markScene) holdsStill(twin image.Rectangle) {
	s.t.Helper()
	s.tt.SetReduceMotion(true)
	s.tt.Advance(125 * time.Millisecond)
	still := s.tt.Image()
	cyan := color.RGBA{R: 0x00, G: 0xad, B: 0xd8, A: 0xff}
	if got := still.RGBAAt(twin.Min.X+14, twin.Min.Y+14); got != cyan {
		s.t.Errorf("Twin center = %v, want %v", got, cyan)
	}
	s.tt.Advance(125 * time.Millisecond)
	if s.tt.Timers() != 0 || !bytes.Equal(still.Pix, s.tt.Image().Pix) {
		s.t.Error("reduced motion should hold a still frame without scheduling a repaint")
	}
	s.tt.SetDark(true)
	if bytes.Equal(pixelsIn(still, twin), pixelsIn(s.tt.Image(), twin)) {
		s.t.Error("the sidebar mark should follow the live theme")
	}
}

func TestActivityMarksPaintWithoutLayingOut(t *testing.T) {
	s := newMarkScene(t)
	tt := s.tt
	stream := image.Rect(0, 0, tt.Image().Bounds().Dx(), toolRow*markScale)
	// The Run has no timestamp. A fabricated zero would imply it just began.
	if texts := tt.Texts(); !slices.Equal(texts, []string{wordWorking, cardSigns[cardRunning].name}) {
		t.Errorf("without a start time: %q", texts)
	}
	working := s.area(wordWorking)
	twin := s.area(cardSigns[cardRunning].name)
	if working.Min.X != 0 || twin.Dx() != headIcon*markScale || twin.Dy() != headIcon*markScale {
		t.Fatalf("expected a flush Working label and a full-size Running mark, got %v and %v", working, twin)
	}
	first, stats := tt.Image(), tt.Stats()
	tt.Advance(125 * time.Millisecond)
	second, later := tt.Image(), tt.Stats()
	if bytes.Equal(pixelsIn(first, twin), pixelsIn(second, twin)) {
		t.Error("the sidebar mark should move")
	}
	if !bytes.Equal(pixelsIn(first, stream), pixelsIn(second, stream)) {
		t.Error("the header changed while the sidebar mark moved")
	}
	if later.Measured != stats.Measured || later.Arranged != stats.Arranged || later.Made != stats.Made || later.Bindings != stats.Bindings {
		t.Errorf("motion ran layout or bindings: %+v -> %+v", stats, later)
	}
	s.holdsStill(twin)

	tt.SetReduceMotion(false)
	s.cv.state().Apply(core.CompactionStarted{})
	s.cv.live.Notify()
	tt.Advance(125 * time.Millisecond)
	if !tt.HasExactText(wordCompacting) || s.area(wordCompacting).Min.X != working.Min.X {
		t.Error("Compacting should use the same label position as Working")
	}
	s.cv.state().Apply(core.CompactionFailed{})
	s.cv.state().Apply(core.ModelRetried{RunID: "run", Attempt: 1, WaitMS: 43_000})
	s.cv.live.Notify()
	tt.Advance(125 * time.Millisecond)
	if !tt.HasExactText(wordWaiting) || s.area(wordWaiting).Min.X != working.Min.X {
		t.Error("a request the provider refused should say what the Run waits for, where Working stands")
	}
	s.active.Set(false)
	tt.Advance(125 * time.Millisecond)
	if !tt.HasExactText(cardSigns[cardDone].name) || tt.Timers() != 0 {
		t.Error("the completion mark should replace active work and leave no repaint pending")
	}
}
