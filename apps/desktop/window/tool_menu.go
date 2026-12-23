package window

import (
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// toolMenu uses the same fold as the line itself, including the verbose
// default. Copy input keeps the original arguments, not the line's summary.
func (a *App) toolMenu(line ui.Element, cv *conversation, it *timeline.Item, open func() bool) {
	c := ui.Current()
	a.popups.contextMenu(line, func(m *letterMenu) {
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
		a.opener.fileItem(m, a.toolFile(cv, it.Tool))
	})
}
