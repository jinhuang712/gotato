package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a tip, in points: the room around its words, the widest it gets,
// how far it stands from a side pane, and the least room between the name of a
// value and the value.
const (
	tipPadY  = 5
	tipPadX  = 9
	tipWide  = 280
	tipApart = 8
	tipCols  = 14
	// tipOver is how far a tip over an element stands from it.
	tipOver = 6
	// alphaTipName is the share of a tip's ink that the name of a value takes.
	alphaTipName = 0.62
)

// tipLook is the look of every tip: that of a menu, with the text of a label.
var tipLook = s.Of(s.Padding(tipPadY, tipPadX), s.MaxWidth(tipWide), s.Radius(radiusPanel), s.FontSize(sizeCaption), s.LineHeight(leading),
	s.Background(colors.raised), s.TextColor(colors.text), floatShadow)

// tipValue is a value in a tip after its name.
type tipValue struct{ name, value string }

// tipWords is what a tip of values says: lead in a line of its own when there is
// one, and each value in a line under it.
type tipWords struct {
	lead   string
	values []tipValue
}

// String is the words of a tip as a screen reader reads them.
func (t tipWords) String() string {
	var lines []string
	if t.lead != "" {
		lines = append(lines, t.lead)
	}
	for _, v := range t.values {
		lines = append(lines, v.name+" "+v.value)
	}
	return strings.Join(lines, "\n")
}

// tellValues gives el a tip of values, which follows what words reads.
func tellValues(el ui.Element, words func() tipWords) ui.Element {
	ui.TooltipBase(el, func() string { return words().String() }, func(tip ui.Element) {
		tip.Style(tipLook, s.Direction(s.Vertical))
		ui.Dynamic(func() {
			t := words()
			if t.lead != "" {
				ui.Text(t.lead)
			}
			for _, v := range t.values {
				ui.Row().Style(s.Gap(tipCols), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(v.name).Style(s.Opacity(alphaTipName), s.SingleLine(true))
					ui.Text(v.value).Style(s.FontFeatures("tnum"), s.SingleLine(true))
				})
			}
		})
	})
	return el
}

// tellIfCut gives el a tip of text only while some of what el shows is cut.
func tellIfCut(el ui.Element, text string) {
	same := func() string { return text }
	tellWhole(el, el, same, text)
}

// tellWhole gives el a tip of whole while the element words, which says shown, is
// cut or says less.
func tellWhole(el, words ui.Element, shown func() string, whole string) {
	cut := words.Truncated()
	el.Tooltip(func() string {
		if cut.Get() || shown() != whole {
			return whole
		}
		return ""
	})
}

// besideSidebar has the tip of el, which is in the sidebar, stand past its edge,
// so that it covers no other row.
func besideSidebar(el ui.Element) ui.Element {
	return tipPlaced(el, func(at ui.Rect) ui.Placement {
		return ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: sidebarWidth + 1 + tipApart - (at.X + at.W)}
	})
}

// besideOverview has the tip of el, which is in a card, stand before the Overview
// while the card is there, and over el while the card is over the composer.
func (r *roomView) besideOverview(el ui.Element) ui.Element {
	return tipPlaced(el, func(at ui.Rect) ui.Placement {
		edge := r.size.Get().Width - overviewWidth - 1
		if !r.overviewSeen() || at.X < edge {
			return ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: tipOver}
		}
		return ui.Placement{Side: ui.SideLeft, Align: s.Center, Offset: at.X - edge + tipApart}
	})
}

// tipPlaced places the tip of el by where el stands as the pointer or the keyboard
// comes to it, which is before the tip shows.
func tipPlaced(el ui.Element, place func(at ui.Rect) ui.Placement) ui.Element {
	come := func(in bool) {
		if in {
			el.TooltipPlacement(place(el.Bounds()))
		}
	}
	return el.OnHover(come).OnFocus(come)
}
