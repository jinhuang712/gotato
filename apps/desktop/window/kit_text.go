package window

import (
	"math"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// label builds one line of secondary text in the size of a caption.
func (k *kit) label(text string) ui.Element {
	return k.labelOf(func() string { return text })
}

// labelOf builds a label whose text follows what text reads.
func (k *kit) labelOf(text func() string) ui.Element {
	return ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(k.look.muted), s.SingleLine(true))
}

// figures builds one word or number of the card.
func (k *kit) figures(text string, ink s.Color) ui.Element {
	return k.figuresOf(func() string { return text }, ink)
}

// figuresOf builds a word or number of the card that follows what text reads.
func (*kit) figuresOf(text func() string, ink s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
}

// cell builds one right-aligned number of a fixed width.
func (*kit) cell(text string, width float32, color s.Color) ui.Element {
	return ui.Text(text).Style(s.Width(width), s.NoShrink(true), s.TextAlign(s.End), s.FontSize(sizeUI), s.FontFeatures("tnum"), s.TextColor(color), s.SingleLine(true))
}

// factLine builds one line of the facts of the Context, which shows while
// text says something.
func (k *kit) factLine(text func() string) {
	line := ui.NewMemo(text)
	ui.Show(func() bool { return line.Get() != "" }, func() {
		ui.Text(line).Style(s.FontSize(sizeUI), s.TextColor(k.look.text2), s.SingleLine(true))
	})
}

// factWords builds one fact of a quiet line: its icon, its words, and its value
// in the color strong.
func (k *kit) factWords(mark *ui.SVG, words, value string, ink, strong s.Color) {
	ui.Row().Style(s.Gap(gapTight), s.NoShrink(true)).Children(func() {
		k.mark(mark, ink, trendFigureIcon)
		k.figures(words, ink)
		if value != "" {
			k.figures(value, strong).Style(s.FontWeight(weightMedium))
		}
	})
}

// rule builds a line across the column with a caption in its middle.
func (k *kit) rule(text string) { k.ruleWith(nil, text) }

// ruleWith builds a line across the column with an optional icon before its
// caption, returning the caption element so callers can restyle it.
func (k *kit) ruleWith(glyph *ui.SVG, text string) (caption ui.Element) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose+gapTight)).Children(func() {
		ui.Box().Style(s.Height(1), s.Grow(1), s.Background(k.look.line))
		if glyph == nil {
			caption = k.label(text)
		} else {
			caption = ui.Row().Style(s.Gap(gapTight-1), s.TextColor(k.look.muted), s.NoShrink(true)).Children(func() {
				ui.Icon(glyph).Style(s.Width(iconSmall), s.Height(iconSmall), s.NoShrink(true))
				ui.Text(text).Style(s.FontSize(sizeCaption), s.SingleLine(true))
			})
		}
		ui.Box().Style(s.Height(1), s.Grow(1), s.Background(k.look.line))
	})
	return caption
}

// headName builds the name of a group in its header.
func (k *kit) headName(name string) ui.Element {
	return ui.Text(name).Style(s.FontSize(sizeCaption), s.FontWeight(s.Weight(weightMedium)), s.TextColor(k.look.muted),
		s.SingleLine(true), s.MinWidth(0))
}

// rowsHead builds the heading of a group, with so much room over it: its name,
// and its count at the end.
func (k *kit) rowsHead(name string, count int, over float32) {
	ui.Column().Style(s.Padding(over, listPad, 0, listPad)).Children(func() {
		contextHead(name, func() { k.figures(strconv.Itoa(count), k.look.muted) })
	})
}

// cardTitle builds the first line of a card: its name, and at its end a fact
// in the color ink.
func (k *kit) cardTitle(title string, fact func() string, ink s.Color) {
	ui.Row().Style(cardHeading, s.Height(cardHead), s.NoShrink(true), s.Gap(gapLoose)).Children(func() {
		ui.Text(title).Style(s.FontSize(sizeCaption), s.TextColor(k.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Text(fact).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.SingleLine(true), s.FontFeatures("tnum"))
	})
}

// headLine builds the first line of a card: its title, and at its end what tail
// builds.
func (k *kit) headLine(title string, tail func()) {
	ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Gap(kindApart), cardHeading).Children(func() {
		k.figures(title, k.look.text2)
		ui.Spacer()
		tail()
	})
}

