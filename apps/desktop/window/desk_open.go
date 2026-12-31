package window

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// This file is every way that leads to the page of the files.

// viewChange opens a file of the conversation the way the person looks at files: one
// that changed shows what changed.
func (a *App) viewChange(path string) { a.viewAt(inspectionTarget{card: cardFiles, item: path}) }

// viewCode opens a file as it is on disk, at some of its lines, or at its start for none.
func (a *App) viewCode(path string, lines lineRange) {
	a.viewAt(inspectionTarget{card: cardFiles, item: path, lines: lines, code: true})
}

// viewNamed opens a file that a message names, at its lines, or for none at what the
// conversation changed in it. One that it made has nothing before it to compare with, and
// opens to be read.
func (a *App) viewNamed(path string, lines lineRange) {
	if f, known := a.files.changes.Peek().of(path); lines == (lineRange{}) && known && changeKindOf(f) == kindChanged {
		a.viewChange(path)
		return
	}
	a.viewCode(path, lines)
}

// viewAt opens the page at a file. An office document, of which the window shows the
// first page alone, opens in the app the system picks for it.
func (a *App) viewAt(target inspectionTarget) {
	switch {
	case target.item == "":
	case kindOfPath(target.item) == fileOutside:
		a.opener.openFile(target.item)
	default:
		a.panes.showInspection(target)
	}
}

// viewComments opens the page at the first comment of the draft. The code has every
// line of the file, but none that is gone.
func (a *App) viewComments() {
	if notes := a.draft.notes.Peek(); len(notes) > 0 {
		at := notes[0].spot
		target := inspectionTarget{card: cardFiles, item: at.path, spot: at}
		if at.no > 0 && !at.old {
			target.code, target.lines = true, lineAt(at.no)
		}
		a.viewAt(target)
	}
}

// commentsTile builds the comments in the row of what the next message carries. A
// click leads to them.
func (h *handing) commentsTile() {
	ui.Show(func() bool { return len(h.draft.comments()) > 0 }, func() {
		count := len(h.draft.comments())
		words := func() string {
			// Keep the last number while the tile fades out.
			count = cmp.Or(len(h.draft.comments()), count)
			return plural(count, "comment")
		}
		ui.ButtonBase().Key("comments").Label(words).Tooltip("Show the comments").
			Style(s.Height(tileHeight), s.Radius(radiusControl), s.Padding(0, padControl), s.Gap(gapTight), s.NoShrink(true), s.Background(colors.fill), tileMotion, s.Hover(s.Background(colors.fill2))).
			OnClick(h.viewComments).
			Children(func() {
				iconIn(iconComment, colors.warn, iconSize)
				ui.Text(words).Style(s.SingleLine(true), s.FontSize(sizeUI), s.FontWeight(weightMedium), s.TextColor(colors.text))
			})
	})
}

// ownFile reports whether a file is in a folder of the open conversation.
func (a *App) ownFile(path string) bool {
	cv := a.convs.currentPeek()
	return cv != nil && slices.ContainsFunc(ui.Untrack(func() []string { return a.treeRoots(cv) }), func(root string) bool {
		rest, err := filepath.Rel(root, path)
		return err == nil && filepath.IsLocal(rest)
	})
}

// viewToolFile opens the file that a tool call names: what the conversation did to it
// after a call that changed it, and else the code from the first line that was read.
func (a *App) viewToolFile(cv *conversation, t *timeline.ToolCall) {
	path := a.toolFile(cv, t)
	if t.ToolID == contract.ToolRead {
		line := firstRead(t)
		if line == 1 {
			line = 0
		}
		a.viewCode(path, lineAt(line))
		return
	}
	a.viewChange(path)
}

// firstRead is the number of the first line that a call read of its file.
func firstRead(t *timeline.ToolCall) int {
	from, _, _ := strings.Cut(t.Metadata[contract.MetaLines], "-")
	return max(atoiOr(from, 1), 1)
}
