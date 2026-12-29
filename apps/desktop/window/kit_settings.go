package window

import (
	"cmp"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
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
	// fieldHeight is the height of a text field, and actionRowHeight that of a row
	// that is one action.
	fieldHeight     = 32
	actionRowHeight = 40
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
func settingsScroll(body func()) {
	pagePane(ui.ScrollView(), ui.NewScrollState()).Style(s.MinWidth(0)).Children(func() {
		settingsColumn(ui.Column()).Children(body)
	})
}

// settingsColumn shapes the column a page is drawn in, centered as the
// conversation's.
func settingsColumn(col ui.Element) ui.Element {
	size := col.Size()
	narrow := func() bool { return under(size.Get().Width, 2*settingsPad+rowStart+markControlWidth+rowEnd) }
	// At high zoom, share the outer gutter with each row's own padding.
	const inset = settingsPad - rowEnd
	return col.Style(s.Width(s.Fill), s.MaxWidth(columnWidth+2*settingsPad), s.Margin(0, s.AutoMargin),
		s.Padding(sidePad, settingsPad, settingsPad, settingsPad), s.When(narrow, s.Padding(sidePad, inset, settingsPad, inset)))
}

// settingsBlock builds rows of a page of Settings that belong together in a
// filled block, which gives them the room at their sides: no line parts two
// rows, and room parts the blocks.
func settingsBlock(key string, rows func()) {
	block().Key(key).Style(s.NoShrink(true), s.Padding(blockInset, rowEnd, blockInset, rowStart)).Children(rows)
}

// plainBlock is a settingsBlock whose rows bring the room at their sides
// themselves, so that the ground of a row reaches the edge of the block.
func plainBlock(key string, rows func()) {
	block().Key(key).Style(s.NoShrink(true), s.Padding(blockInset, 0, blockInset, 0)).Children(rows)
}

// partHeadRow builds the head of a part of the page: its icon and its name,
// and what end builds at the other end.
func partHeadRow(svg *ui.SVG, name string, end func()) {
	ui.Row().Style(s.Height(partHead), s.Padding(0, rowEnd, 0, rowStart), s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
		ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(colors.text2), s.NoShrink(true))
		ui.Text(name).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.SingleLine(true), s.Grow(1))
		end()
	})
}

// partLabel builds the name of a list inside a part, as Popular.
func partLabel(name string) {
	ui.Row().Style(s.Height(labelRow), s.Padding(0, 0, 0, rowStart), s.Align(s.End)).Children(func() {
		ui.Text(name).Style(s.FontSize(sizeCaption), s.TextColor(colors.muted), s.SingleLine(true), s.Padding(0, 0, labelPad, 0))
	})
}

// settingFrame builds the row of a setting, as high as every other, whose parts
// stand in line by align.
func settingFrame(key string, align s.Alignment, parts func()) ui.Element {
	return ui.Row().Key(key).Group().
		Style(s.MinHeight(settingRowHeight), s.Padding(settingRowPad, 0, settingRowPad, 0), s.Gap(gapLoose*2), s.Align(align)).
		Children(parts)
}

// settingRow builds one row of a group: its name on the left, what body
// builds on the right, and at its end what end builds. The name and the first
// line of the value share a baseline.
func settingRow(key, name string, body, end func()) ui.Element {
	return settingFrame(key, s.Baseline, func() {
		ui.Text(name).Style(s.FontSize(sizeUI), s.Width(settingRowName), s.NoShrink(true), s.MaxLines(2))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(gapLoose)).Children(body)
		end()
	})
}

// controlRow centers a control beside its name. If that leaves too little
// room for the name, the control goes below it.
func controlRow(key, name string, control func()) {
	settingFrame(key, s.Center, func() {
		ui.Text(name).Style(s.FontSize(sizeUI), s.Basis(settingRowNameLeast), s.Grow(1), s.MinWidth(settingRowNameLeast), s.MaxLines(2))
		ui.Row().Style(s.NoShrink(true), s.MaxWidth(s.Fill)).Children(control)
	}).Style(s.Wrap(true), s.GapY(gapTight))
}

// aboutRow builds a row of About: its name, its value on one line, and its
// actions, each centered on the row, so a row with a button and one without
// hold their text at one height.
func aboutRow(key, name string, value func(), actions ...rowAction) {
	settingFrame(key, s.Center, func() {
		ui.Text(name).Style(s.FontSize(sizeUI), s.Width(settingRowName), s.NoShrink(true), s.SingleLine(true))
		ui.Row().Style(s.Grow(1), s.MinWidth(0)).Children(value)
		rowActions(key, actions)
	})
}

