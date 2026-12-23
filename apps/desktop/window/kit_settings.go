package window

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// settingsBlock builds rows of a page of Settings that belong together in a
// filled block, as Models holds its own: no line parts two rows, and room
// parts the blocks.
func (k *kit) settingsBlock(key string, rows func()) {
	k.block().Key(key).Style(s.NoShrink(true), s.Padding(blockInset, rowEnd, blockInset, rowStart)).Children(rows)
}

// plainBlock builds a block whose rows no line parts.
func (k *kit) plainBlock(key string, rows func()) ui.Element {
	return k.block().Key(key).Style(s.NoShrink(true), s.Padding(blockInset, 0, blockInset, 0)).Children(rows)
}

// partHeadRow builds the head of a part of the page: its icon and its name,
// and what end builds at the other end.
func (k *kit) partHeadRow(svg *ui.SVG, name string, end func()) {
	ui.Row().Style(s.Height(partHead), s.Padding(0, rowEnd, 0, rowStart), s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
		ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(k.look.text2), s.NoShrink(true))
		ui.Text(name).Style(s.FontSize(sizeUI), s.FontWeight(s.Weight(weightMedium)), s.SingleLine(true), s.Grow(1))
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
func (k *kit) settingRow(key, name string, body, end func()) ui.Element {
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
func (k *kit) controlRow(key, name string, control func()) {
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
func (k *kit) value(text string) ui.Element {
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
func (k *kit) askIcon(svg *ui.SVG) {
	ui.Box().Style(s.Width(providerMarkSize), s.Height(providerMarkSize), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize))
	})
}

// connectButton builds the button that connects a provider, on a ground of
// its own.
func (k *kit) connectButton(key string, label func() string) ui.Element {
	return k.textButtonOf(key, label, nil, nil).Style(s.NoShrink(true), s.Background(k.look.fill2))
}

// field builds a text field of the page: filled, with no border.
func (k *kit) field(key string, value *ui.Signal[string], placeholder string) *ui.TextInputElement {
	in := ui.TextInputBase(value).Placeholder(placeholder)
	in.Key(key).Style(s.FontSize(sizeUI), s.Height(fieldHeight), s.Padding(0, padControl+2, 0, padControl+2), s.Radius(radiusControl), s.Background(k.look.canvas), s.PlaceholderColor(k.look.muted), s.MinWidth(0))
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
			letter = strings.ToUpper(string([]rune(name)[0]))
		}
		ui.Text(letter).Style(s.FontSize(size*markLetter), s.FontWeight(s.Weight(weightMedium)), s.TextColor(k.look.text2), s.SingleLine(true))
	})
}

// The shape of a provider's mark, as shares of its size: how round its
// corners are, how tall its letter, and how wide its logo.
const (
	markRound  = 0.28
	markLetter = 0.46
	markLogo   = 0.58
)

// providerLabel names a provider over its models, with over points of room
// over the name: a group after the models of another provider stands apart
// from them.
func (k *kit) providerLabel(name string, over float32) {
	k.label(name).Key("provider-" + name).Style(s.Padding(over, menuPad, panelPad/2, menuPad))
}

// menuRow builds one row of a panel: a label, with a check mark at its end
// while marked, when marked is given.
func (k *kit) menuRow(key, label string, marked func() bool) ui.Element {
	return ui.ButtonBase().Key(key).Style(s.Height(menuRow), s.Padding(0, menuPad, 0, menuPad), s.Radius(radiusPick), s.FontSize(sizeUI), s.TextColor(k.look.text), rowGround).FocusRing(false).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose)).Children(func() {
				ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				if marked != nil {
					ui.Show(marked, func() {
						ui.Icon(iconCheck).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(k.look.text2))
					})
				}
			})
		})
}

// menuLine builds one row of a menu: a label, and a muted note at its end.
func (k *kit) menuLine(key, label, note string) ui.Element {
	return ui.ButtonBase().Key(key).FocusRing(false).
		Style(s.Height(menuRow), s.Padding(0, menuPad, 0, menuPad), s.Radius(radiusPick), s.FontSize(sizeUI), s.TextColor(k.look.text), rowGround).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose)).Children(func() {
				ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				ui.Text(note).Style(s.SingleLine(true), s.TextColor(k.look.muted), s.FontSize(sizeCaption))
			})
		})
}

// rowCell builds the button of one row of a card, with the ground the pointer
// fills it with: hover, or none for a row that does nothing. key names it
// among its siblings and label to a screen reader.
func (k *kit) rowCell(key, label string, hover s.Attr) ui.Element {
	cell := ui.ButtonBase().Key(key).Label(label)
	return cell.Style(s.Height(fileRow), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(gapLoose), s.Padding(0, filePad), s.Radius(radiusControl-cardPadX/2), s.Align(s.Start), s.Justify(s.Start), hover)
}

