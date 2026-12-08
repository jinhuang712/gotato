package window

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// In the dark appearance a floating panel is lighter at its upper edge than
// inside.
func TestAPanelHasALightUpperEdgeInTheDark(t *testing.T) {
	a := sampleApp()
	tt := ui.NewTesterWith(func() {
		a.floating(ui.Column().Style(s.Width(80), s.Height(60)), 0)
	}, 80, 60, ui.TesterOptions{Dark: true})
	tt.Frame()
	img := tt.Image()
	middle := img.Bounds().Dx() / 2
	edge, _, _, _ := img.At(middle, 0).RGBA()
	inside, _, _, _ := img.At(middle, img.Bounds().Dy()/2).RGBA()
	if edge <= inside {
		t.Errorf("the edge is %#x and the inside %#x", edge, inside)
	}
}

// readable is the contrast that small text needs to be read with ease (WCAG
// 2.2, 1.4.3).
const readable = 4.5

// luminance is how bright an opaque color is, from 0 to 1.
func luminance(c s.Color) float64 {
	linear := func(v uint8) float64 {
		x := float64(v) / math.MaxUint8
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

// The colors of the three states are readable as small text on every ground
// they are drawn on, in both appearances.
func TestTheColorsOfStatesAreReadable(t *testing.T) {
	for name, l := range map[string]*look{"light": lightColors, "dark": darkColors} {
		grounds := map[string]s.Color{"the ground": l.canvas, "a block": l.fill.Over(l.canvas), "a panel": l.raised, "a problem": l.badSoft}
		for state, ink := range map[string]s.Color{"ok": l.ok, "warn": l.warn, "bad": l.bad} {
			for on, ground := range grounds {
				a, b := luminance(ink), luminance(ground)
				if got := (max(a, b) + 0.05) / (min(a, b) + 0.05); got < readable {
					t.Errorf("%s: %s on %s has a contrast of %.2f", name, state, on, got)
				}
			}
		}
	}
}
