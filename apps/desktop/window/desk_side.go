package window

import (
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of the files beside the open one, in points.
const (
	// fileLineTall is the height of a row, sideHeadOver the room over the heading of a
	// group and treeIndent how far a folder moves what it holds.
	fileLineTall = 26
	sideHeadOver = 12
	treeIndent   = 13
	// sideDot is the size of the dot of a file with comments.
	sideDot = 6
)

// deskItemKind is what a row of the files is.
type deskItemKind uint8

const (
	// listHead names a group, listChange is a file that changed and listMore how many
	// more did than are named.
	// The path of a group is that of the folder it is.
	listHead deskItemKind = iota
	listChange
	listMore
	// listRead is a file that was only read.
	listRead
	// listTree is a row of the tree of folders.
	listTree
)

// deskItem is a row of the files beside the open one.
type deskItem struct {
	kind   deskItemKind
	name   string
	path   string
	count  changeCount
	change timeline.FileChange
	tree   treeRow
	first  bool
	// folder is the folder of a file that has the name of another one.
	folder string
}

type itemKey struct {
	kind       deskItemKind
	name, path string
}

func (it deskItem) key() itemKey { return itemKey{it.kind, it.name, it.path} }

// items are the rows: the files that changed, those only read, and the tree.
func (d *fileDesk) items() []deskItem {
	known := d.a.files.changes.Get()
	folder := d.twinFolders(known)
	var changed, read, tree []deskItem
	for _, f := range known.files {
		changed = append(changed, deskItem{kind: listChange, path: f.Path, change: f, folder: folder(f.Path)})
	}
	if known.sum.more > 0 {
		changed = append(changed, deskItem{kind: listMore, name: grouped(known.sum.more) + " more"})
	}
	for _, it := range known.reads {
		read = append(read, deskItem{kind: listRead, path: it.detail, folder: folder(it.detail)})
	}
	for _, r := range d.tree.rows(known.files) {
		tree = append(tree, deskItem{kind: listTree, name: r.words, path: r.path, tree: r})
	}
	all := known.sum.total()
	all.files = known.sum.changed()
	out := underHead(nil, "Changed", all, changed)
	out = underHead(out, "Read", changeCount{files: len(read)}, read)
	out = underHead(out, "Folder", changeCount{}, tree)
	if root := d.tree.only(); root != "" && len(tree) > 0 {
		head := &out[len(out)-len(tree)-1]
		head.name, head.path = filepath.Base(root), root
	}
	return out
}

// underHead adds a group of rows under its heading, and nothing for an empty group.
func underHead(out []deskItem, name string, count changeCount, rows []deskItem) []deskItem {
	if len(rows) == 0 {
		return out
	}
	return append(append(out, deskItem{kind: listHead, name: name, count: count, first: len(out) == 0}), rows...)
}

// twinFolders returns what a file shows of its folder: nothing, unless another file
// of the conversation has the same name.
func (d *fileDesk) twinFolders(known changes) func(path string) string {
	named := map[string]int{}
	for _, f := range known.files {
		named[filepath.Base(f.Path)]++
	}
	for _, it := range known.reads {
		named[filepath.Base(it.detail)]++
	}
	return func(path string) string {
		if named[filepath.Base(path)] < 2 {
			return ""
		}
		return d.a.files.folderOf(path)
	}
}

// side builds the files beside the open one.
func (d *fileDesk) side() {
	list := ui.List(d.items, deskItem.key, func(it deskItem, _ ui.ListRow) { d.item(it) }).EstimatedRowHeight(fileLineTall)
	list.RowStyle(s.Width(s.Fill)).Label("Files").Style(s.Grow(1), s.MinHeight(0), s.Padding(gapTight, gapLoose, gapLoose, gapLoose+gapTight))
	place := ui.NewScrollState()
	list.TrackScroll(place)
	fadeMore(list.Element, place, fileLineTall)
}

// item builds one row of the files.
func (d *fileDesk) item(it deskItem) {
	switch it.kind {
	case listHead:
		d.groupHead(it)
	case listMore:
		ui.Row().Style(s.Height(fileLineTall), s.Padding(0, listPad)).Children(func() { label(it.name) })
	case listChange:
		sign := changeSigns[changeKindOf(it.change)]
		row := d.fileRow("changed-", it.path, sign.word(), func() {
			iconIn(sign.mark, sign.ink, iconSize)
			d.fileName(it.path, it.folder, changeKindOf(it.change))
			d.dot(it.path)
			lines := linesOf(it.change)
			for _, text := range []string{lines.up(), lines.down()} {
				if text != "" {
					figures(text, colors.muted)
				}
			}
		})
		d.a.files.fileMenu(row, it.change)
	case listRead:
		row := d.fileRow("read-", it.path, changeSigns[kindOnlyRead].word(), func() {
			iconIn(iconEye, colors.muted, iconSize)
			d.fileName(it.path, it.folder, kindOnlyRead)
			d.dot(it.path)
		})
		d.a.opener.pathMenu(row, it.path)
	case listTree:
		d.treeLine(it.tree)
	}
}

// groupHead names a group, with how many files it has and the lines they changed.
func (d *fileDesk) groupHead(it deskItem) {
	over := float32(sideHeadOver)
	if it.first {
		over = 0
	}
	row := ui.Row().Style(s.Height(fileLineTall), s.Margin(over, 0, 0, 0), s.Padding(0, listPad), s.Gap(gapTight))
	if it.path != "" {
		row.Tooltip(d.a.short(it.path))
		d.a.opener.pathMenu(row, it.path)
	}
	row.Children(func() {
		ui.Text(it.name).Style(s.FontSize(sizeCaption), s.FontWeight(weightBold), s.SingleLine(true), s.MinWidth(0)).TruncateMiddle()
		if it.count.files > 0 {
			figures(grouped(it.count.files), colors.muted)
		}
		changeTotals(it.count)
	})
}

// fileRow builds the row of a file, which a click opens.
func (d *fileDesk) fileRow(key, path, word string, inside func()) ui.Element {
	row := ui.ButtonBase().Key(key+path).Label(filepath.Base(path)+", "+word).Tooltip(d.a.short(path)).
		Style(s.Height(fileLineTall), s.Width(s.Fill), s.Padding(0, listPad), s.Gap(gapTight), s.Radius(radiusControl-cardPadX/2), s.Justify(s.Start), ground,
			s.When(func() bool { return d.path.Get() == path }, s.Background(colors.fill2))).
		OnClick(func() { d.pick(path) })
	row.Children(inside)
	return row
}

// fileName builds the name of a file, struck out when it was deleted, and after it its
// folder, if any, which gives way first.
func (d *fileDesk) fileName(path, folder string, kind changeKind) {
	ink, gone := colors.text, kind == kindDeleted
	if gone {
		ink = colors.muted
	}
	ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(gapTight)).Children(func() {
		ui.Text(filepath.Base(path)).Style(s.FontSize(sizeUI), s.TextColor(ink), s.SingleLine(true), s.MinWidth(0), s.When(gone, s.Strikethrough(true))).TruncateMiddle()
		if folder != "" {
			label(folder).Style(s.FontSize(sizeUnder), s.MinWidth(0), s.Shrink(folderYields)).TruncateMiddle()
		}
	})
}

