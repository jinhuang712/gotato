package window

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	valueIcon   = 13
	valueGap    = 3
	valueHeight = 17
)

// Keep the break points for sizing and drawing together. A change to a
// number that fits the same space need only update its text.
type valueLayout struct {
	kinds [5]sideDetail
	row   [5]int
	rows  int
}

func (v *sideValues) layout(ctx *ui.Context) valueLayout {
	var l valueLayout
	if v.n == 1 {
		l.kinds[0], l.rows = v.items[0].kind, 1
		return l
	}
	var used float32
	for i, item := range v.items[:v.n] {
		l.kinds[i] = item.kind
		width := item.width(ctx)
		need := width
		// Reserve room for the gauge when it follows the exchange count.
		if item.kind == showExchanges && i+1 < v.n {
			need += gapLoose + v.items[i+1].width(ctx)
		}
		if i == 0 || used+need > cardTextWidth {
			l.rows++
			used = 0
		}
		l.row[i] = l.rows - 1
		used += width + gapLoose
	}
	return l
}

func (item sideValue) width(ctx *ui.Context) float32 {
	icons := 1
	if item.kind == showUpdated|showCreated {
		icons++
	}
	text := ctx.ShapeText(item.text, style.Of(style.FontSize(sizeCaption), style.FontFeatures("tnum")), 0)
	return float32(icons*(valueIcon+valueGap)) + float32(math.Ceil(float64(text.Width)))
}

func (l valueLayout) height() float32 {
	if l.rows == 0 {
		return 0
	}
	return underGap + float32(l.rows*valueHeight+l.rows-1)
}

func drawSideMark(mark sign) {
	if mark.mark != nil {
		ui.Icon(mark.mark).Label(mark.name).Tooltip(mark.name).Style(style.Width(headIcon), style.Height(headIcon), style.NoShrink(true), style.TextColor(mark.ink))
	}
}

func (c sideCard) besideTitle() {
	ui.DynamicOn(func() sideDetail {
		f := c.facts.Get()
		if f.minimal {
			return f.values.items[0].kind
		}
		return 0
	}, func(kind sideDetail) {
		if kind != 0 {
			c.value(0, kind)
		}
	})
}

func (c sideCard) belowTitle() {
	ctx := ui.Current()
	ui.DynamicOn(func() valueLayout {
		f := c.facts.Get()
		if f.minimal {
			return valueLayout{}
		}
		return f.values.layout(ctx)
	}, func(l valueLayout) {
		for row := range l.rows {
			over := 1
			if row == 0 {
				over = underGap
			}
			ui.Row().Key(-row-1).Style(style.Height(valueHeight), style.NoShrink(true), style.Margin(float32(over), 0, 0, rowIndent), style.Gap(gapLoose), style.Align(style.Center)).Children(func() {
				c.valueRow(l, row)
			})
		}
	})
}

// Dates and durations stay to the left. The exchange count and context
// gauge sit together on the right when they share a row with a time.
func (c sideCard) valueRow(l valueLayout, row int) {
	var hasTime bool
	for i, kind := range l.kinds {
		if kind == 0 || l.row[i] != row {
			continue
		}
		value := c.value(i, kind)
		clock := kind&(showExchanges|showContext) == 0
		if hasTime && !clock {
			value.Style(style.Grow(1), style.Justify(style.End))
		}
		hasTime = clock
	}
}

func (c sideCard) value(i int, kind sideDetail) ui.Element {
	current := func() sideValue { return c.facts.Get().values.items[i] }
	ink := colors.text2
	if kind == showElapsed {
		ink = colors.running
	}
	row := ui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(valueGap), style.TextColor(ink))
	return row.Tooltip(func() string { return current().tip(c.facts.Get().values.created) }).Children(func() {
		switch kind {
		case showContext:
			ui.DynamicOn(func() float64 { return current().share }, sideGauge)
		case showUpdated | showCreated:
			iconIn(showUpdated.icon(), ink, valueIcon)
			iconIn(showCreated.icon(), ink, valueIcon)
		default:
			iconIn(kind.icon(), ink, valueIcon)
		}
		ui.Text(func() string { return current().text }).Style(style.FontSize(sizeCaption), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
	})
}

func sideGauge(share float64) {
	ui.Box().Style(style.Width(valueIcon), style.Height(valueIcon), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		const thickness, trackAlpha = 1.6, 0.3
		x, y := r.Center().X, r.Center().Y
		ring := (&ui.Path{}).Circle(x, y, r.W/2-thickness)
		p.StrokePath(ring, thickness, colors.muted.Alpha(trackAlpha))
		p.StrokePath(ring.Trim(0, float32(min(share, 1))), thickness, colors.text2)
	})
}
