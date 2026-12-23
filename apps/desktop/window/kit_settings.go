package window

import (
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a page of Settings, in points.
const (
	// settingsPad is the room around a page.
	settingsPad = 28
	// settingRowName is the width of a row's name, settingRowHeight the
	// least height of a row, and settingRowPad the room over and under its
	// content.
	settingRowName   = 168
	settingRowHeight = 44
	settingRowPad    = 8
	// settingRowNameLeast is the narrowest a row's name gets, over two
	// lines, before the control beside it would be cut.
	settingRowNameLeast = settingRowName / 2
	// rowStart and rowEnd are the room before and after what a row of a block
	// holds, and rowGap the room between its parts.
	rowStart = 14
	rowEnd   = 10
	rowGap   = gapLoose + 2
	// blockInset is the room over and under the rows of a block.
	blockInset = 6
	// partHead is the height of the head of a part of the page, labelRow that of
	// the row that names a list in it, and labelPad the room under that name.
	partHead = 32
	labelRow = 30
	labelPad = 6
	// fieldHeight is the height of a text field, and askRowHeight that of a row
	// that is one action.
	fieldHeight  = 32
	askRowHeight = 40
	// providerMarkSize is the size of a provider's mark in a row.
	providerMarkSize = 28
)

// The shape of a provider's mark, as shares of its size: how round its
// corners are, how tall its letter, and how wide its logo.
const (
	markRound  = 0.28
	markLetter = 0.46
	markLogo   = 0.58
)

// settingsScroll builds a page of Settings, which scrolls in its column.
func (k *kit) settingsScroll(body func()) {
	pagePane(ui.ScrollView(), ui.NewScrollState()).Style(s.MinWidth(0)).Children(func() {
		k.settingsColumn(ui.Column()).Children(body)
	})
}

// settingsColumn shapes the column a page is drawn in, centered as the
// conversation's.
func (*kit) settingsColumn(col ui.Element) ui.Element {
	return col.Style(s.Width(s.Fill), s.MaxWidth(columnWidth+2*settingsPad), s.Margin(0, s.AutoMargin), s.Padding(sidePad, settingsPad, settingsPad, settingsPad))
}

// settingsBlock builds rows of a page of Settings that belong together in a
// filled block, as Models holds its own: no line parts two rows, and room
// parts the blocks.
func (k *kit) settingsBlock(key string, rows func()) {
	k.block().Key(key).Style(s.NoShrink(true), s.Padding(blockInset, rowEnd, blockInset, rowStart)).Children(rows)
}

// plainBlock builds a block whose rows no line parts.
func (k *kit) plainBlock(key string, rows func()) {
	k.block().Key(key).Style(s.NoShrink(true), s.Padding(blockInset, 0, blockInset, 0)).Children(rows)
}

// partHeadRow builds the head of a part of the page: its icon and its name,
// and what end builds at the other end.
func (k *kit) partHeadRow(svg *ui.SVG, name string, end func()) {
	ui.Row().Style(s.Height(partHead), s.Padding(0, rowEnd, 0, rowStart), s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
		ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(k.look.text2), s.NoShrink(true))
		ui.Text(name).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.SingleLine(true), s.Grow(1))
		end()
	})
}

// partLabel builds the name of a list inside a part, as Popular.
func (k *kit) partLabel(name string) {
	ui.Row().Style(s.Height(labelRow), s.Padding(0, 0, 0, rowStart), s.Align(s.End)).Children(func() {
		ui.Text(name).Style(s.FontSize(sizeCaption), s.TextColor(k.look.muted), s.SingleLine(true), s.Padding(0, 0, labelPad, 0))
	})
}

// settingRow builds one row of a group: its name on the left, what body
// builds on the right, and at its end what end builds. The name and the first
// line of the value share a baseline.
func (*kit) settingRow(key, name string, body, end func()) ui.Element {
	return ui.Row().Key(key).Group().
		Style(s.MinHeight(settingRowHeight), s.Padding(settingRowPad, 0, settingRowPad, 0), s.Gap(gapLoose*2), s.Align(s.Baseline)).
		Children(func() {
			ui.Text(name).Style(s.FontSize(sizeUI), s.Width(settingRowName), s.NoShrink(true), s.MaxLines(2))
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(gapLoose)).Children(body)
			end()
		})
}

// controlRow builds a row whose value is a control, which is centered on
// the row's name and keeps its width: where the row is narrow, the name
// takes two lines first.
func (*kit) controlRow(key, name string, control func()) {
	ui.Row().Key(key).Group().
		Style(s.MinHeight(settingRowHeight), s.Padding(settingRowPad, 0, settingRowPad, 0), s.Gap(gapLoose*2), s.Align(s.Center)).
		Children(func() {
			ui.Text(name).Style(s.FontSize(sizeUI), s.Grow(1), s.MinWidth(settingRowNameLeast), s.MaxLines(2))
			ui.Row().Style(s.NoShrink(true)).Children(control)
		})
}

