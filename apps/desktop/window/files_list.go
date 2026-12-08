package window

import (
	"fmt"
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The measures of a list of changed files, in points.
const (
	// fileRow is the height of one file, fileColumn the least width of a
	// column of files, fileApart the room between two columns, and maxColumns
	// the most there are.
	fileRow    = 38
	fileColumn = 220
	fileApart  = 28
	maxColumns = 2
	// filesShown is the most files a card shows at once, and filesTall the
	// most its details do.
	filesShown = 6
	filesTall  = 8
	// filePad is how far the ground of a file reaches past its text, fileTop
	// the room over its name, and factTop over its icon and over its lines,
	// which stand level with the name.
	filePad = 6
	fileTop = 3
	factTop = 5
	// sizeFolder is the text of a file's folder, and fileLine and folderLine
	// the heights of a line as a multiple of its text.
	sizeFolder = 11
	fileLine   = 1.35
	folderLine = 1.3
)

// fileColumns is how many columns of files a width holds.
func fileColumns(wide float32) int {
	return max(1, min(maxColumns, int((wide+fileApart)/(fileColumn+fileApart))))
}

// filesHeight is the height of a list of so many files in columns, with at
// most shown of them in view.
func filesHeight(files, columns, shown int) float32 {
	return fileRow * float32((min(files, shown)+columns-1)/columns)
}

// fileLineup is one line of a list of files: held files in columns, or how
// many more a command changed than it named.
type fileLineup struct {
	at      int
	files   [maxColumns]timeline.FileChange
	held    int
	columns int
	more    int
}

// lineup lays files out in lines of so many columns.
func lineup(now changes, columns int) []fileLineup {
	var out []fileLineup
	for part := range slices.Chunk(now.files, columns) {
		line := fileLineup{at: len(out), held: len(part), columns: columns}
		copy(line.files[:], part)
		out = append(out, line)
	}
	if now.sum.more > 0 {
		out = append(out, fileLineup{at: len(out), more: now.sum.more})
	}
	return out
}

// filesList builds every file the conversation changed, at most shown of them
// in view. More scroll, and fade toward an end with more.
func (a *App) filesList(columns func() int, shown int) {
	list := ui.List(func() []fileLineup { return lineup(a.changes.Get(), columns()) }, func(l fileLineup) int { return l.at }, func(l fileLineup, _ ui.ListRow) { a.fileLineup(l) }).RowHeight(fileRow)
	list.RowStyle(s.Width(s.Fill))
	list.Style(s.Margin(0, -filePad), s.NoShrink(true), s.Height(func() float32 { return filesHeight(len(a.changes.Get().files), columns(), shown) }))
	place := ui.NewScrollState()
	list.TrackScroll(place)
	fadeMore(list.Element, place, fileRow)
}

// fileLineup builds one line of a list of files.
func (a *App) fileLineup(l fileLineup) {
	ui.Row().Style(s.Height(fileRow), s.Gap(fileApart-2*filePad)).Children(func() {
		if l.more > 0 {
			a.labelOf(func() string { return fmt.Sprintf("%d more", l.more) }).Style(s.Padding(0, filePad))
			return
		}
		for _, f := range l.files[:l.held] {
			a.fileCell(f)
		}
		for range l.columns - l.held {
			ui.Spacer().Style(s.Basis(0))
		}
	})
}

// fileCell builds one changed file: the icon of what happened to it, its name
// over its folder, and its lines. A click opens it, and a right click offers
// its path and what the card's own menu does. One that is gone takes no click.
func (a *App) fileCell(f timeline.FileChange) {
	ink, hover := a.look.text, ground
	cell := ui.ButtonBase().Key("changed-" + f.Path).Label(filepath.Base(f.Path) + ", " + kindWords[changeKind(f)])
	if f.Deleted {
		ink, hover = a.look.muted, s.Of()
	} else {
		cell.OnClick(func() { a.openFile(handed{Path: f.Path}) })
	}
	cell.Style(s.Height(fileRow), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(gapLoose), s.Padding(0, filePad), s.Radius(radiusControl-cardPadX/2), s.Align(s.Start), s.Justify(s.Start), hover)
	cell.Children(func() {
		ui.Box().Style(s.Padding(factTop, 0, 0, 0), s.NoShrink(true)).Children(func() { a.kindMark(changeKind(f), iconSize) })
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(fileTop, 0, 0, 0)).Children(func() {
			ui.Text(filepath.Base(f.Path)).Style(s.FontSize(sizeUI), s.LineHeight(fileLine), s.TextColor(ink), s.SingleLine(true)).TruncateMiddle()
			ui.Text(func() string { return a.folderOf(f.Path) }).Style(s.FontSize(sizeFolder), s.LineHeight(folderLine), s.TextColor(a.look.muted), s.SingleLine(true)).TruncateMiddle()
		})
		a.fileLines(linesOf(f))
	})
	a.fileMenu(cell, f)
	a.followPointer(cell, f.Path)
}

// fileLines builds the lines added to a file and those removed from it.
func (a *App) fileLines(c changeCount) {
	ui.Row().Style(s.Padding(factTop, 0, 0, 0), s.Gap(cardMark), s.NoShrink(true)).Children(func() {
		for _, lines := range []string{c.up(), c.down()} {
			if lines != "" {
				a.figures(lines, a.look.muted)
			}
		}
	})
}

// followPointer keeps onFile while the pointer is on the cell of a file, until
// it leaves or the cell does.
func (a *App) followPointer(cell ui.Element, path string) {
	left := func() {
		if a.onFile.Peek() == path {
			a.onFile.Set("")
		}
	}
	cell.OnHover(func(in bool) {
		if in {
			a.onFile.Set(path)
			return
		}
		left()
	})
	ui.OnCleanup(left)
}

// folderOf writes the folder of a file of the open conversation: from the
// name of the conversation's own folder on, or whole outside it.
func (a *App) folderOf(path string) string {
	root, dir := a.workspaceOf(a.conv()), filepath.Dir(path)
	rest, err := filepath.Rel(root, dir)
	if err != nil || root == a.cfg.Home || !filepath.IsLocal(rest) {
		return a.short(dir)
	}
	return filepath.Join(filepath.Base(root), rest)
}

// fileMenu gives a changed file its menu: its path, Finder while the file is
// there, and then what the card's menu offers.
func (a *App) fileMenu(cell ui.Element, f timeline.FileChange) {
	c := ui.Current()
	cell.PopoverMenu(func(m *ui.Menu) {
		menuLook(m)
		m.Item("Copy path").OnClick(func() { c.WriteClipboard(f.Path) })
		if a.cfg.Reveal != nil && !f.Deleted {
			m.Item("Reveal in Finder").OnClick(func() { a.cfg.Reveal(f.Path) })
		}
		m.Separator()
		a.cardMenu(m, a.prefs.Peek().card(cardChanged))
	})
}
