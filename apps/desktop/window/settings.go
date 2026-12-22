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

// The sizes of the sections of a page, in points.
const (
	// settingsSectionGap is the room between two sections of a page.
	settingsSectionGap = 40
	// settingsHeadGap is the room under a section's head, over the inset of
	// its first row, and settingsHeadLead the room over the first head,
	// under the page's title.
	settingsHeadGap  = 4
	settingsHeadLead = 14
)

// settingsSection is a part of a page of Settings: its icon and name over
// the groups body builds. A section with no name has no head, as one that
// is the whole of its page and would repeat its title.
type settingsSection struct {
	key  string
	icon *ui.SVG
	name string
	body func()
}

// sectionsOf are the sections of page, an index of settingsPages. The
// Models page has none: its providers and models are its own.
func (a *App) sectionsOf(page int) []settingsSection {
	switch page {
	case pageAppearance:
		return []settingsSection{{key: "appearance", body: a.appearancePage}}
	case pageKeymap:
		return []settingsSection{{key: "keymap", body: a.shortcutsPage}}
	default:
		return []settingsSection{{key: "about", body: a.aboutPage}}
	}
}

// settings builds the Settings view: the page that is open, in a column
// over the whole width beside the sidebar, which lists the pages. Escape
// goes back to the conversation.
func (a *App) settings() {
	a.keys["escape"].bind(func() {
		a.settingsShown.Set(false)
	})
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		ui.DynamicOn(a.settingsPage.Get, a.settingsPageView)
	})
}

// settingsSide builds the sidebar while Settings show: the way back to the
// conversations, and the pages, each beside its icon.
func (a *App) settingsSide() {
	ui.Column().Style(s.Padding(0, sidePad, sidePad, sidePad), s.Gap(1)).Children(func() {
		a.sideAction("back", iconLeft, "Settings").
			Style(s.TextColor(a.look.text), s.FontWeight(s.Weight(weightMedium)), s.Margin(0, 0, settingsBackGap, 0)).
			OnClick(func() { a.settingsShown.Set(false) })
		for i, name := range settingsPages {
			a.sideAction("page-"+name, pageIcons[i], name).
				Style(s.When(func() bool { return a.settingsPage.Get() == i }, sideOn)).
				OnClick(func() { a.settingsPage.Set(i) })
		}
	})
}

// settingsPageView builds page, an index of settingsPages, under its title.
func (a *App) settingsPageView(page int) {
	if page == pageMCP {
		ui.OnCleanup(func() { a.mcp.usage.Set(false) })
		ui.DynamicOn(a.mcp.usage.Get, func(usage bool) {
			a.reloadMCP()
			if usage {
				a.settingsScroll(a.mcpContext)
			} else {
				a.settingsScroll(a.mcpPage)
			}
		})
		return
	}
	if page == pageRules {
		a.reloadRules()
		a.settingsScroll(a.rulesPage)
		return
	}
	a.settingsScroll(func() {
		a.pageTitle(page)
		if page == pageModels {
			a.modelsPage()
			return
		}
		a.sections(page)
	})
}

func (a *App) settingsScroll(body func()) {
	pagePane(ui.ScrollView(), ui.NewScrollState()).Style(s.MinWidth(0)).Children(func() {
		a.settingsColumn(ui.Column()).Children(body)
	})
}

// sections builds the sections of page, an index of settingsPages, one
// under the other. The first head stands settingsHeadLead lower.
func (a *App) sections(page int) ui.Element {
	return ui.Column().Style(s.Gap(settingsSectionGap)).Children(func() {
		for i, sec := range a.sectionsOf(page) {
			// A page with no head opens on a block, whose edge, not its first
			// row's text, keeps settingsTitleGap under the title.
			first := i == 0 && sec.name == ""
			ui.Column().Key(sec.key).Style(s.When(func() bool { return first }, s.Margin(settingsRowInset, 0, 0, 0))).Children(func() {
				if sec.name != "" {
					a.sectionHead(sec).Style(s.When(func() bool { return i == 0 }, s.Margin(settingsHeadLead, 0, 0, 0)))
				}
				ui.Column().Style(s.Gap(settingsGroupGap)).Children(sec.body)
			})
		}
	})
}

