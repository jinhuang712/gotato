package window

import (
	"encoding/json"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// toolMenu gives a tool call's line its menu, whose first entry folds and
// unfolds the call as a click on the line does. Copy input keeps the original
// arguments, not the line's summary.
func (a *App) toolMenu(line ui.Element, cv *conversation, it *timeline.Item, open func() bool) {
	c := ui.Current()
	a.popups.contextMenu(line, func(m *letterMenu) {
		action, glyph := "Expand", iconUnfold
		if open() {
			action, glyph = "Collapse", iconFold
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

// toolCopy returns the original command or the path a tool read or changed.
func toolCopy(t *timeline.ToolCall) (command, path string) {
	var args struct {
		Path    string `json:"path"`
		Command string `json:"command"`
	}
	_ = json.Unmarshal(t.Args, &args)
	switch {
	case t.ToolID == contract.ToolBash && args.Command != "":
		return args.Command, ""
	case t.Metadata[contract.MetaPath] != "":
		return "", t.Metadata[contract.MetaPath]
	}
	return "", args.Path
}