// rowText builds the name of a row in the color ink, and under it the text sub
// reads, with more as its look.
func (k *kit) rowText(name string, ink s.Color, sub func() string, more s.Attr) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(fileTop, 0, 0, 0)).Children(func() {
		ui.Text(name).Style(s.FontSize(sizeUI), s.LineHeight(fileLine), s.TextColor(ink), s.SingleLine(true)).TruncateMiddle()
		ui.Text(sub).Style(s.FontSize(sizeFolder), s.LineHeight(folderLine), s.TextColor(k.look.muted), s.SingleLine(true), more).TruncateMiddle()
	})
}

// tallyCell builds one tally as its icon and its count. The pointer on it says
// it in words.
func (k *kit) tallyCell(t tally, size, gap float32) {
	ui.Row().Tooltip(t.says()).Style(s.Gap(gap), s.NoShrink(true)).Children(func() {
		k.mark(t.mark, t.ink, size)
		k.figures(strconv.Itoa(t.n), k.look.text)
	})
}

// tallyLine builds the tallies side by side, each as an icon of the given size
// and its count.
func (k *kit) tallyLine(tallies []tally, size, gap float32) {
	for _, t := range tallies {
		k.tallyCell(t, size, gap)
	}
}

// tallyTitle builds the first line of a medium card: its title, and at its end
// the tallies as small icons.
func (k *kit) tallyTitle(title string, tallies []tally) {
	total := 0
	for _, t := range tallies {
		total += t.n
	}
	gap, apart := smallGaps(total, len(tallies))
	ui.Row().Style(cardHeading, s.Height(cardHead), s.NoShrink(true), s.Gap(gapLoose)).Children(func() {
		k.figures(title, k.look.text2)
		ui.Spacer()
		ui.Row().Style(s.Gap(apart), s.NoShrink(true)).Children(func() { k.tallyLine(tallies, kindSmall, gap) })
	})
}

// counted builds the name of a card and how many it counts.
func (k *kit) counted(title string, n int) {
	ui.Row().Style(s.Padding(0, 0, 0, cardIconSlot), s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
		k.figures(title, k.look.text2)
		k.figures(strconv.Itoa(n), k.look.text).Style(stressed)
	})
}

// lineFace builds what a small card over the composer shows: its title and its
// tallies, in one line.
func (k *kit) lineFace(title string, tallies []tally) {
	ui.Row().Style(s.Height(s.Fill), s.Gap(kindApart)).Children(func() {
		k.figures(title, k.look.text2).Style(s.Grow(1))
		k.tallyLine(tallies, iconSize, kindGap)
	})
}

// smallFace builds what a small card of the sidebar shows: its title, the total
// as one figure, and under it the tallies.
func (k *kit) smallFace(title string, total int, tallies []tally) {
	gap, apart := smallGaps(total, len(tallies))
	k.smallFaceWith(title, total, tallies, gap, apart)
}

// smallFaceWith builds a small card of the sidebar as smallFace does, with the
// room between its icons and counts that the caller chose.
func (k *kit) smallFaceWith(title string, total int, tallies []tally, gap, apart float32) {
	k.cardFigure(title, strconv.Itoa(total), "", k.look.text)
	ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Gap(apart)).Children(func() { k.tallyLine(tallies, kindSmall, gap) })
}

// inspectionCounts gives the full list the same numeric lead as Context.
// The named counts can wrap without shortening a file type or task state.
func (k *kit) inspectionCounts(total, label string, kinds []tally, extra func()) {
	ui.Column().Label(label).Style(s.NoShrink(true), s.Gap(cardBarUnder), s.Margin(0, 0, cardBarUnder, 0)).Children(func() {
		measurementHeading(func() string { return total }, extra)
		// With files of one kind, the total and the heading of the list say it.
		if len(kinds) > 1 {
			ui.Row().Style(s.Wrap(true), s.Gap(totalApart)).Children(func() {
				for _, t := range kinds {
					ui.Row().Style(s.Gap(kindGap), s.NoShrink(true)).Children(func() {
						k.mark(t.mark, t.ink, iconSize)
						k.figures(capitalized(t.word), k.look.text2)
						k.figures(strconv.Itoa(t.n), k.look.text).Style(stressed)
					})
				}
			})
		}
	})
}

// measurementHeading leads an expanded card with its value and related figures.
func measurementHeading(value func() string, extra func()) {
	ui.Row().Style(s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
		ui.Text(value).Style(s.FontSize(contextFigure), s.FontWeight(weightMedium), s.FontFeatures("tnum"))
		if extra != nil {
			extra()
		}
	})
}
