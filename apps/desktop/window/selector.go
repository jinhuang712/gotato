package window

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

// The sizes of the model selector and of the context ring, in points.
const (
	// selectorWidth is the width of the selector's panel, and panelPad the
	// room inside a floating panel.
	selectorWidth = 340
	panelPad      = 6
	// panelGap keeps a panel apart from the control it opens from.
	panelGap = 8
	// menuRow is the height of one row of a panel.
	menuRow = 30
	// ringSize is the size of the context ring and ringStroke the width of
	// its line.
	ringSize   = 15
	ringStroke = 2
)

// The shares of the context window at which the ring warns.
const (
	ringWarn = 0.75
	ringFull = 0.9
)

// modelButton builds the control that names the model and effort of the next
// Run, and the panel that changes them.
func (a *App) modelButton(c *ui.Context) {
	b := ui.ButtonBase(c.Key("model")).Height(controlHeight).PaddingX(padControl).Radius(radiusControl).
		FontSize(sizeUI).Tooltip("Model and effort")
	if b.Hovered() {
		b.Background(a.look.fill)
	}
	b.Children(func() {
		ui.Row(c).Gap(gapTight).Children(func() {
			name, effort := a.modelLabel()
			ui.Text(c, name).TextColor(a.look.text2).SingleLine()
			ui.Text(c, effort).TextColor(a.look.muted).SingleLine()
			ui.Icon(c, iconDown).Size(iconSize-3, iconSize-3).TextColor(a.look.muted)
		})
	})
	if b.Clicked() {
		a.modelOpen = !a.modelOpen
	}
	ui.PopoverBase(c, b, &a.modelOpen, func(panel ui.Element) {
		a.floating(panel, radiusBlock).Margin(panelGap, 0).Padding(panelPad).Width(selectorWidth)
		a.modelPanel(c)
	})
}

// modelPanel builds the selector's content: the models, then the efforts.
func (a *App) modelPanel(c *ui.Context) {
	for _, m := range a.catalog.Models {
		var mark *ui.SVG
		if m.ID == a.model() {
			mark = iconCheck
		}
		if a.menuRow(c, "model-"+m.ID, a.modelName(m.ID), mark).Clicked() {
			a.pickedModel = m.ID
		}
	}
	ui.Box(c).Height(1).Margin(panelPad, 0).Background(a.look.line)
	a.label(c, "Effort").Padding(panelPad/2, menuPad)
	a.efforts(c)
}

// menuPad is the room left and right of a row of a panel.
const menuPad = 10

// menuRow builds one row of a panel: a label, with a mark at its end when
// one is given.
func (a *App) menuRow(c *ui.Context, key, label string, mark *ui.SVG) ui.Element {
	row := ui.ButtonBase(c.Key(key)).Height(menuRow).PaddingX(menuPad).Radius(radiusControl - 2).
		FontSize(sizeUI).TextColor(a.look.text)
	if row.Hovered() {
		row.Background(a.look.fill)
	}
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(gapLoose).Children(func() {
			ui.Text(c, label).SingleLine().Grow(1).MinWidth(0)
			if mark != nil {
				ui.Icon(c, mark).Size(iconSize, iconSize).TextColor(a.look.text2)
			}
		})
	})
	return row
}

// efforts builds the row of efforts as one segmented control.
func (a *App) efforts(c *ui.Context) {
	chosen := 0
	for i, e := range a.catalog.Efforts {
		if e == a.effort() {
			chosen = i
		}
	}
	before := chosen
	seg := ui.SegmentedBase(c, &chosen, len(a.catalog.Efforts))
	seg.Track.Padding(2).Radius(radiusControl).Background(a.look.fill).Label("Effort").Children(func() {
		for i, e := range a.catalog.Efforts {
			s := seg.Segment(i).Height(menuRow - 4).Radius(radiusControl - 2).Center().FontSize(sizeCaption).TextColor(a.look.text2)
			if i == chosen {
				s.Background(a.look.raised).TextColor(a.look.text).Shadow(0, 0, 0, hairline, a.look.line2)
			}
			s.Children(func() { ui.Text(c, effortName(e)).SingleLine() })
		}
	})
	seg.Track.FillEqually()
	if chosen != before {
		a.pickedEffort = a.catalog.Efforts[chosen]
	}
}

// model is the model the next Run uses: the one picked here, else the one
// the conversation used last, else the Daemon's default.
func (a *App) model() string {
	if a.pickedModel != "" {
		return a.pickedModel
	}
	if s, ok := a.session(a.selected); ok && s.Model != "" {
		return s.Model
	}
	return a.catalog.DefaultModel
}

// effort is the effort the next Run uses, chosen as model is.
func (a *App) effort() string {
	if a.pickedEffort != "" {
		return a.pickedEffort
	}
	if s, ok := a.session(a.selected); ok && s.Effort != "" {
		return s.Effort
	}
	return a.catalog.DefaultEffort
}

// modelLabel names the model and the effort of the next Run, as the person
// reads them.
func (a *App) modelLabel() (name, effort string) {
	if a.model() == "" {
		return "No model", ""
	}
	return a.modelName(a.model()), effortName(a.effort())
}

// contextRing builds the ring that shows how full the model's context window
// is, with the share beside it once it is at least 1%. used is a share
// between 0 and 1.
func (a *App) contextRing(c *ui.Context, used float32) ui.Element {
	b := ui.ButtonBase(c.Key("context")).Height(controlHeight).PaddingX(padControl).Radius(radiusControl).
		FontSize(sizeUI).TextColor(a.look.text2).Tooltip("How full the model's context is")
	if b.Hovered() {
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
	return b
}

// percent turns a share into a percentage.
const percent = 100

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

// half is the share past which an arc is the larger of its circle's two.
const half = 0.5
