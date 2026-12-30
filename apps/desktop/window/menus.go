package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// headerMenu builds the header's menu button and its menu: what the person
// does to the open conversation as a whole. The menu lines up with the
// button's end, under it.
func (a *App) headerMenu(cv *conversation) {
	more := a.popups.buttonMenu(a.moreOpen, ui.Placement{Align: s.End, Offset: menuPlaceGap}, func(m *letterMenu) {
		if ui.Untrack(a.inAgent) {
			a.agentItems(m, cv)
			return
		}
		running := a.convs.menuRunning(cv.id)
		m.Item("Rename", ui.KeyR).Icon(iconEdit).OnClick(func() { a.rename.start(renameTarget{id: cv.id, inHeader: true}) })
		m.Item("Fork", ui.KeyF).Icon(iconFork).DisabledWhen(running).OnClick(func() { a.forkWhole(cv.id) })
		m.Separator()
		a.shareItems(m, cv)
		m.Separator()
		m.Item("Open Context", ui.KeyO).Icon(iconLayers).OnClick(func() { a.panes.showContext("") })
		m.Item("Compact now", ui.KeyC).DisabledWhen(running).OnClick(func() { a.compact(cv) })
		m.Separator()
		m.Item("Delete", ui.KeyD).Danger(iconTrash).DisabledWhen(running).OnClick(func() { a.remove(cv.id) })
	})
	moreButton(more.Key("conversation-menu"), "More", a.moreOpen)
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
		m.Item("Export as Markdown…", ui.KeyE).Icon(iconExport).OnClick(func() { a.export(cv) })
	}
}

// export hands the conversation's Markdown to the save dialog, off the UI
// thread, since the dialog waits for the person.
func (a *App) export(cv *conversation) {
	info := ui.Untrack(func() string {
		s, _ := a.convs.session(cv.id)
		return s.Title
	})
	name := exportName(info)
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
