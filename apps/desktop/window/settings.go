package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the Settings view, in points.
const (
	// settingsGroupGap is the room between two groups of rows, and
	// settingsTitleGap that under a page's title.
	settingsGroupGap = 20
	settingsTitleGap = 18
	// settingsBackGap is the room under the way back to the conversations.
	settingsBackGap = 10
	// pageTitleSize is the size of a page's title.
	pageTitleSize = 20
)

// settingsPage is a page of the Settings view, by its place in settingsPages.
type settingsPage int

const (
	// pageModels is the models, and when their conversations compact.
	pageModels settingsPage = iota
	// pageMCP is the MCP servers whose tools the Agent has.
	pageMCP
	// pageRules is the rules the Agent follows.
	pageRules
	// pageAppearance is how the window looks.
	pageAppearance
	// pageKeymap is what the keys of the window do.
	pageKeymap
	// pageAbout is the version, with the folders the app keeps.
	pageAbout
	// pageMCPUse is the context that the MCP servers take. The page of the
	// servers leads to it, and the sidebar does not list it.
	pageMCPUse
)

// settingsPages is each page of the Settings view: its name, its icon in the
// sidebar, and what builds it under its title. lead and end build what stands
// before and after the title.
var settingsPages = [...]struct {
	name      string
	icon      *ui.SVG
	build     func(a *App)
	lead, end func(a *App)
}{
	pageModels: {name: "Models", icon: iconModels, build: func(a *App) { a.models.modelsPage() }, end: func(a *App) {
		ui.Row().Style(s.Margin(0, rowEnd, 0, 0)).Children(a.models.modelsMenu)
	}},
	pageMCP:        {name: mcpTitle, icon: iconToolOther, build: func(a *App) { a.mcp.page() }},
	pageRules:      {name: "Rules", icon: iconRule, build: func(a *App) { a.rules.rulesPage() }},
	pageAppearance: {name: "Appearance", icon: iconTheme, build: func(a *App) { blockPage(settingsRowInset, a.appearancePage) }},
	pageKeymap:     {name: "Keymap", icon: iconKeys, build: func(a *App) { blockPage(0, a.shortcutsPage) }},
	pageAbout:      {name: "About", icon: iconAbout, build: func(a *App) { blockPage(settingsRowInset, a.aboutPage) }},
	pageMCPUse: {name: "MCP context", build: func(a *App) { a.mcp.context() }, lead: func(a *App) {
		iconButton("mcp-back", iconChevronLeft, "Back to "+mcpTitle).OnClick(func() { a.panes.showPage(pageMCP) })
	}, end: func(a *App) { a.mcp.groupChoice() }},
}

// listed is the page that the sidebar lists p as.
func (p settingsPage) listed() settingsPage {
	if p == pageMCPUse {
		return pageMCP
	}
	return p
}

// settings builds the Settings view: a page under its title, in a column over
// the whole width beside the sidebar, which lists the pages.
func (a *App) settings(page settingsPage) {
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		settingsScroll(func() {
			a.pageTitle(page)
			a.settingsProblem()
			settingsPages[page].build(a)
		})
	})
}

// settingsProblem shows window-level problems (such as open-file or settings
// save errors) inside Settings while Settings covers the dock banner.
func (a *App) settingsProblem() {
	line := ui.NewMemo(func() bannerLine {
		if msg := a.windowProblem.Get(); msg != "" {
			return bannerLine{text: msg, bad: true, dismissible: true}
		}
		return bannerLine{}
	})
	ui.Show(func() bool { return line.Get().text != "" }, func() {
		ui.Box().Style(s.Margin(0, 0, gapLoose, 0)).Children(func() {
			lineBlockWith(line, func() float32 { return bannerMaxHeight }, func() { a.windowProblem.Set("") })
		})
	})
}

// settingsSide builds the sidebar while Settings show: the way back to the
// conversations, and the pages, each beside its icon.
func (a *App) settingsSide() {
	ui.Column().Style(s.Padding(0, sidePad, sidePad, sidePad), s.Gap(1)).Children(func() {
		sideAction("back", iconChevronLeft, "Settings").
			Style(s.TextColor(colors.text), s.FontWeight(weightMedium), s.Margin(0, 0, settingsBackGap, 0)).
			OnClick(a.panes.close)
		for i, row := range settingsPages {
			page := settingsPage(i)
			if page.listed() != page {
				continue
			}
			button := func() {
				sideAction("page-"+row.name, row.icon, row.name).
					Style(s.When(func() bool { return a.panes.onPage(page) }, sideOn)).
					OnClick(func() { a.panes.showPage(page) })
			}
			if page == pageMCP {
				ui.Show(a.mcp.available.Get, button)
			} else {
				button()
			}
		}
	})
}

// blockPage builds a page that is one list of blocks, over points under its
// title: settingsRowInset for one that opens on a block, whose edge and not its
// first row's text keeps settingsTitleGap under the title, and none for one that
// opens on a heading.
func blockPage(over float32, body func()) {
	ui.Column().Style(s.Gap(settingsGroupGap), s.Margin(over, 0, 0, 0)).Children(body)
}

// pageTitle builds the title of a page, between what leads it and what ends it.
// The row is as tall as a control on every page, so the title stands at one
// height whether the page has an action there or not. An icon that ends it stands
// over the icons that end the rows.
func (a *App) pageTitle(page settingsPage) {
	row := settingsPages[page]
	ui.Row().Style(s.Align(s.Center), s.Gap(gapLoose), s.Height(controlHeight), s.Margin(0, 0, settingsTitleGap-settingsRowInset, 0)).Children(func() {
		if row.lead != nil {
			row.lead(a)
		}
		ui.Text(row.name).Style(s.FontSize(pageTitleSize), s.FontWeight(weightMedium), s.Grow(1))
		if row.end != nil {
			row.end(a)
		}
	})
}

// settingsRowInset is how far a row's text sits under its top edge, which
// the room under a page's title takes off so the title and the first row
// keep settingsTitleGap between them.
const settingsRowInset = settingRowPad

// pathValue builds a path in the code face, on one line, cut in its middle
// when it is too long.
func (a *App) pathValue(path string) ui.Element {
	return ui.Text(a.short(path)).Style(s.Font("monospace"), s.FontSize(sizeCode), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
}
