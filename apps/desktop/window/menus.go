package window

import (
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
// how far it spreads. menuShadowInk is how dark the shadow is, of 1.
const (
	menuWidth      = 180
	menuRowPadY    = 6
	menuRowPadX    = 8
	menuLineGap    = 4
	menuShadowDrop = 6
	menuShadowBlur = 20
	menuShadowInk  = 0.18
)

// The look of a menu over the toolkit's: its panel, a row, and the line
// between two groups, which stops short of the panel's edges as a row's
// label does.
var (
	menuPanel = s.Of(s.MinWidth(menuWidth), s.Radius(radiusControl+2), s.Shadow(s.BoxShadow{Y: menuShadowDrop, Blur: menuShadowBlur, Color: s.RGBA(0, 0, 0, menuShadowInk)}))
	menuItem  = s.Of(s.Padding(menuRowPadY, menuRowPadX), s.Radius(radiusControl))
	menuLine  = s.Of(s.Margin(menuLineGap, menuRowPadX))
)

// menuLook gives a menu the window's look. A build of a menu calls it first.
func menuLook(m *ui.Menu) {
	m.Style(menuPanel).ItemStyle(menuItem).SeparatorStyle(menuLine)
}

// headerMenu builds the header's menu button and its menu: what the person
// does to the open conversation as a whole. The menu lines up with the
// button's end, under it.
func (a *App) headerMenu(cv *conversation) {
	more := a.iconButton("conversation-menu", iconMore, "More").Style(s.Dynamic(func() s.Attr {
		if a.moreOpen.Get() {
			return moreShown
		}
		return s.Attr{}
	}))
	more.PopoverMenuButton(func(m *ui.Menu) {
		menuLook(m)
		m.Item("Rename").OnClick(func() { a.startRename(cv.id, true) })
		m.Separator()
		a.shareItems(m, cv)
		m.Separator()
		a.keepItems(m, cv)
	}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Align: s.End}, Open: a.moreOpen})
}

// shareItems are the items of the header's menu that take the
// conversation out of the window: Copy as Markdown, and Export when the
// window can save a file.
func (a *App) shareItems(m *ui.Menu, cv *conversation) {
	c := ui.Current()
	m.Item("Copy as Markdown").OnClick(func() {
		c.WriteClipboard(conversationMarkdown(ui.Untrack(cv.shown).Items))
	})
	if a.cfg.SaveFile != nil {
		m.Item("Export as Markdown…").OnClick(func() { a.export(cv) })
	}
}

// keepItems are the items of the header's menu that look after the
// conversation: Open Context, Compact now, and Delete, the last two not
// while a Run goes as the menu opens.
func (a *App) keepItems(m *ui.Menu, cv *conversation) {
	running := cv.live.Peek().Run().Running
	m.Item("Open Context").OnClick(func() {
		if !a.showsContext() {
			a.ToggleContext()
		}
	})
	m.Item("Compact now").Disabled(running).OnClick(func() { a.compact(cv) })
	m.Separator()
	m.Item("Delete").Disabled(running).OnClick(func() { a.remove(cv.id) })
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

// userMenu gives the person's message its menu: Copy.
func (a *App) userMenu(bubble ui.Element, it *timeline.Item) {
	c := ui.Current()
	bubble.PopoverMenu(func(m *ui.Menu) {
		menuLook(m)
		m.Item("Copy").OnClick(func() { c.WriteClipboard(contract.PlainMarks(it.Text, it.Files)) })
	})
}

// replyMenu gives a reply its menu: Copy the text it shows, or the part of
// it selected as the menu opens; Copy as Markdown; and Quote in the
// composer, which puts the part selected, or the whole reply, as a quote at
// the start of the draft.
func (a *App) replyMenu(md ui.Element, it *timeline.Item) {
	c := ui.Current()
	md.PopoverMenu(func(m *ui.Menu) {
		menuLook(m)
		selected := selectedText(md.SelectedTexts())
		m.Item("Copy").OnClick(func() { c.WriteClipboard(orDefault(selected, plainText(it.Text))) })
		m.Item("Copy as Markdown").OnClick(func() { c.WriteClipboard(it.Text) })
		m.Separator()
		m.Item("Quote in the composer").OnClick(func() { a.quote(orDefault(selected, it.Text)) })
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

// toolMenu gives a tool call's line its menu: copy its command or its
// path, and its output when it has one as the menu opens. A line with
// neither then shows no menu, as the toolkit shows none without an item.
func (a *App) toolMenu(line ui.Element, it *timeline.Item) {
	c := ui.Current()
	line.PopoverMenu(func(m *ui.Menu) {
		menuLook(m)
		what, text := toolCopy(it.Tool)
		if what != "" {
			m.Item(what).OnClick(func() { c.WriteClipboard(text) })
		}
		if output := toolOutput(it); output != "" {
			m.Item("Copy the output").OnClick(func() { c.WriteClipboard(output) })
		}
	})
}

// orDefault is value, or fallback when value is empty.
func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