// dot marks a file with comments.
func (d *fileDesk) dot(path string) {
	ui.Show(func() bool {
		for _, n := range d.a.draft.comments() {
			if n.spot.path == path {
				return true
			}
		}
		return false
	}, func() {
		ui.Box().Label("Has comments").Style(s.Width(sideDot), s.Height(sideDot), s.Radius(sideDot/2), s.NoShrink(true), s.Background(colors.warn))
	})
}

// treeLine builds one row of the tree: a folder, which a click opens or closes, a file,
// or words about a folder.
func (d *fileDesk) treeLine(r treeRow) {
	indent := s.Padding(0, listPad, 0, listPad+float32(r.depth)*treeIndent)
	switch {
	case r.words != "":
		ui.Row().Style(s.Height(fileLineTall), indent).Children(func() { label(r.words).Style(s.Margin(0, 0, 0, iconSmall+gapTight)) })
	case r.folder:
		row := ui.ButtonBase().Key("folder-"+r.path).Label(r.name).Expanded(func() bool { return r.open }).
			Style(s.Height(fileLineTall), s.Width(s.Fill), indent, s.Gap(gapTight), s.Radius(radiusControl-cardPadX/2), s.Justify(s.Start), ground).
			OnClick(func() { d.tree.toggle(r.path) })
		row.Children(func() {
			mark := iconChevronRight
			if r.open {
				mark = iconChevronDown
			}
			iconIn(mark, colors.muted, iconSmall)
			iconIn(iconFolder, colors.text2, iconSize)
			ui.Text(r.name).Style(s.FontSize(sizeUI), s.SingleLine(true), s.MinWidth(0), s.Grow(1)).TruncateMiddle()
		})
		d.a.opener.pathMenu(row, r.path)
	default:
		file, kind := handed{Path: r.path}, kindOnlyRead
		if r.gone {
			kind = kindDeleted
		}
		row := d.fileRow("file-", r.path, "file", func() {
			ui.Box().Style(s.Width(iconSmall), s.NoShrink(true))
			iconIn(referenceIcon(file), colors.text2, iconSize)
			d.fileName(r.path, "", kind)
			d.dot(r.path)
			d.changeMark(r.path)
		})
		row.Style(indent)
		d.a.opener.pathMenu(row, r.path)
	}
}

// changeMark builds the sign of a file of the tree that the conversation changed.
func (d *fileDesk) changeMark(path string) {
	ui.DynamicOn(func() timeline.FileChange { f, _ := d.change(path); return f }, func(f timeline.FileChange) {
		if f.Path != "" {
			sign := changeSigns[changeKindOf(f)]
			iconIn(sign.mark, sign.ink, iconSmall+1)
		}
	})
}
