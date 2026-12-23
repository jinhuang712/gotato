package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the Settings view, in points.
const (
	// settingsPad is the room around a page.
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
	// settingsBackGap is the room under the way back to the conversations.
	settingsBackGap = 10
	// pageTitle is the size of a page's title.
	pageTitle = 20
)

// The pages of the Settings view, in order: the models and when their
// conversations compact, the MCP servers whose tools the Agent has, the rules
// it follows, how the window looks, what its keys do, and the version with the
// folders the app keeps.
const (
	pageModels = iota
	pageMCP
	pageRules
	pageAppearance
	pageKeymap
	pageAbout
)

// settingsPages are the names of the pages of the Settings view, in order.
var settingsPages = []string{"Models", "MCP servers", "Rules", "Appearance", "Keymap", "About"}

// settings builds the Settings view: the page that is open, in a column
// over the whole width beside the sidebar, which lists the pages. Escape
// goes back to the conversation.
func (a *App) settings() {
	a.prefs.keys["escape"].bind(func() {
		a.panes.settingsShown.Set(false)
	})
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		ui.DynamicOn(a.panes.settingsPage.Get, a.settingsPageView)
	})
}

// settingsSide builds the sidebar while Settings show: the way back to the
// conversations, and the pages, each beside its icon.
func (a *App) settingsSide() {
	ui.Column().Style(s.Padding(0, sidePad, sidePad, sidePad), s.Gap(1)).Children(func() {
		a.sideAction("back", iconLeft, "Settings").
			Style(s.TextColor(a.look.text), s.FontWeight(s.Weight(weightMedium)), s.Margin(0, 0, settingsBackGap, 0)).
			OnClick(func() { a.panes.settingsShown.Set(false) })
		for i, name := range settingsPages {
			a.sideAction("page-"+name, pageIcons[i], name).
				Style(s.When(func() bool { return a.panes.settingsPage.Get() == i }, sideOn)).
				OnClick(func() { a.panes.settingsPage.Set(i) })
		}
	})
}

// settingsPageView builds page, an index of settingsPages, under its title.
func (a *App) settingsPageView(page int) {
	if page == pageMCP {
		ui.OnCleanup(func() { a.mcp.usage.Set(false) })
		ui.DynamicOn(a.mcp.usage.Get, func(usage bool) {
			a.mcp.reloadMCP()
			if usage {
				a.settingsScroll(a.mcp.mcpContext)
			} else {
				a.settingsScroll(a.mcp.mcpPage)
			}
		})
		return
	}
	if page == pageRules {
		a.rules.reloadRules()
		a.settingsScroll(a.rules.rulesPage)
		return
	}
	a.settingsScroll(func() {
		a.pageTitle(page)
		if page == pageModels {
			a.models.modelsPage()
			return
		}
		a.plainPage(page)
	})
}

// plainPage builds a page that is one list of blocks. One that opens on a
// block, whose edge and not its first row's text keeps settingsTitleGap under
// the title, stands settingsRowInset lower than one that opens on a heading.
func (a *App) plainPage(page int) ui.Element {
	body, over := a.aboutPage, float32(settingsRowInset)
	switch page {
	case pageAppearance:
		body = a.appearancePage
	case pageKeymap:
		body, over = a.shortcutsPage, 0
	}
	return ui.Column().Key(settingsPages[page]).Style(s.Gap(settingsGroupGap), s.Margin(over, 0, 0, 0)).Children(body)
}

// pageTitle builds the title of page, an index of settingsPages, with the
// Models menu at its end. The row is as tall as a control on every
// page, so the title stands at one height whether the page has an action at
// its end or not, and the menu's icon stands over the icons that end the rows.
func (a *App) pageTitle(page int) {
	ui.Row().Style(s.Align(s.Center), s.Height(controlHeight), s.Margin(0, 0, settingsTitleGap-settingsRowInset, 0)).Children(func() {
		ui.Text(settingsPages[page]).Style(s.FontSize(pageTitle), s.FontWeight(s.Weight(weightMedium)), s.Grow(1))
		if page == pageModels {
			ui.Row().Style(s.Margin(0, rowEnd, 0, 0)).Children(a.models.modelsMenu)
		}
	})
}

// settingsRowInset is how far a row's text sits under its top edge, which
// the room under a page's title takes off so the title and the first row
// keep settingsTitleGap between them.
const settingsRowInset = settingRowPad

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

// pathValue builds a path in the code face, on one line, cut in its middle
// when it is too long.
func (a *App) pathValue(path string) ui.Element {
	return ui.Text(a.short(path)).Style(s.Font("monospace"), s.FontSize(sizeCode), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()

}
