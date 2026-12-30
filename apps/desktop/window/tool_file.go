package window

import (
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// toolTarget builds the target of a tool call's line in the
// code font, marking the matches of the find field. The path of a tool whose
// target is one file is a link of its own inside the line: MyGo gives a
// click to the innermost button alone, so a click on the path opens the file
// and leaves the fold, and a click on the rest of the line folds it.
func (a *App) toolTarget(l toolLineText, text toolText, soft s.Attr) {
	t := l.call
	font := s.Of(s.Font("monospace"), s.FontSize(sizeCode))
	target := func() ui.Element {
		return l.spans(text.beforeTarget(), text.target).Style(font, soft, s.SingleLine(true))
	}
	room := l.space(text.target, font, targetYields)
	if !toolKinds[t.ToolID].onFile {
		toolTipIfCut(target().Style(room), t.Summary)
		return
	}
	link := ui.ButtonBase().Key("tool-path-"+l.id).Label(t.Summary).FocusRing(false).
		Style(room, s.Justify(s.Start), s.Cursor(s.CursorPointer)).
		OnClick(func() { a.opener.openFile(a.toolFile(l.view.cv, t)) }).
		Children(func() { target().TruncateStart().Style(s.Hover(s.Underline(true))) })
	toolTipIfCut(link, t.Summary)
}

// toolFile is the file a tool call names, as a path the system finds: the
// path its result states, or its target, against the conversation's folder
// when it is relative. It is "" for a tool whose target is no one file, and
// for a relative target of a conversation with no folder.
func (a *App) toolFile(cv *conversation, t *timeline.ToolCall) string {
	if !toolKinds[t.ToolID].onFile || t.Summary == "" {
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