// value builds a row's value as plain text, which wraps.
func value(text string) ui.Element {
	return ui.Text(text).Selectable().Style(s.FontSize(sizeUI), s.LineHeight(lineHeight), s.Grow(1), s.MinWidth(0))
}

// rowAction pairs a button's label with what it does.
type rowAction struct {
	label string
	do    func()
}

// hoverActions builds the actions at the end of a row of a group, drawn only
// while the pointer or the keyboard is on the row.
func hoverActions(key string, actions []rowAction) {
	ui.Row().Style(s.NoShrink(true), onItsRow).Children(func() {
		rowActions(key, actions)
	})
}

// rowActions builds the actions at the end of a row as quiet text buttons.
func rowActions(key string, actions []rowAction) {
	if len(actions) == 0 {
		return
	}
	ui.Row().Style(s.NoShrink(true), s.Gap(2), s.Margin(0, -padControl, 0, 0)).Children(func() {
		for _, act := range actions {
			textButton(key+"/"+act.label, act.label, nil, nil).OnClick(act.do)
		}
	})
}

// settingsAction builds a row that is one action, with its icon and its label in
// line with those of a partHeadRow, and what end builds at its end, which may be
// nil.
func settingsAction(key string, svg *ui.SVG, label string, do, end func()) {
	actionRow(key, rowAction{label, do}, gapLoose, func() { plainIcon(svg) }, end)
}

// providerAction is a settingsAction among the rows of providers, with its icon
// in the room of their marks and its label in line with their names.
func providerAction(key string, svg *ui.SVG, label string, do func()) {
	actionRow(key, rowAction{label, do}, rowGap, func() { rowIcon(svg) }, nil)
}

// actionRow builds a row that is one action: what mark builds, the label gap
// after it, and what end builds, which may be nil.
func actionRow(key string, action rowAction, gap float32, mark, end func()) {
	ui.ButtonBase().Key(key).Label(action.label).OnClick(action.do).
		Style(s.TextColor(colors.text2), s.Hover(s.TextColor(colors.text))).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(actionRowHeight), s.Padding(0, rowEnd, 0, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(gap), s.Align(s.Center)).Children(func() {
					mark()
					ui.Text(action.label).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				})
				if end != nil {
					end()
				}
			})
		})
}

// plainIcon builds the icon of a row in the color of its text.
func plainIcon(svg *ui.SVG) {
	ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
}

// rowIcon builds a plainIcon in the room of a provider's mark.
func rowIcon(svg *ui.SVG) {
	ui.Box().Style(s.Width(providerMarkSize), s.Height(providerMarkSize), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() { plainIcon(svg) })
}

// field builds a text field of the page: filled, with no border.
func field(key string, value *ui.Signal[string], placeholder string) *ui.TextInputElement {
	in := ui.TextInputBase(value).Placeholder(placeholder)
	in.Key(key).Style(s.FontSize(sizeUI), s.Height(fieldHeight), s.Padding(0, padControl+2, 0, padControl+2),
		s.Radius(radiusControl), s.Background(colors.canvas), s.PlaceholderColor(colors.muted), s.MinWidth(0))
	return in
}

// pageProblems builds what the last calls of a page could not do, and what is
// wrong in its files, in red.
func pageProblems(failed []*ui.Signal[string], inFiles func() []contract.Problem) {
	bad := s.Of(s.FontSize(sizeCaption), s.TextColor(colors.bad), s.MaxLines(2), s.Padding(0, rowEnd, gapLoose, rowStart))
	for _, problem := range failed {
		ui.Show(func() bool { return problem.Get() != "" }, func() { ui.Text(problem.Get).Style(bad) })
	}
	ui.For(inFiles, contract.Problem.String, func(problem contract.Problem) {
		ui.Text(sentence(problem.String())).Style(bad)
	})
}

// providerMark builds the mark of a provider on a tile of the canvas, with a
// hairline around it: the logo of its ID in the color of the text, or the
// first letter of its name when it has no logo.
func providerMark(id, name string, size float32) {
	ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(size*markRound), s.Background(colors.canvas),
		s.Shadow(s.BoxShadow{Spread: hairline, Color: colors.line2}), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if svg := providerLogo(id); svg != nil {
			ui.Icon(svg).Style(s.Width(size*markLogo), s.Height(size*markLogo), s.TextColor(colors.text2), s.NoShrink(true))
			return
		}
		letter, _ := utf8.DecodeRuneInString(cmp.Or(name, "?"))
		ui.Text(capitalized(string(letter))).Style(s.FontSize(size*markLetter), s.FontWeight(weightMedium), s.TextColor(colors.text2), s.SingleLine(true))
	})
}
