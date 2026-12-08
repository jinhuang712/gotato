package window

import (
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
