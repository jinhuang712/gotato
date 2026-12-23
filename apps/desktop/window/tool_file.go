package window

import (
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// fileTools are the tools whose target is one file.
var fileTools = []string{contract.ToolRead, contract.ToolWrite, contract.ToolEdit, contract.ToolView}

// toolTarget builds the target of a tool call's line, the item id, in the
// code font, marking the matches of the find field. The path of a tool whose
// target is one file is a link of its own inside the line: MyGo gives a
// click to the innermost button alone, so a click on the path opens the file
// and leaves the fold, and a click on the rest of the line folds it.
func (a *App) toolTarget(cv *conversation, id string, t *timeline.ToolCall, soft s.Attr) {
	target := func() ui.Element {
		return ui.Spans(func() []ui.Span {
			cv.state()
			return a.foundSpans(cv, id, toolLead(t), t.Summary)
		}).Style(s.Font("monospace"), s.FontSize(sizeCode), soft, s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	}
	if !slices.Contains(fileTools, t.ToolID) {
		target()
		return
	}
	path := func() string {
		cv.state()
		return t.Summary
	}
	ui.ButtonBase().Key("tool-path-"+id).Label(path).FocusRing(false).
		Style(s.Shrink(1), s.MinWidth(0), s.Justify(s.Start), s.Cursor(s.CursorPointer)).
		OnClick(func() { a.openToolFile(cv, t) }).
		Children(func() { target().Style(s.Hover(s.Underline(true))) })
}

// toolFile is the file a tool call names, as a path the system finds: the
// path its result states, or its target, against the conversation's folder
// when it is relative. It is "" for a tool whose target is no one file, and
// for a relative target of a conversation with no folder.
func (a *App) toolFile(cv *conversation, t *timeline.ToolCall) string {
	if !slices.Contains(fileTools, t.ToolID) || t.Summary == "" {
		return ""
	}
	if path := t.Metadata[contract.MetaPath]; filepath.IsAbs(path) {
		return path
	}
	if filepath.IsAbs(t.Summary) {
		return t.Summary
	}
	info, ok := a.convs.session(cv.id)
	if !ok || info.Workspace == "" {
		return ""
	}
	return filepath.Join(info.Workspace, t.Summary)
}

// openToolFile opens the file a tool call names as openFile opens a file
// handed over: a picture, and any other file in the Finder.
func (a *App) openToolFile(cv *conversation, t *timeline.ToolCall) {
	if path := a.toolFile(cv, t); path != "" {
		a.handing.openFile(handed{Path: path})
	}
}
