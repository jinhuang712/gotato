package window

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the Settings view, in points.
const (
	// settingsNav is the width of the list of pages, and settingsPad the
	// room around a page.
	settingsNav = 220
	settingsPad = 28
	// settingsGroupGap is the room between two groups of rows, and
	// settingsTitleGap that under a page's title.
	settingsGroupGap = 20
	settingsTitleGap = 18
	// settingRowName is the width of a row's name, settingRowHeight the
	// least height of a row, and settingRowPad the room over and under its
	// content.
	settingRowName   = 168
	settingRowHeight = 44
	settingRowPad    = 8
	// settingRowNameLeast is the narrowest a row's name gets, over two
	// lines, before the control beside it would be cut.
	settingRowNameLeast = settingRowName / 2
	// settingsPageLeast is the narrowest a page gets before the list of
	// pages narrows to its names: a row's name, its gap and a segmented
	// control, within the page's room.
	settingsPageLeast = settingRowName + 2*gapLoose + segmentedWidth + 2*settingsPad
	// pageTitle is the size of a page's title.
	pageTitle = 20
)

// The pages of the Settings view, in order.
const (
	pageModels = iota
	pageCompaction
	pageRules
	pageSkills
	pageAppearance
	pageShortcuts
	pageDaemon
)

// settingsPages are the names of the pages of the Settings view, in order.
var settingsPages = []string{"Models", "Compaction", "Rules", "Skills", "Appearance", "Shortcuts", "Daemon"}

// settings builds the Settings view: the list of pages and the page that is
// open, in a column. The list narrows to its names while the page beside it
// would be too narrow, as in a zoomed window. Escape goes back to the
// conversation.
func (a *App) settings() {
	ui.Shortcut(0, ui.KeyEscape, func() {
		a.settingsShown.Set(false)
	})
	row := ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch))
	size := row.Size()
	nav := func() s.Length {
		if w := size.Get().Width; w > 0 && w-settingsNav < settingsPageLeast {
			return s.Px(settingsNavLeast())
		}
		return s.Px(settingsNav)
	}
	row.Children(func() {
		ui.Column().Style(s.Width(nav), s.NoShrink(true), s.Padding(sidePad), s.Gap(1)).Children(func() {
			for i, name := range settingsPages {
				a.settingsTab(i, name)
			}
		})
		ui.DynamicOn(a.settingsPage.Get, a.settingsPageView)
	})
}

// settingsNavLeast is the width of the list of pages narrowed to its
// widest name.
func settingsNavLeast() float32 {
	widest := float32(0)
	for _, name := range settingsPages {
		widest = max(widest, textWidth(name, sizeUI))
	}
	return widest + 2*(rowPad+sidePad)
}

// settingsPageView builds page, an index of settingsPages, under its title.
func (a *App) settingsPageView(page int) {
	if page == pageModels {
		// The Models page scrolls its own lists, so it fills the height.
		a.settingsColumn(ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0))).Children(func() {
			a.pageTitle(page)
			a.modelsPage()
		})
		return
	}
	ui.ScrollView().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
		a.settingsColumn(ui.Column()).Children(func() {
			a.pageTitle(page)
			ui.Column().Style(s.Gap(settingsGroupGap)).Children(func() { a.settingsPageBody(page) })
		})
	})
}

// settingsColumn shapes the column a page is drawn in.
func (a *App) settingsColumn(col ui.Element) ui.Element {
	return col.Style(s.MaxWidth(columnWidth+2*settingsPad), s.Padding(sidePad, settingsPad, settingsPad, settingsPad))
}

// pageTitle builds the title of page, an index of settingsPages.
func (a *App) pageTitle(page int) {
	ui.Text(settingsPages[page]).Style(s.FontSize(pageTitle), s.FontWeight(s.Weight(weightMedium)), s.Padding(0, 0, settingsTitleGap-settingsRowInset, 0))
}

// settingsRowInset is how far a row's text sits under its top edge, which
// the room under a page's title takes off so the title and the first row
// keep settingsTitleGap between them.
const settingsRowInset = settingRowPad

// settingsTab builds one entry of the list of pages.
func (a *App) settingsTab(i int, name string) {
	tab := a.navRow(name, func() bool { return a.settingsPage.Get() == i }, a.look.text2)
	tab.Children(func() { ui.Text(name).Style(s.SingleLine(true), s.Width(s.Fill)) })
	tab.OnClick(func() {
		a.settingsPage.Set(i)
	})
}

