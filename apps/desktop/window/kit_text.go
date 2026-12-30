package window

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the small texts on a ground of their own, in points.
const (
	// tagHeight is the height of a tag, as Default, and tagPad the room
	// left and right of its word.
	tagHeight = 18
	tagPad    = 6
	// capHeight is the height of a keycap and its least width, capPad the
	// room beside a longer label, and capGap the room between two caps.
	capHeight = 22
	capPad    = 6
	capGap    = 4
	// capRadius rounds a keycap.
	capRadius = 5
)

// label builds one line of secondary text in the size of a caption.
func label(text string) ui.Element {
	return labelOf(func() string { return text })
}

// labelOf builds a label whose text follows what text reads.
func labelOf(text func() string) ui.Element {
	return ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(colors.muted), s.SingleLine(true))
}

// figures builds one word or number of the card.
func figures(text string, ink s.Color) ui.Element {
	return figuresOf(func() string { return text }, ink)
}

// figuresOf builds a word or number of the card that follows what text reads.
func figuresOf(text func() string, ink s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
}

// factLine builds one line of the facts of the Context, which shows while
// text says something.
func factLine(text func() string) {
	line := ui.NewMemo(text)
	ui.Show(func() bool { return line.Get() != "" }, func() {
		ui.Text(line).Style(s.FontSize(sizeUI), s.TextColor(colors.text2), s.SingleLine(true))
	})
}

// factWords builds one fact of a quiet line: its icon, its words, and its value
// in the color strong.
func factWords(mark *ui.SVG, words, value string, ink, strong s.Color) {
	ui.Row().Style(s.Gap(gapTight), s.NoShrink(true)).Children(func() {
		iconIn(mark, ink, trendFigureIcon)
		figures(words, ink)
		if value != "" {
			figures(value, strong).Style(s.FontWeight(weightMedium))
		}
	})
}

// headName builds the name of a group in its header.
func headName(name string) ui.Element {
	return ui.Text(name).Style(s.FontSize(sizeCaption), s.FontWeight(weightMedium), s.TextColor(colors.muted),
		s.SingleLine(true), s.MinWidth(0))
}

// rule builds a line across the column with a caption in its middle.
func rule(text string) { ruleWith(nil, text) }

// ruleWith builds a line across the column with an optional icon before its
// caption, returning the caption element so callers can restyle it.
func ruleWith(glyph *ui.SVG, text string) (caption ui.Element) {
	ruleAround(func() {
		if glyph == nil {
			caption = label(text)
			return
		}
		caption = ui.Row().Style(s.Gap(gapTight-1), s.TextColor(colors.muted), s.NoShrink(true)).Children(func() {
			ui.Icon(glyph).Style(s.Width(iconSmall), s.Height(iconSmall), s.NoShrink(true))
			ui.Text(text).Style(s.FontSize(sizeCaption), s.SingleLine(true))
		})
	})
	return caption
}

// ruleAround builds a line across the column with what caption builds in its
// middle.
func ruleAround(caption func()) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose+gapTight)).Children(func() {
		ui.Box().Style(s.Height(1), s.Grow(1), s.Background(colors.line))
		caption()
		ui.Box().Style(s.Height(1), s.Grow(1), s.Background(colors.line))
	})
}

// tag builds a short word on a ground of its own, as Default.
func tag(text string, ground, ink s.Color) ui.Element {
	look := s.Of(s.Height(tagHeight), s.Padding(0, tagPad, 0, tagPad), s.Radius(radiusControl-2), s.Background(ground), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
	return ui.Box().Style(look).Children(func() {
		ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.FontFeatures("tnum"), s.SingleLine(true))
	})
}

// keycaps builds the keys of a shortcut as small filled caps.
func keycaps(keys []string) {
	look := s.Of(s.Height(capHeight), s.MinWidth(capHeight), s.Padding(0, capPad, 0, capPad), s.Align(s.Center), s.Justify(s.Center), s.Radius(capRadius), s.Background(colors.fill2))
	ui.Row().Style(s.NoShrink(true), s.Gap(capGap)).Children(func() {
		for _, name := range keys {
			ui.Box().Style(look).Children(func() {
				ui.Text(name).Style(s.FontSize(sizeCaption), s.TextColor(colors.text2), s.SingleLine(true))
			})
		}
	})
}

// textWidth is the width of a text in the given size, with figures of one width,
// up to the next whole point.
func textWidth(text string, size float32) float32 {
	return float32(math.Ceil(float64(ui.ShapeText(text, s.Of(s.FontSize(size), s.FontFeatures("tnum")), 0).Width)))
}
