package window

import (
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// filesList builds every file the conversation changed, at most shown of them
// in view.
func (a *App) filesList(columns func() int, shown int) {
	rowList(a, func() ([]timeline.FileChange, int) {
		now := a.changes.Get()
		return now.files, now.sum.more
	}, fitted(columns, func() int { return len(a.changes.Get().files) }), shown, a.fileCell)
}

// fitted limits columns to the number of rows there are, so that a list with
// fewer rows than columns leaves no column empty: a lone row then takes the
// whole width, and the figures at its end stand in line with those of the
// card's title.
func fitted(columns, rows func() int) func() int {
	return func() int { return max(1, min(columns(), rows())) }
}

// fileCell builds one changed file: the icon of what happened to it, its name
// over its folder, and its lines. A click opens it, and a right click offers
// its path and what the card's own menu does. One that is gone takes no click.
func (a *App) fileCell(f timeline.FileChange) {
	ink, hover := a.look.text, ground
	if f.Deleted {
		ink, hover = a.look.muted, s.Of()
	}
	cell := a.rowCell("changed-"+f.Path, filepath.Base(f.Path)+", "+kindWords[changeKind(f)], hover).Tooltip(f.Path)
	if !f.Deleted {
		cell.OnClick(func() { a.openFile(handed{Path: f.Path}) })
	}
	cell.Children(func() {
		ui.Box().Style(s.Padding(factTop, 0, 0, 0), s.NoShrink(true)).Children(func() { a.kindMark(changeKind(f), iconSize) })
		a.rowText(filepath.Base(f.Path), ink, func() string { return a.folderOf(f.Path) }, s.Of())
		a.fileLines(linesOf(f))
	})
	a.fileMenu(cell, f)
	a.followRow(cell, f.Path)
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

// folderOf writes the folder of a file of the open conversation: from the
// name of the conversation's own folder on, or, in a Workspace, from the name
// of the bound folder that holds it, or whole outside them.
func (a *App) folderOf(path string) string {
	root, dir := a.workspaceOf(a.conv()), filepath.Dir(path)
	if w, ok := a.spaceByDir(root); ok {
		// A Workspace's own directory is no folder the person knows, so a file
		// is written from the bound folder that holds it.
		if folder, in := a.folderIn(w, dir); in {
			root = folder
		}
	}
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
	a.cardRowMenu(cell, cardChanged, func(m *letterMenu) {
		m.Item("Copy path", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(f.Path) })
		if a.cfg.Reveal != nil && !f.Deleted {
			m.Item("Reveal in Finder", ui.KeyF).Icon(iconFolder).OnClick(func() { a.cfg.Reveal(f.Path) })
		}
	})
}
