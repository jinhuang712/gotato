package window

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a group's header, in points: its height, the room over it
// and over the first one, the size of the small plus and of the chevron of a
// folded group, and how faint and how wide the name of a parent folder is.
const (
	headHeight     = 26
	headTopUsual   = 10
	headTopFirst   = 4
	plusSize       = 22
	chevronSize    = 11
	nearAlphaLight = 0.7
	nearAlphaDark  = 0.9
	nearWidth      = 80
)

var (
	// iconPlus is the small plus that starts a conversation in a group's folder.
	iconPlus = icon(`<path d="M8 3.75v8.5M3.75 8h8.5"/>`)
	// nearInk distinguishes the parent when two folders share a name.
	nearInk = style.LightDark(lightColors.muted.Alpha(nearAlphaLight), darkColors.muted.Alpha(nearAlphaDark))
)

// sideHead builds the header of a group. A kind of group is made here and
// nowhere else: a group of a new kind adds its case, and its header.
func (b *sidebar) sideHead(it sideItem) {
	switch it.kind {
	case itemFolder:
		b.folderHead(it)
	case itemWorkspace:
		b.spaceHead(it)
	case itemPinned:
		foldHead(it, iconPin, func() { b.folds.change(func(p *Prefs) { p.PinnedFolded = !it.folded }) })
	default:
		foldHead(it, nil, func() { b.folds.change(func(p *Prefs) { put(&p.Days, dayRows[it.day].id, !it.folded) }) })
	}
}

// folderHead builds the header of a folder's group: a button that folds and
// unfolds the group, and over its end a plus that starts a conversation in
// the folder while the pointer or the keyboard is on the header.
func (b *sidebar) folderHead(it sideItem) {
	bar := ui.Row().Key(it.key).Group().Style(style.Height(headHeight), style.Margin(it.headTop(), 0, 0, 0), style.NoShrink(true))
	b.order.dragHead(bar, it)
	bar.Children(func() {
		head := ui.ButtonBase().Key("fold").Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(0, rowPad),
			style.Radius(radiusControl), style.TextColor(colors.muted), ground)
		if it.path != "" {
			head.Tooltip("Folder · " + b.a.short(it.path))
		}
		head.Children(func() { b.folderLine(it) })
		head.OnClick(func() { b.toggleFold(it.path) })
		b.headMenu(head, it.path)
		b.newHere(it.path)
	})
}

// Conversations is a sidebar group. The folder picker keeps its dashed folder.
var iconConversations = icon(`<path d="M10.25 4.25v-.5a1.5 1.5 0 0 0-1.5-1.5h-5a1.5 1.5 0 0 0-1.5 1.5v6.5L3.9 8.7"/><path d="M7.75 6.75h4.5a1.5 1.5 0 0 1 1.5 1.5v5.5L11.75 12h-4a1.5 1.5 0 0 1-1.5-1.5V8.25a1.5 1.5 0 0 1 1.5-1.5z"/>`)

func (p places) groupIcon(dir string) *ui.SVG {
	if dir == "" {
		return iconConversations
	}
	return p.icon(dir)
}

// The Workspace grid uses the same ink under a title as in a group header.
var workspaceInk = style.LightDark(style.Hex("#307a82"), style.Hex("#77c2ca"))

func sidePlaceMark(svg *ui.SVG, size float32) {
	name, ink := "Folder", colors.muted
	switch svg {
	case iconWorkspace:
		name, ink = "Workspace", workspaceInk
	case iconConversations:
		name = noFolder
	}
	markSlot(func() {
		ui.Icon(svg).Label(name).Style(style.Width(size), style.Height(size), style.NoShrink(true), style.TextColor(ink))
	})
}

