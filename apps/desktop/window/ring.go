package window

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// The sizes of the context ring and its panel, in points.
const (
	// ringSize is the size of the context ring and ringStroke the width of
	// its line.
	ringSize   = 15
	ringStroke = 2
	// ringPanelWidth is the width of the ring's panel, and ringBar the height
	// of the bar of the parts in it.
	ringPanelWidth = 280
	ringBar        = 6
)

// The shares of the context window at which the ring warns.
const (
	ringWarn = 0.75
	ringFull = 0.9
)

// percent turns a share into a percentage.
const percent = 100

// half is the share past which an arc is the larger of its circle's two.
const half = 0.5

// contextRing builds the ring that shows how full the model's context window
// is, with the share beside it once it is at least 1%. used is a share
// between 0 and 1. A click opens a panel with what the request holds.
func (a *App) contextRing(c *ui.Context, used float32) ui.Element {
	b := ui.ButtonBase(c.Key("context")).Height(controlHeight).PaddingX(padControl).Radius(radiusControl).
		FontSize(sizeUI).TextColor(a.look.text2).Label("Context").Tooltip("How full the model's context is")
	if b.Hovered() || a.ringOpen {
		b.Background(a.look.fill)
	}
	ink := a.ringColor(used)
	b.Children(func() {
		ui.Row(c).Gap(gapTight).Children(func() {
			ui.Box(c).Size(ringSize, ringSize).Draw(func(p *ui.Painter, r ui.Rect) { drawRing(p, r, used, a.look.line2, ink) })
			if share := int(used*percent + half); share > 0 {
				ui.Text(c, fmt.Sprintf("%d%%", share)).SingleLine().FontFeatures("tnum")
			}
		})
	})
	if b.Clicked() {
		a.ringOpen = !a.ringOpen
	}
	if cv := a.conv(); cv != nil {
		ui.PopoverBase(c, b, &a.ringOpen, func(panel ui.Element) {
			a.floating(panel, radiusBlock).Margin(panelGap, 0).Padding(panelPad).Width(ringPanelWidth)
			a.ringPanel(c, cv)
		})
	}
	return b
}

// ringPanel builds the ring's panel: the tokens of the window, the parts of
// the request, the cache rate, and what can be done about them.
func (a *App) ringPanel(c *ui.Context, cv *conversation) {
	ctx := cv.state.Context()
	ui.Column(c).Padding(menuPad/2, menuPad, menuPad, menuPad).Gap(gapLoose).Children(func() {
		ui.Text(c, a.contextLine(ctx)).FontSize(sizeUI).FontFeatures("tnum").SingleLine()
		a.partsBar(c, ctx, ringBar)
		if line := cacheLine(timeline.Sum(cv.state.Turns())); line != "" {
			a.label(c, line).FontFeatures("tnum")
		}
	})
	ui.Box(c).Height(1).Margin(0, 0, panelPad, 0).Background(a.look.line)
	if a.menuRow(c, "ring-open", "Open Context", nil).Clicked() {
		a.ringOpen = false
		a.ToggleContext()
	}
	if !cv.state.Run().Running && a.menuRow(c, "ring-compact", "Compact now", nil).Clicked() {
		a.ringOpen = false
		a.compact(cv)
	}
}

// ringColor is the color of the ring's arc: the text color, amber when the
// context is nearly full and red when it is about to be compacted.
func (a *App) ringColor(used float32) ui.Color {
	switch {
	case used >= ringFull:
		return a.look.bad
	case used >= ringWarn:
		return a.look.warn
	default:
		return a.look.text2
	}
}

// drawRing paints a full circle as the track and, over it, an arc of the
// share used, starting at the top and going clockwise.
func drawRing(p *ui.Painter, r ui.Rect, used float32, track, ink ui.Color) {
	cx, cy, radius := r.X+r.W/2, r.Y+r.H/2, r.W/2-ringStroke/2
	p.StrokePath((&ui.Path{}).Circle(cx, cy, radius), ringStroke, track)
	if used <= 0 {
		return
	}
	if used >= 1 {
		p.StrokePath((&ui.Path{}).Circle(cx, cy, radius), ringStroke, ink)
		return
	}
	angle := 2*math.Pi*float64(used) - math.Pi/2
	ex, ey := cx+radius*float32(math.Cos(angle)), cy+radius*float32(math.Sin(angle))
	large := 0
	if used > half {
		large = 1
	}
	arc := ui.MustParsePath(fmt.Sprintf("M%g %g A%g %g 0 %d 1 %g %g", cx, cy-radius, radius, radius, large, ex, ey))
	p.StrokePath(arc.Cap(ui.ButtCap), ringStroke, ink)
}
