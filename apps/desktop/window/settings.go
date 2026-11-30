package window

import (
	"fmt"
	"strings"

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
	// pageTitle is the size of a page's title.
	pageTitle = 20
)

// The pages of the Settings view, in order.
const (
	pageModels = iota
	pageRules
	pageSkills
	pageAppearance
	pageShortcuts
	pageDaemon
)

// settingsPages are the names of the pages of the Settings view, in order.
var settingsPages = []string{"Models", "Rules", "Skills", "Appearance", "Shortcuts", "Daemon"}

// settings builds the Settings view: the list of pages and the page that is
// open, in a column. Escape goes back to the conversation.
func (a *App) settings(c *ui.Context) {
	if c.Shortcut(0, ui.KeyEscape) {
		a.settingsShown = false
	}
	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Width(settingsNav).Shrink(0).Padding(sidePad).Gap(1).Children(func() {
			for i, name := range settingsPages {
				a.settingsTab(c, i, name)
			}
		})
		if a.settingsPage == pageModels {
			// The Models page scrolls its own lists, so it fills the height.
			a.settingsColumn(c, ui.Column(c).Grow(1).MinWidth(0).MinHeight(0)).Children(func() {
				a.pageTitle(c)
				a.modelsPage(c)
			})
			return
		}
		ui.Scroll(c).Grow(1).MinWidth(0).Children(func() {
			a.settingsColumn(c, ui.Column(c)).Children(func() {
				a.pageTitle(c)
				ui.Column(c).Gap(settingsGroupGap).Children(func() { a.settingsPageBody(c) })
			})
		})
	})
}

// settingsColumn shapes the column a page is drawn in.
func (a *App) settingsColumn(_ *ui.Context, col ui.Element) ui.Element {
	return col.MaxWidth(columnWidth+2*settingsPad).Padding(sidePad, settingsPad, settingsPad, settingsPad)
}

// pageTitle builds the title of the page that is open.
func (a *App) pageTitle(c *ui.Context) {
	ui.Text(c, settingsPages[a.settingsPage]).FontSize(pageTitle).FontWeight(weightMedium).
		Padding(0, 0, settingsTitleGap-settingsRowInset, 0)
}

// settingsRowInset is how far a row's text sits under its top edge, which
// the room under a page's title takes off so the title and the first row
// keep settingsTitleGap between them.
const settingsRowInset = settingRowPad

// settingsTab builds one entry of the list of pages.
func (a *App) settingsTab(c *ui.Context, i int, name string) {
	tab := ui.ButtonBase(c.Key(name)).Height(rowHeight).PaddingX(rowPad).Radius(radiusControl).FontSize(sizeUI).TextColor(a.look.text2)
	switch {
	case i == a.settingsPage:
		tab.Background(a.look.fill2).TextColor(a.look.text)
	case tab.Hovered():
		tab.Background(a.look.fill)
	}
	tab.Children(func() { ui.Text(c, name).SingleLine().FillWidth() })
	if tab.Clicked() {
		a.settingsPage = i
	}
}

// settingsPageBody builds the groups of the page that is open.
func (a *App) settingsPageBody(c *ui.Context) {
	switch a.settingsPage {
	case pageRules:
		a.rulesPage(c)
	case pageSkills:
		a.skillsPage(c)
	case pageAppearance:
		a.appearancePage(c)
	case pageShortcuts:
		a.shortcutsPage(c)
	default:
		a.daemonPage(c)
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
func (a *App) group(c *ui.Context, key string, rows func()) {
	ui.Column(c.Key(key)).Dividers(1, a.look.line).Children(rows)
}

// settingRow builds one row of a group: its name on the left, what body
// builds on the right, and its actions at the end, muted until the pointer
// is on the row. The name and the first line of the value share a baseline.
func (a *App) settingRow(c *ui.Context, key, name string, body func(), actions ...rowAction) ui.Element {
	row := ui.Row(c.Key(key))
	quiet := a.look.muted
	if row.Hovered() {
		quiet = a.look.text2
	}
	return row.MinHeight(settingRowHeight).PaddingY(settingRowPad).Gap(gapLoose * 2).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, name).FontSize(sizeUI).TextColor(a.look.text2).Width(settingRowName).Shrink(0).MaxLines(2)
		ui.Row(c).Grow(1).MinWidth(0).Gap(gapLoose).Children(body)
		a.rowActions(c, key, quiet, actions)
	})
}

// rowActions builds the actions at the end of a row as quiet text buttons,
// drawn in quiet until the pointer is on one.
func (a *App) rowActions(c *ui.Context, key string, quiet ui.Color, actions []rowAction) {
	if len(actions) == 0 {
		return
	}
	ui.Row(c).Shrink(0).Gap(2).Margin(0, -padControl, 0, 0).Children(func() {
		for _, act := range actions {
			b := a.textButton(c, key+"/"+act.label, act.label, nil, nil)
			if !b.Hovered() {
				b.TextColor(quiet)
			}
			if b.Clicked() {
				act.do()
			}
		}
	})
}

// controlRow builds a row whose value is a control, which is centered on
// the row's name.
func (a *App) controlRow(c *ui.Context, key, name string, control func()) {
	a.settingRow(c, key, name, func() {
		ui.Spacer(c)
		control()
	}).AlignItems(ui.Center)
}

// value builds a row's value as plain text, which wraps.
func (a *App) value(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).Selectable().FontSize(sizeUI).LineHeight(lineHeight).Grow(1).MinWidth(0)
}

// pathValue builds a path in the code face, on one line, cut in its middle
// when it is too long.
func (a *App) pathValue(c *ui.Context, path string) ui.Element {
	return ui.Text(c, a.short(path)).Font("monospace").FontSize(sizeCode).SingleLine().TruncateMiddle().
		Grow(1).MinWidth(0)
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
