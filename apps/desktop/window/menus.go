package window

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// iconMore is the icon of the header's menu: three dots in a row.
var iconMore = icon(`<circle cx="3.5" cy="8" r=".9" fill="currentColor" stroke="none"/>` +
	`<circle cx="8" cy="8" r=".9" fill="currentColor" stroke="none"/><circle cx="12.5" cy="8" r=".9" fill="currentColor" stroke="none"/>`)

// headerMenu builds the header's menu button and its menu: what the person
// does to the open conversation as a whole.
func (a *App) headerMenu(c *ui.Context, cv *conversation) {
	more := a.iconButton(c, "conversation-menu", iconMore, "More")
	if a.moreOpen {
		more.Background(a.look.fill)
	}
	more.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("Rename").Chosen() {
			a.startRename(cv.id, true)
		}
		m.Separator()
		a.shareItems(c, m, cv)
		m.Separator()
		a.keepItems(m, cv)
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Open: &a.moreOpen})
}

// shareItems are the items of the header's menu that take the
// conversation out of the window: Copy as Markdown, and Export when the
// window can save a file.
func (a *App) shareItems(c *ui.Context, m *ui.Menu, cv *conversation) {
	if m.Item("Copy as Markdown").Chosen() {
		c.WriteClipboard(conversationMarkdown(cv.state.Items()))
	}
	if a.cfg.SaveFile != nil && m.Item("Export as Markdown…").Chosen() {
		a.export(cv)
	}
}

// keepItems are the items of the header's menu that look after the
// conversation: Open Context, Compact now, and Delete, the last two not
// while a Run goes.
func (a *App) keepItems(m *ui.Menu, cv *conversation) {
	running := cv.state.Run().Running
	if m.Item("Open Context").Chosen() && !a.showsContext() {
		a.ToggleContext()
	}
	if m.Item("Compact now").Disabled(running).Chosen() {
		a.compact(cv)
	}
	m.Separator()
	if m.Item("Delete").Disabled(running).Chosen() {
		a.remove(cv.id)
	}
}

// export hands the conversation's Markdown to the save dialog, off the UI
// thread, since the dialog waits for the person.
func (a *App) export(cv *conversation) {
	name := exportName(a.title())
	data := []byte(conversationMarkdown(cv.state.Items()))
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
func (a *App) userMenu(c *ui.Context, bubble ui.Element, it *timeline.Item) {
	bubble.PopoverMenu(func(m *ui.Menu) {
		if m.Item("Copy").Chosen() {
			c.WriteClipboard(it.Text)
		}
	})
}

// replyMenu gives a reply its menu: Copy the text it shows, or the part of
// it selected; Copy as Markdown; and Quote in the composer, which puts the
// part selected, or the whole reply, as a quote at the start of the draft.
func (a *App) replyMenu(c *ui.Context, md ui.Element, it *timeline.Item) {
	md.PopoverMenu(func(m *ui.Menu) {
		selected := selectedText(md.SelectedTexts())
		if m.Item("Copy").Chosen() {
			c.WriteClipboard(orDefault(selected, plainText(it.Text)))
		}
		if m.Item("Copy as Markdown").Chosen() {
			c.WriteClipboard(it.Text)
		}
		m.Separator()
		if m.Item("Quote in the composer").Chosen() {
			a.quote(orDefault(selected, it.Text))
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
	a.draft = quoted + "\n\n" + a.draft
	a.composer.Focus()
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
// path, and its output when it has one.
func (a *App) toolMenu(c *ui.Context, line ui.Element, it *timeline.Item) {
	what, text := toolCopy(it.Tool)
	output := toolOutput(it)
	if what == "" && output == "" {
		return
	}
	line.PopoverMenu(func(m *ui.Menu) {
		if what != "" && m.Item(what).Chosen() {
			c.WriteClipboard(text)
		}
		if output != "" && m.Item("Copy the output").Chosen() {
			c.WriteClipboard(output)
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
