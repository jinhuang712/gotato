package window

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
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
		m.Item("Rename", ui.KeyR).Icon(iconEdit).OnClick(func() { a.startRename(cv.id, true) })
		m.Item("Fork", ui.KeyF).Icon(iconFork).DisabledWhen(running).OnClick(func() { a.forkWhole(cv.id) })
		m.Separator()
		a.shareItems(m, cv)
		m.Separator()
		m.Item("Open Context", ui.KeyO).Icon(menuLayers).OnClick(func() { a.openContextAt("") })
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
	cv := a.convs[id]
	return a.listedRunning(id) || cv != nil && cv.state().Run().Running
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

// userMenu gives the person's message its menu, which has what its bar has:
// Copy, and for a message that started a Run, Edit, Rewind and Fork.
func (a *App) userMenu(message ui.Element, cv *conversation, it *timeline.Item) {
	c := ui.Current()
	a.contextMenu(message, func(m *letterMenu) {
		m.Item("Copy", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(contract.PlainMarks(it.Text, it.Files)) })
		if !it.StartsRun {
			return
		}
		m.Separator()
		running := a.menuRunning(cv.id)
		m.Item("Edit", ui.KeyE).Icon(iconEdit).DisabledWhen(running).OnClick(func() { a.editMessage(it) })
		m.Item("Rewind to here", ui.KeyR).DisabledWhen(running).OnClick(func() { a.rewindTo(it) })
		m.Item("Fork from here", ui.KeyF).Icon(iconFork).OnClick(func() { a.forkFrom(cv, it) })
	})
}

// replyMenu copies or quotes the selection or reply, and opens the
// conversation's usage table once it has a request.
func (a *App) replyMenu(md ui.Element, cv *conversation, it *timeline.Item) {
	c := ui.Current()
	a.contextMenu(md, func(m *letterMenu) {
		selected := selectedText(md.SelectedTexts())
		m.Item("Copy", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(orDefault(selected, plainText(it.Text))) })
		m.Item("Copy as Markdown", ui.KeyM).OnClick(func() { c.WriteClipboard(it.Text) })
		m.Separator()
		m.Item("Quote in the composer", ui.KeyQ).Icon(menuQuote).OnClick(func() { a.quote(orDefault(selected, it.Text)) })
		if len(cv.live.Peek().Requests()) > 0 {
			m.Item("Open usage", ui.KeyO).Icon(usageMark).OnClick(func() { a.openInspection(inspectionTarget{card: usageTarget}) })
		}
	})
}

func (a *App) compactionMenu(line ui.Element, cv *conversation, it *timeline.Item) {
	c := ui.Current()
	a.contextMenu(line, func(m *letterMenu) {
		// [CONTRACT] An earlier version can include a compaction absent from the current Context.
		if it.Compaction != nil && slices.Contains(cv.live.Peek().Items(), it) {
			m.Item("Open in Context", ui.KeyO).Icon(menuLayers).OnClick(func() { a.openContextAt(it.ID) })
		}
		if it.Text != "" {
			m.Item("Copy recap", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.Text) })
		}
	})
}

// quote puts text as a Markdown quote at the start of the draft, and gives
// the composer the focus.
func (a *App) quote(text string) {
	quoted := quoteMarkdown(text)
	if quoted == "" {
		return
	}
	a.draft.Set(quoted + "\n\n" + a.draft.Peek())
	a.focusComposer()
}

// selectedText joins the parts of a selection, one paragraph to a line.
func selectedText(parts []ui.SelectedText) string {
	var lines []string
	for _, p := range parts {
		runes := []rune(p.Text)
		start, end := min(max(p.Start, 0), len(runes)), min(max(p.End, 0), len(runes))
		if start < end {
			lines = append(lines, string(runes[start:end]))
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// toolMenu uses the same fold as the line itself, including the verbose
// default. Copy input keeps the original arguments, not the line's summary.
func (a *App) toolMenu(line ui.Element, cv *conversation, it *timeline.Item, open func() bool) {
	c := ui.Current()
	a.contextMenu(line, func(m *letterMenu) {
		action, glyph := "Expand", menuUnfold
		if open() {
			action, glyph = "Collapse", menuFold
		}
		m.Item(action, ui.KeyE).Icon(glyph).OnClick(func() { cv.toggle(it.ID) })
		if command, path := toolCopy(it.Tool); command != "" {
			m.Item("Copy command", ui.KeyC).Icon(iconToolBash).OnClick(func() { c.WriteClipboard(command) })
		} else if path != "" {
			m.Item("Copy path", ui.KeyC).OnClick(func() { c.WriteClipboard(path) })
		}
		if args := it.Tool.Args; len(args) > 0 {
			m.Item("Copy input", ui.KeyI).OnClick(func() { c.WriteClipboard(string(args)) })
		}
		if output := toolOutput(it); output != "" {
			m.Item("Copy output", ui.KeyU).OnClick(func() { c.WriteClipboard(output) })
		}
		a.toolFileItem(m, cv, it.Tool)
	})
}

// toolFileItem offers the same action as clicking the path on a tool line.
func (a *App) toolFileItem(m *letterMenu, cv *conversation, t *timeline.ToolCall) {
	path := a.toolFile(cv, t)
	if path == "" {
		return
	}
	open := func() { a.openToolFile(cv, t) }
	pictured := a.pictured(handed{Path: path})
	switch {
	case pictured && a.cfg.OpenPath != nil:
		m.Item("Open", ui.KeyO).Icon(menuLaunch).OnClick(open)
	case !pictured && a.cfg.Reveal != nil:
		m.Item("Reveal in Finder", ui.KeyF).Icon(iconFolder).OnClick(open)
	}
}

// orDefault is value, or fallback when value is empty.
func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
