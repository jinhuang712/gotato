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

// contrast is how far apart two opaque colors are for the eye, from 1 to 21.
func contrast(a, b s.Color) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// The colors of the three states are readable as small text on every ground
// they are drawn on, in both appearances.
func TestTheColorsOfStatesAreReadable(t *testing.T) {
	for name, l := range map[string]*look{"light": lightColors, "dark": darkColors} {
		grounds := map[string]s.Color{"the ground": l.canvas, "a block": l.fill.Over(l.canvas), "a panel": l.raised, "a problem": l.badSoft.Over(l.canvas)}
		for state, ink := range map[string]s.Color{"ok": l.ok, "warn": l.warn, "bad": l.bad} {
			for on, ground := range grounds {
				if got := contrast(ink, ground); got < readable {
					t.Errorf("%s: %s on %s has a contrast of %.2f", name, state, on, got)
				}
			}
		}
	}
}

// The color of a conversation's state is readable as small text on the ground
// of its card, with the pointer on the card, and on the card that is open.
func TestTheColorsOfCardsAreReadable(t *testing.T) {
	for name, l := range map[string]*look{"light": lightColors, "dark": darkColors} {
		for state, c := range map[string]struct{ ink, soft s.Color }{"running": {l.running, l.runningSoft}, "done": {l.ok, l.okSoft}, "failed": {l.bad, l.badSoft}} {
			card := c.soft.Over(l.chrome)
			for on, ground := range map[string]s.Color{"its card": card, "its card under the pointer": l.fill.Over(card), "the open card": l.fill2.Over(l.chrome)} {
				if got := contrast(c.ink, ground); got < readable {
					t.Errorf("%s: %s on %s has a contrast of %.2f", name, state, on, got)
				}
			}
		}
	}
}

// calm is the furthest apart the strongest and the weakest of a color's red,
// green and blue may be: past it a color glares.
const calm = 90

// No color of the window glares, in either appearance.
func TestNoColorGlares(t *testing.T) {
	for name, l := range map[string]*look{"light": lightColors, "dark": darkColors} {
		all := append([]s.Color{l.running, l.ok, l.warn, l.bad}, l.parts[:]...)
		for _, c := range all {
			if got := int(max(c.R, c.G, c.B)) - int(min(c.R, c.G, c.B)); got > calm {
				t.Errorf("%s: #%02x%02x%02x is %d apart", name, c.R, c.G, c.B, got)
			}
		}
	}
}