// aboutRow builds a row of About: its name, its value on one line, and its
// actions, each centered on the row, so a row with a button and one without
// hold their text at one height.
func (k *kit) aboutRow(key, name string, value func(), actions ...rowAction) {
	ui.Row().Key(key).Group().Style(s.MinHeight(settingRowHeight), s.Gap(gapLoose*2), s.Align(s.Center)).Children(func() {
		ui.Text(name).Style(s.FontSize(sizeUI), s.Width(settingRowName), s.NoShrink(true), s.SingleLine(true))
		ui.Row().Style(s.Grow(1), s.MinWidth(0)).Children(value)
		k.rowActions(key, k.look.text2, actions)
	})
}

// value builds a row's value as plain text, which wraps.
func (*kit) value(text string) ui.Element {
	return ui.Text(text).Selectable().Style(s.FontSize(sizeUI), s.LineHeight(lineHeight), s.Grow(1), s.MinWidth(0))
}

// rowAction is a quiet button at the end of a row.
type rowAction struct {
	label string
	do    func()
}

// hoverActions builds the actions at the end of a row of a group, drawn only
// while the pointer or the keyboard is on the row.
func (k *kit) hoverActions(key string, actions []rowAction) {
	ui.Row().Style(s.NoShrink(true), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).Children(func() {
		k.rowActions(key, k.look.text2, actions)
	})
}

// rowActions builds the actions at the end of a row as quiet text buttons,
// drawn in quiet until the pointer is on one, or on the row of a
// settingRow they end.
func (k *kit) rowActions(key string, quiet s.Color, actions []rowAction) {
	if len(actions) == 0 {
		return
	}
	ui.Row().Style(s.NoShrink(true), s.Gap(2), s.Margin(0, -padControl, 0, 0)).Children(func() {
		for _, act := range actions {
			k.textButton(key+"/"+act.label, act.label, nil, nil).
				Style(s.TextColor(quiet), s.GroupHover(s.TextColor(k.look.text2)), s.Hover(s.TextColor(k.look.text2))).
				OnClick(func() {
					act.do()
				})
		}
	})
}

// settingsAction aligns full-row actions on the Models and MCP pages.
func (k *kit) settingsAction(key string, svg *ui.SVG, label string, do, end func()) {
	ui.ButtonBase().Key(key).Label(label).OnClick(do).
		Style(s.TextColor(k.look.text2), s.Hover(s.TextColor(k.look.text))).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(askRowHeight), s.Padding(0, rowEnd, 0, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
				k.askIcon(svg)
				ui.Text(label).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				if end != nil {
					end()
				}
			})
		})
}

// askButton is a Settings action without a trailing value.
func (k *kit) askButton(key string, svg *ui.SVG, label string, do func()) {
	k.settingsAction(key, svg, label, do, nil)
}

// askIcon builds an icon in the room of a provider's mark.
func (*kit) askIcon(svg *ui.SVG) {
	ui.Box().Style(s.Width(providerMarkSize), s.Height(providerMarkSize), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize))
	})
}

// field builds a text field of the page: filled, with no border.
func (k *kit) field(key string, value *ui.Signal[string], placeholder string) *ui.TextInputElement {
	in := ui.TextInputBase(value).Placeholder(placeholder)
	in.Key(key).Style(s.FontSize(sizeUI), s.Height(fieldHeight), s.Padding(0, padControl+2, 0, padControl+2),
		s.Radius(radiusControl), s.Background(k.look.canvas), s.PlaceholderColor(k.look.muted), s.MinWidth(0))
	return in
}

// pageProblems builds what the last calls of a page could not do, and what is
// wrong in its files, in red.
func (k *kit) pageProblems(failed []*ui.Signal[string], inFiles func() []string) {
	bad := s.Of(s.FontSize(sizeCaption), s.TextColor(k.look.bad), s.MaxLines(2), s.Padding(0, rowEnd, gapLoose, rowStart))
	for _, problem := range failed {
		ui.Show(func() bool { return problem.Get() != "" }, func() { ui.Text(problem.Get).Style(bad) })
	}
	ui.For(inFiles, func(problem string) string { return problem }, func(problem string) {
		ui.Text(sentence(problem)).Style(bad)
	})
}

// firstLetter is the first letter of a name, in upper case.
func firstLetter(name string) string {
	r, _ := utf8.DecodeRuneInString(name)
	return string(unicode.ToUpper(r))
}

// providerMark builds the mark of a provider on a tile of the canvas, with a
// hairline around it: the logo of its ID in the color of the text, or the
// first letter of its name when it has no logo.
func (k *kit) providerMark(id, name string, size float32) {
	ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(size*markRound), s.Background(k.look.canvas),
		s.Shadow(s.BoxShadow{Spread: hairline, Color: k.look.line2}), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if svg := providerLogo(id); svg != nil {
			ui.Icon(svg).Style(s.Width(size*markLogo), s.Height(size*markLogo), s.TextColor(k.look.text2), s.NoShrink(true))
			return
		}
		letter := "?"
		if name != "" {
			letter = firstLetter(name)
		}
		ui.Text(letter).Style(s.FontSize(size*markLetter), s.FontWeight(weightMedium), s.TextColor(k.look.text2), s.SingleLine(true))
	})
}
