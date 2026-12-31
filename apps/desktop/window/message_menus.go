package window

import (
	"cmp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// userMenu gives the person's message its menu, which has what its bar has:
// Copy, and for a message that started a Run, Edit, Rewind and Fork.
func (a *App) userMenu(message ui.Element, cv *conversation, it *timeline.Item) {
	c := ui.Current()
	a.popups.contextMenu(message, func(m *letterMenu) {
		m.Item("Copy", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(contract.PlainMarks(it.Text, it.Files)) })
		if !it.StartsRun {
			return
		}
		m.Separator()
		if !ui.Untrack(a.convs.locked) {
			running := a.convs.menuRunning(cv.id)
			m.Item("Edit", ui.KeyE).Icon(iconEdit).DisabledWhen(running).OnClick(func() { a.editMessage(it) })
			m.Item("Rewind to here", ui.KeyR).DisabledWhen(running).OnClick(func() { a.draft.rewindTo(it) })
		}
		m.Item("Fork from here", ui.KeyF).Icon(iconFork).OnClick(func() { a.forkFrom(cv, it) })
	})
}

// replyMenu copies or quotes the selection or reply, and opens the
// conversation's usage table once it has a request.
func (a *App) replyMenu(md ui.Element, cv *conversation, it *timeline.Item) {
	c := ui.Current()
	a.popups.contextMenu(md, func(m *letterMenu) {
		selected := selectedText(md.SelectedTexts())
		m.Item("Copy", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(cmp.Or(selected, plainText(it.Text))) })
		m.Item("Copy as Markdown", ui.KeyM).OnClick(func() { c.WriteClipboard(it.Text) })
		m.Separator()
		if !ui.Untrack(a.convs.locked) {
			m.Item("Quote in the composer", ui.KeyQ).Icon(iconQuote).OnClick(func() { a.quote(cmp.Or(selected, it.Text)) })
		}
		if len(cv.live.Peek().Requests()) > 0 {
			m.Item("Open usage", ui.KeyO).Icon(iconUsage).OnClick(func() { a.panes.showInspection(inspectionTarget{card: usageTarget}) })
		}
	})
}

func (a *App) compactionMenu(line ui.Element, cv *conversation, it *timeline.Item) {
	c := ui.Current()
	a.popups.contextMenu(line, func(m *letterMenu) {
		// [CONTRACT] An earlier version can include a compaction absent from the current Context.
		if it.Compaction != nil && slices.Contains(cv.live.Peek().Items(), it) {
			m.Item("Open in Context", ui.KeyO).Icon(iconLayers).OnClick(func() { a.panes.showContext(it.ID) })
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
	a.draft.replaceWords(quoted + "\n\n" + a.draft.words.Peek())
	a.draft.focus()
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
