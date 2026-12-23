package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a group's header, in points: its height, the room over it
// and over the first one, the size of the small plus and of the chevron of a
// folded group, and how faint and how wide the name of a parent folder is.
const (
	headHeight   = 26
	headTop      = 10
	headTopFirst = 4
	plusSize     = 22
	chevronSize  = 11
	nearAlpha    = 0.7
	nearWidth    = 80
)

// iconPlus is the small plus that starts a conversation in a group's folder.
var iconPlus = icon(`<path d="M8 3.75v8.5M3.75 8h8.5"/>`)

// sideHead builds the header of a group. A kind of group is made here and
// nowhere else: a group of a new kind adds its case, and its header.
func (b *sidebar) sideHead(it sideItem) {
	top := float32(headTop)
	if it.first {
		top = headTopFirst
	}
	switch it.kind {
	case itemFolder:
		b.folderHead(it, top)
	case itemWorkspace:
		b.spaceHead(it, top)
	case itemPinned:
		b.foldHead(it, top, iconPin, b.a.togglePinned)
	default:
		b.foldHead(it, top, nil, func() { b.toggleDay(it.day) })
	}
}

// folderHead builds the header of a folder's group: a button that folds and
// unfolds the group, and over its end a plus that starts a conversation in
// the folder while the pointer or the keyboard is on the header.
func (b *sidebar) folderHead(it sideItem, top float32) {
	bar := ui.Row().Key(it.key).Group().Style(style.Height(headHeight), style.Margin(top, 0, 0, 0), style.NoShrink(true))
	b.order.dragHead(bar, it)
	bar.Children(func() {
		head := ui.ButtonBase().Key("fold").Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(0, rowPad),
			style.Radius(radiusControl), style.TextColor(b.a.look.muted), ground)
		if it.path != "" {
			head.Tooltip(b.a.short(it.path))
		}
		head.Children(func() { b.folderLine(it) })
		head.OnClick(func() { b.toggleFold(it.path) })
		b.headMenu(head, it.path)
		b.newHere(it.path)
	})
}

// folderLine builds what a folder's header shows: its icon, its name, and
// the name of its parent when another folder has the same name. A folded
// group shows a chevron after them, and its foldedEnd.
func (b *sidebar) folderLine(it sideItem) {
	a := b.a
	ui.Row().Style(style.Width(style.Fill), style.Gap(headGap)).Children(func() {
		ui.Icon(a.spaces.placeIcon(it.path)).Style(style.Width(headIcon), style.Height(headIcon), style.NoShrink(true))
		a.headName(it.name)
		if it.near != "" {
			ui.Text(it.near).Style(style.FontSize(sizeCaption), style.TextColor(a.look.muted.Alpha(nearAlpha)), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(nearWidth))
		}
		if !it.folded {
			return
		}
		ui.Icon(iconRight).Style(style.Width(chevronSize), style.Height(chevronSize), style.NoShrink(true))
		ui.Spacer()
		b.yieldingEnd(it)
	})
}

// yieldingEnd builds the end of a folded header that has a plus: what goes
// on in the group, which gives its place to the plus while the header is
// under the pointer or the keyboard.
func (b *sidebar) yieldingEnd(it sideItem) {
	ui.Row().Style(style.NoShrink(true), style.Opacity(1), style.GroupHover(style.Opacity(0)), style.GroupFocusWithin(style.Opacity(0))).Children(func() {
		b.foldedEnd(it)
	})
}

// newHere builds the plus over the end of a header: it starts a conversation
// that works in the folder.
func (b *sidebar) newHere(dir string) {
	ui.ButtonBase().Key("here").Label("New conversation here").Tooltip("New conversation here").
		Style(style.Position(style.Absolute), style.Top((headHeight-plusSize)/2), style.Right(rowPad-padPlus), style.Width(plusSize), style.Height(plusSize),
			style.Radius(radiusControl-padPlus), style.Align(style.Center), style.Justify(style.Center), style.TextColor(b.a.look.text2), ground,
			style.Opacity(0), style.GroupHover(style.Opacity(1)), style.GroupFocusWithin(style.Opacity(1))).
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
		m.Item("Copy path", ui.KeyC).Disabled(dir == "").OnClick(func() { c.WriteClipboard(dir) })
		if a.cfg.Reveal != nil {
			m.Reveal(func() { a.cfg.Reveal(dir) }).Disabled(dir == "")
		}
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
	p := b.a.prefs.Peek()
	p.Folded = toggled(p.Folded, dir)
	b.a.prefs.keep(p)
}