// oneLine builds what a small card over the composer shows: its title, and what
// tail builds after it, in one line.
func (k *kit) oneLine(title string, tail func()) {
	ui.Row().Style(s.Height(s.Fill), s.Gap(gapLoose)).Children(func() {
		k.figures(title, k.look.text2).Style(s.Grow(1))
		tail()
	})
}

// totalFigure builds the total of a card at the end of its title.
func (k *kit) totalFigure(total string) func() {
	return func() { k.figures(total, k.look.text).Style(stressed) }
}

// cardFigure builds what a small card of the sidebar shows: its name, and
// under it one figure in the color ink, and what it is of, at the foot of a
// band of cardBand, with any line the caller builds under the band. The figure is never
// cut: when the room is short the unit gives way, and is left out. A figure
// that is still too wide was to be written in a scaled form (12k, 1.2M) by its
// caller, as thousands does.
func (k *kit) cardFigure(title, figure, of string, ink s.Color) {
	ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Padding(0, 0, 0, cardIconSlot)).Children(func() {
		ui.Text(title).Style(s.FontSize(sizeCaption), s.TextColor(k.look.text2), s.SingleLine(true), s.LetterSpacing(-0.2))
	})
	k.cardNumber(figure, of, ink)
}

// cardNumber draws the figure band beneath a small card heading.
func (k *kit) cardNumber(figure, of string, ink s.Color) {
	figureStyle := s.Of(s.FontSize(sizeCardFigure), s.FontWeight(s.Weight(weightMedium)), s.LetterSpacing(trackFigure), s.FontFeatures("tnum"))
	if !figureFits(figure, of, figureStyle) {
		of = ""
	}
	ui.Column().Style(s.Height(cardBand), s.NoShrink(true), s.Justify(s.End)).Children(func() {
		ui.Row().Style(s.Gap(gapTight), s.NoShrink(true), s.Align(s.Baseline)).Children(func() {
			ui.Text(figure).Style(figureStyle, s.TextColor(ink), s.SingleLine(true), s.NoShrink(true))
			if of != "" {
				ui.Text(of).Style(s.FontSize(sizeUI), s.TextColor(k.look.muted), s.SingleLine(true), s.NoShrink(true))
			}
		})
	})
}

// figureFits tells whether a figure in a style and the unit after it stand in
// the width of a small card.
func figureFits(figure, of string, style s.Attr) bool {
	wide := ui.ShapeText(figure, style, 0).Width
	if of != "" {
		wide += gapTight + textWidth(of, sizeUI)
	}
	return wide <= cardHalf-2*cardPadX
}

// launchSize is the size of the icon of launchMark, in points.
const launchSize = iconSize - 2

// launchMark builds the icon at the end of a row that opens a file, which shows
// while the row is under the pointer or has the focus.
func (k *kit) launchMark() {
	ui.Icon(menuLaunch).Style(s.Width(launchSize), s.Height(launchSize), s.NoShrink(true), s.TextColor(k.look.text2),
		s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
}

// tag builds a short word on a ground of its own, as Default.
func (*kit) tag(text string, ground, ink s.Color) ui.Element {
	look := s.Of(s.Height(tagHeight), s.Padding(0, tagPad, 0, tagPad), s.Radius(radiusControl-2), s.Background(ground), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
	return ui.Box().Style(look).Children(func() {
		ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.FontFeatures("tnum"), s.SingleLine(true))
	})
}

// The sizes of a keycap, in points.
const (
	// capHeight is the height of a keycap and its least width, capPad the
	// room beside a longer label, and capGap the room between two caps.
	capHeight = 22
	capPad    = 6
	capGap    = 4
	// capRadius rounds a keycap.
	capRadius = 5
)

// keycaps builds the keys of a shortcut as small filled caps.
func (k *kit) keycaps(keys []string) {
	look := s.Of(s.Height(capHeight), s.MinWidth(capHeight), s.Padding(0, capPad, 0, capPad), s.Align(s.Center), s.Justify(s.Center), s.Radius(capRadius), s.Background(k.look.fill2))
	ui.Row().Style(s.NoShrink(true), s.Gap(capGap)).Children(func() {
		for _, name := range keys {
			ui.Box().Style(look).Children(func() {
				ui.Text(name).Style(s.FontSize(sizeCaption), s.TextColor(k.look.text2), s.SingleLine(true))
			})
		}
	})
}

// textWidth is the width of a text in the given size, with figures of one width,
// up to the next whole point.
func textWidth(text string, size float32) float32 {
	return float32(math.Ceil(float64(ui.ShapeText(text, s.Of(s.FontSize(size), s.FontFeatures("tnum")), 0).Width)))
}