// folderLine builds what a folder's header shows: its icon, its name, and
// the name of its parent when another folder has the same name. A folded
// group shows a chevron after them, and its foldedEnd.
func (b *sidebar) folderLine(it sideItem) {
	a := b.a
	ui.Row().Style(style.Width(style.Fill), style.Gap(headGap)).Children(func() {
		ui.DynamicOn(func() *ui.SVG { return a.spaces.places().groupIcon(it.path) }, headMark)
		headName(it.name)
		if it.near != "" {
			ui.Text(it.near).Style(style.FontSize(sizeCaption), style.TextColor(nearInk), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(nearWidth))
		}
		if !it.folded {
			return
		}
		ui.Icon(iconChevronRight).Style(style.Width(chevronSize), style.Height(chevronSize), style.NoShrink(true))
		ui.Spacer()
		yieldingEnd(it)
	})
}

// yieldingEnd builds the end of a folded header that has a plus: what goes
// on in the group, which gives its place to the plus while the header is
// under the pointer or the keyboard.
func yieldingEnd(it sideItem) {
	ui.Row().Style(style.NoShrink(true), style.Opacity(1), style.GroupHover(style.Opacity(0)), style.GroupFocusWithin(style.Opacity(0))).Children(func() {
		foldedEnd(it)
	})
}

// newHere builds the plus over the end of a header: it starts a conversation
// that works in the folder.
func (b *sidebar) newHere(dir string) {
	ui.ButtonBase().Key("here").Label("New conversation here").Tooltip("New conversation here").
		Style(style.Position(style.Absolute), style.Top((headHeight-plusSize)/2), style.Right(rowPad-padPlus), style.Width(plusSize), style.Height(plusSize),
			style.Radius(radiusControl-padPlus), style.Align(style.Center), style.Justify(style.Center), style.TextColor(colors.text2), ground,
			onItsRow).
		Children(func() { ui.Icon(iconPlus).Style(style.Width(iconSize-2), style.Height(iconSize-2)) }).
		OnClick(func() { b.a.startNewIn(dir) })
}

// padPlus is how far the plus reaches over the room at the end of a header.
const padPlus = 4

// headMenu gives a folder's header its menu: start a conversation in the
// folder, copy its path, and show it in Finder, in the order of every menu
// of a path.
func (b *sidebar) headMenu(head ui.Element, dir string) {
	a := b.a
	c := ui.Current()
	a.popups.contextMenu(head, func(m *letterMenu) {
		m.Item("New conversation here", ui.KeyN).Icon(iconCompose).OnClick(func() { a.startNewIn(dir) })
		a.opener.pathItems(m, c, dir)
		b.order.resetItem(m)
	})
}

// startNewIn opens an empty conversation with the folder dir picked, or no
// folder when dir is "".
func (a *App) startNewIn(dir string) {
	a.startNew()
	a.spaces.workIn(nil, dir)
}

// toggleFold folds the group of a folder, or unfolds it.
func (b *sidebar) toggleFold(dir string) {
	edit := foldFolder
	if slices.Contains(ui.Untrack(b.folds.shown).Folded, dir) {
		edit = unfoldFolder
	}
	b.folds.change(func(p *Prefs) { edit(p, dir) })
}

// foldHead builds the header of a group that is the window's own, Pinned or
// a day: a button that folds and unfolds it, with svg before its name when
// it has one. Folded, it shows a chevron and what goes on in the group.
func foldHead(it sideItem, svg *ui.SVG, toggle func()) {
	label := "Fold " + it.name
	if it.folded {
		label = "Unfold " + it.name
	}
	head := ui.ButtonBase().Key(it.key).Label(label).
		Style(style.Height(headHeight), style.Margin(it.headTop(), 0, 0, 0), style.Padding(0, rowPad), style.Radius(radiusControl), style.NoShrink(true),
			style.TextColor(colors.muted), ground)
	if it.folded {
		head.Tooltip(it.tally.words())
	}
	head.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(headGap)).Children(func() {
			if svg != nil {
				headMark(svg)
			}
			headName(it.name)
			if !it.folded {
				return
			}
			ui.Icon(iconChevronRight).Style(style.Width(chevronSize), style.Height(chevronSize), style.NoShrink(true))
			ui.Spacer()
			foldedEnd(it)
		})
	})
	head.OnClick(toggle)
}