// sectionHead builds the head of a section: its icon and its name.
func (a *App) sectionHead(sec settingsSection) ui.Element {
	return ui.Row().Style(s.Gap(gapTight), s.Align(s.Center), s.Padding(0, 0, settingsHeadGap, 0)).Children(func() {
		ui.Icon(sec.icon).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(a.look.text2))
		ui.Text(sec.name).Style(s.FontSize(sizeUI), s.FontWeight(s.Weight(weightMedium)), s.SingleLine(true))
	})
}

// settingsColumn shapes the column a page is drawn in, centered as the
// conversation's.
func (a *App) settingsColumn(col ui.Element) ui.Element {
	return col.Style(s.Width(s.Fill), s.MaxWidth(columnWidth+2*settingsPad), s.Margin(0, s.AutoMargin), s.Padding(sidePad, settingsPad, settingsPad, settingsPad))
}

// pageTitle builds the title of page, an index of settingsPages, with the
// Models menu at its end. The row is as tall as a control on every
// page, so the title stands at one height whether the page has an action at
// its end or not, and the menu's icon stands over the icons that end the rows.
func (a *App) pageTitle(page int) {
	ui.Row().Style(s.Align(s.Center), s.Height(controlHeight), s.Margin(0, 0, settingsTitleGap-settingsRowInset, 0)).Children(func() {
		ui.Text(settingsPages[page]).Style(s.FontSize(pageTitle), s.FontWeight(s.Weight(weightMedium)), s.Grow(1))
		if page == pageModels {
			ui.Row().Style(s.Margin(0, rowEnd, 0, 0)).Children(a.modelsMenu)
		}
	})
}

// settingsRowInset is how far a row's text sits under its top edge, which
// the room under a page's title takes off so the title and the first row
// keep settingsTitleGap between them.
const settingsRowInset = settingRowPad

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

// settingsBlock builds rows of a page of Settings that belong together in a
// filled block, as Models holds its own: no line parts two rows, and room
// parts the blocks.
func (a *App) settingsBlock(key string, rows func()) {
	a.block().Key(key).Style(s.NoShrink(true), s.Padding(blockInset, rowEnd, blockInset, rowStart)).Children(rows)
}

// settingsAction aligns full-row actions on the Models and MCP pages.
func (a *App) settingsAction(key string, svg *ui.SVG, label string, do, end func()) {
	ui.ButtonBase().Key(key).Label(label).OnClick(do).
		Style(s.TextColor(a.look.text2), s.Hover(s.TextColor(a.look.text))).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(askRowHeight), s.Padding(0, rowEnd, 0, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
				a.askIcon(svg)
				ui.Text(label).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				if end != nil {
					end()
				}
			})
		})
}

// settingRow builds one row of a group: its name on the left, what body
// builds on the right, and at its end what end builds. The name and the first
// line of the value share a baseline.
func (a *App) settingRow(key, name string, body, end func()) ui.Element {
	return ui.Row().Key(key).Group().
		Style(s.MinHeight(settingRowHeight), s.Padding(settingRowPad, 0, settingRowPad, 0), s.Gap(gapLoose*2), s.Align(s.Baseline)).
		Children(func() {
			ui.Text(name).Style(s.FontSize(sizeUI), s.Width(settingRowName), s.NoShrink(true), s.MaxLines(2))
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(gapLoose)).Children(body)
			end()
		})
}

// hoverActions builds the actions at the end of a row of a group, drawn only
// while the pointer or the keyboard is on the row.
func (a *App) hoverActions(key string, actions []rowAction) {
	ui.Row().Style(s.NoShrink(true), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).Children(func() {
		a.rowActions(key, a.look.text2, actions)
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
			ui.Text(name).Style(s.FontSize(sizeUI), s.Grow(1), s.MinWidth(settingRowNameLeast), s.MaxLines(2))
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