// settingsPageBody builds the groups of page, an index of settingsPages.
func (a *App) settingsPageBody(page int) {
	switch page {
	case pageCompaction:
		a.compactionPage()
	case pageRules:
		a.rulesPage()
	case pageSkills:
		a.skillsPage()
	case pageAppearance:
		a.appearancePage()
	case pageShortcuts:
		a.shortcutsPage()
	default:
		a.daemonPage()
	}
}

// rowAction is a quiet button at the end of a row.
type rowAction struct {
	label string
	do    func()
}

// openAction and revealAction open a path, and show it in Finder. Each is
// absent when the window was given no way to do it.
func (a *App) openAction(label, path string) []rowAction {
	if a.cfg.OpenPath == nil || path == "" {
		return nil
	}
	return []rowAction{{label, func() { a.cfg.OpenPath(path) }}}
}

func (a *App) revealAction(path string) []rowAction {
	if a.cfg.Reveal == nil || path == "" {
		return nil
	}
	return []rowAction{{"Reveal in Finder", func() { a.cfg.Reveal(path) }}}
}

// group builds rows that belong together, parted by hairlines.
func (a *App) group(key string, rows func()) {
	ui.Column().Key(key).Dividers(s.Rule{Width: 1, Color: a.look.line}).Children(rows)
}

// settingRow builds one row of a group: its name on the left, what body
// builds on the right, and its actions at the end, muted until the pointer
// is on the row. The name and the first line of the value share a baseline.
func (a *App) settingRow(key, name string, body func(), actions ...rowAction) ui.Element {
	return ui.Row().Key(key).Group().
		Style(s.MinHeight(settingRowHeight), s.Padding(settingRowPad, 0, settingRowPad, 0), s.Gap(gapLoose*2), s.Align(s.Baseline)).
		Children(func() {
			ui.Text(name).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.Width(settingRowName), s.NoShrink(true), s.MaxLines(2))
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(gapLoose)).Children(body)
			a.rowActions(key, a.look.muted, actions)
		})
}

// rowActions builds the actions at the end of a row as quiet text buttons,
// drawn in quiet until the pointer is on one, or on the row of a
// settingRow they end.
func (a *App) rowActions(key string, quiet s.Color, actions []rowAction) {
	if len(actions) == 0 {
		return
	}
	ui.Row().Style(s.NoShrink(true), s.Gap(2), s.Margin(0, -padControl, 0, 0)).Children(func() {
		for _, act := range actions {
			a.textButton(key+"/"+act.label, act.label, nil, nil).
				Style(s.TextColor(quiet), s.GroupHover(s.TextColor(a.look.text2)), s.Hover(s.TextColor(a.look.text2))).
				OnClick(func() {
					act.do()
				})
		}
	})
}

// controlRow builds a row whose value is a control, which is centered on
// the row's name and keeps its width: where the row is narrow, the name
// takes two lines first.
func (a *App) controlRow(key, name string, control func()) {
	ui.Row().Key(key).Group().
		Style(s.MinHeight(settingRowHeight), s.Padding(settingRowPad, 0, settingRowPad, 0), s.Gap(gapLoose*2), s.Align(s.Center)).
		Children(func() {
			ui.Text(name).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.Grow(1), s.MinWidth(settingRowNameLeast), s.MaxLines(2))
			ui.Row().Style(s.NoShrink(true)).Children(control)
		})
}

// value builds a row's value as plain text, which wraps.
func (a *App) value(text string) ui.Element {
	return ui.Text(text).Selectable().Style(s.FontSize(sizeUI), s.LineHeight(lineHeight), s.Grow(1), s.MinWidth(0))
}

// pathValue builds a path in the code face, on one line, cut in its middle
// when it is too long.
func (a *App) pathValue(path string) ui.Element {
	return ui.Text(a.short(path)).Style(s.Font("monospace"), s.FontSize(sizeCode), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()

}

// title writes a layer's name with a capital.
func title(layer string) string {
	if layer == "" {
		return layer
	}
	return strings.ToUpper(layer[:1]) + layer[1:]
}

// kibibyte is the count of bytes a size is written in past it.
const kibibyte = 1024

// bytesOf writes a size in bytes in a few characters.
func bytesOf(n int) string {
	if n < kibibyte {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%.1f KiB", float64(n)/kibibyte)
}
