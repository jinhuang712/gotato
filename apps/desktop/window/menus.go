package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// iconMore is the icon of the header's menu: three dots in a row.
var iconMore = icon(`<circle cx="3.5" cy="8" r=".9" fill="currentColor" stroke="none"/>` +
	`<circle cx="8" cy="8" r=".9" fill="currentColor" stroke="none"/><circle cx="12.5" cy="8" r=".9" fill="currentColor" stroke="none"/>`)

// moreShown is the ground of the header's menu button while its menu
// shows: filled, wherever the pointer is.
var moreShown = s.Of(s.Background(colors.fill), s.Hover(s.Background(colors.fill)), s.Pressed(s.Background(colors.fill)))

// The sizes of a menu, in points: the least width of its panel, the room in
// a row over and under its label, and beside it, the room over and under the
// line between two groups, and how far under the panel its shadow falls and
// how far it spreads.
const (
	menuWidth      = 180
	menuRowPadY    = 6
	menuRowPadX    = 8
	menuLineGap    = 4
	menuShadowDrop = 6
	menuShadowBlur = 20
)

// headerMenu builds the header's menu button and its menu: what the person
// does to the open conversation as a whole. The menu lines up with the
// button's end, under it.
func (a *App) headerMenu(cv *conversation) {
	more := a.buttonMenu(a.moreOpen, ui.Placement{Align: s.End, Offset: menuPlaceGap}, func(m *letterMenu) {
		running := a.menuRunning(cv.id)
		m.Item("Rename", ui.KeyR).Icon(iconEdit).OnClick(func() { a.rename.start(renameTarget{id: cv.id, inHeader: true}) })
		m.Item("Fork", ui.KeyF).Icon(iconFork).DisabledWhen(running).OnClick(func() { a.forkWhole(cv.id) })
		m.Separator()
		a.shareItems(m, cv)
		m.Separator()
		m.Item("Open Context", ui.KeyO).Icon(menuLayers).OnClick(func() { a.panes.openContextAt("") })
		m.Item("Compact now", ui.KeyC).DisabledWhen(running).OnClick(func() { a.compact(cv) })
		m.Separator()
		m.Item("Delete", ui.KeyD).Danger(menuTrash).DisabledWhen(running).OnClick(func() { a.remove(cv.id) })
	})
	a.iconButtonIn(more.Key("conversation-menu"), iconMore, "More", controlHeight, iconSize).Style(s.Dynamic(func() s.Attr {
		if a.moreOpen.Get() {
			return moreShown
		}
		return s.Attr{}
	}))
}

// menuRunning reads both sources because the list and the first events
// of a Run can reach the window in either order.
func (a *App) menuRunning(id string) func() bool {
	return ui.NewMemo(func() bool { return a.sessionRunning(id) }).Get
}

func (a *App) sessionRunning(id string) bool {
	cv := a.convs.byID[id]
	return a.convs.listedRunning(id) || cv != nil && cv.state().Run().Running
}

// shareItems are the items of the header's menu that take the
// conversation out of the window: copy Markdown or the Session ID, and
// export when the window can save a file.
func (a *App) shareItems(m *letterMenu, cv *conversation) {
	c := ui.Current()
	m.Item("Copy as Markdown", ui.KeyM).OnClick(func() {
		c.WriteClipboard(conversationMarkdown(ui.Untrack(cv.shown).Items))
	})
	m.Item("Copy Session ID", ui.KeyI).OnClick(func() { c.WriteClipboard(cv.id) })
	if a.cfg.SaveFile != nil {
		m.Item("Export as Markdown…", ui.KeyE).Icon(menuExport).OnClick(func() { a.export(cv) })
	}
}

// export hands the conversation's Markdown to the save dialog, off the UI
// thread, since the dialog waits for the person.
func (a *App) export(cv *conversation) {
	name := exportName(a.title())
	data := []byte(conversationMarkdown(ui.Untrack(cv.shown).Items))
	go a.cfg.SaveFile(name, data)
}

// exportName is the file name a conversation is exported under: its title,
// with no character a file name cannot hold.
func exportName(title string) string {
	title = strings.TrimSpace(strings.NewReplacer("/", "-", ":", "-", "\n", " ").Replace(title))
	if title == "" {
		title = "Conversation"
	}
	return title + ".md"
}
