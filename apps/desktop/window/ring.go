package window

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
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
// is, with the share beside it once it is at least 1%. used gives the share,
// between 0 and 1, and the ring follows what it reads. A click opens a panel
// with what the open conversation's request holds.
func (a *App) contextRing(used func() float32) ui.Element {
	b := ui.ButtonBase().Key("context").Style(s.Height(controlHeight), s.Padding(0, padControl, 0, padControl), s.Radius(radiusControl), s.FontSize(sizeUI), s.TextColor(a.look.text2), s.When(a.ringOpen, s.Background(a.look.fill)), ground).
		Label("Context").Tooltip("How full the model's context is")
	b.Children(func() {
		ui.Row().Style(s.Gap(gapTight)).Children(func() {
			a.ringDial(used)
			ui.Show(func() bool { return sharePercent(used()) > 0 }, func() {
				ui.Text(func() string { return fmt.Sprintf("%d%%", sharePercent(used())) }).Style(s.SingleLine(true), s.FontFeatures("tnum"))
			})
		})
	})
	b.OnClick(func() {
		a.ringOpen.Set(!a.ringOpen.Peek())
	})
	ui.PopoverBase(b, a.ringOpen, func(panel ui.Element) {
		a.floating(panel, radiusBlock).Style(s.Margin(panelGap, 0), s.Padding(panelPad), s.Width(ringPanelWidth))
		ui.DynamicOn(a.conv, func(cv *conversation) {
			if cv != nil {
				a.ringPanel(cv)
			}
		})
	})
	return b
}

// sharePercent is a share as a whole percentage, rounded.
func sharePercent(used float32) int { return int(used*percent + half) }

// ringDial builds the ring itself, which repaints as the share used gives
// changes.
func (a *App) ringDial(used func() float32) {
	var shown float32
	dial := ui.Box().Style(s.Width(ringSize), s.Height(ringSize))
	dial.Draw(func(p *ui.Painter, r ui.Rect) { drawRing(p, r, shown, a.look.line2, a.ringColor(shown)) })
	ui.Effect(func() {
		shown = used()
		dial.Repaint()
	})
}

// ringPanel builds the ring's panel: the tokens of the window, the parts of
// the request, the cache rate, and what can be done about them.
func (a *App) ringPanel(cv *conversation) {
	ctx := func() timeline.Context { return cv.state().Context() }
	cache := func() string { return cacheLine(timeline.Sum(cv.state().Requests())) }
	ui.Column().Style(s.Padding(menuPad/2, menuPad, menuPad, menuPad), s.Gap(gapLoose)).Children(func() {
		ui.Text(func() string { return a.contextLine(ctx()) }).Style(s.FontSize(sizeUI), s.FontFeatures("tnum"), s.SingleLine(true))
		ui.DynamicOn(ctx, func(c timeline.Context) { a.partsBar(c, ringBar) })
		ui.Show(func() bool { return cache() != "" }, func() {
			a.labelOf(cache).Style(s.FontFeatures("tnum"))
		})
	})
	ui.Box().Style(s.Height(1), s.Margin(0, 0, panelPad, 0), s.Background(a.look.line))
	a.menuRow("ring-open", "Open Context", nil).OnClick(func() {
		a.ringOpen.Set(false)
		a.ToggleContext()
	})
	ui.Show(func() bool { return !cv.state().Run().Running }, func() {
		a.menuRow("ring-compact", "Compact now", nil).OnClick(func() {
			a.ringOpen.Set(false)
			a.compact(cv)
		})
	})
}

// ringColor is the color of the ring's arc: the text color, amber when the
// context is nearly full and red when it is about to be compacted.
func (a *App) ringColor(used float32) s.Color {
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
func drawRing(p *ui.Painter, r ui.Rect, used float32, track, ink s.Color) {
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
