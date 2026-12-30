package window

import (
	"math"
	"math/bits"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	valueIcon = 13
	valueGap  = 3
	// valueOutdent brings the ink of a row's first icon, which has some room
	// around it, in line with the letters over and under it.
	valueOutdent = 1
)

// figureLook is how the text of a value looks.
var figureLook = style.Of(style.FontSize(sizeCaption), style.FontFeatures("tnum"), style.SingleLine(true))

// columnWidth keeps the gauges of the cards in one column: it allows the context
// two tabular digits and the percent sign. Wider readings keep their natural
// width.
func (d sideDetail) columnWidth() float32 {
	const digits, percentSign = 16, 11
	if d == showContext {
		return digits + percentSign
	}
	return 0
}

// width is the room a value takes in its row.
func (v sideValue) width(ctx *ui.Context) float32 {
	return float32(bits.OnesCount8(uint8(v.icons))*(valueIcon+valueGap)) + max(v.kind.columnWidth(), shapedWidth(ctx, v.text, figureLook))
}

// shapedWidth is the room a text needs to show whole.
func shapedWidth(ctx *ui.Context, text string, look style.Attr) float32 {
	return float32(math.Ceil(float64(ctx.ShapeText(text, look, 0).Width)))
}

func drawSideMark(mark sign) {
	if mark.mark != nil {
		besideSidebar(ui.Icon(mark.mark).Label(mark.name).Tooltip(mark.name)).Style(style.Width(headIcon), style.Height(headIcon), style.NoShrink(true), style.TextColor(mark.ink))
	}
}

// besideTitle builds the one value a card of the smallest size has room for.
func (c sideCard) besideTitle() {
	ui.DynamicOn(func() sidePart {
		f := c.facts.Get()
		if f.minimal {
			return f.values.items[0].sidePart
		}
		return sidePart{}
	}, func(part sidePart) {
		if part.kind != 0 {
			c.value(part, style.End)
		}
	})
}

// value builds a value after its icons, with its text at side in its column.
func (c sideCard) value(part sidePart, side style.Alignment) {
	current := func() sideValue {
		f := c.facts.Get()
		return f.values.with(part.kind)
	}
	ink := colors.text2
	if part.kind == showElapsed {
		ink = colors.running
	}
	row := ui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(valueGap), style.TextColor(ink))
	tellValues(row, func() tipWords { return current().words(c.facts.Get().values.created) })
	besideSidebar(row).Children(func() {
		switch part.icons {
		case 0:
		case showContext:
			ui.DynamicOn(func() float64 { return current().share }, sideGauge)
		case showUpdated | showCreated:
			iconIn(showUpdated.icon(), ink, valueIcon)
			iconIn(showCreated.icon(), ink, valueIcon)
		default:
			iconIn(part.icons.icon(), ink, valueIcon)
		}
		ui.Text(func() string { return current().text }).Style(figureLook, style.MinWidth(part.kind.columnWidth()), style.TextAlign(side), style.NoShrink(true))
	})
}

func sideGauge(share float64) {
	ui.Box().Style(style.Width(valueIcon), style.Height(valueIcon), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		// The ring is as wide as those of the icons beside it.
		const radius, thickness, trackAlpha = 4.5, 1.3, 0.3
		x, y := r.Center().X, r.Center().Y
		ring := (&ui.Path{}).Circle(x, y, radius)
		p.StrokePath(ring, thickness, colors.muted.Alpha(trackAlpha))
		p.StrokePath(ring.Trim(0, float32(min(share, 1))), thickness, colors.text2)
	})
}
