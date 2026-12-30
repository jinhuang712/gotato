package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// spaceHead builds the header of a named Workspace's group: one button over
// the whole header that opens the Workspace's view, as a folder's header is
// one that folds its group. It holds the Workspace's icon and name, and the
// count of a folded group. Over its start is a small chevron that folds and
// unfolds the group, and over its end a plus that starts a conversation in it.
// The header whose view shows has the ground of the open conversation's row.
func (b *sidebar) spaceHead(it sideItem) {
	open := b.spaceShows(it.space)
	bar := ui.Row().Key(it.key).Group().Style(style.Height(headHeight), style.Margin(it.headTop(), 0, 0, 0), style.NoShrink(true), style.Radius(radiusControl), style.Align(style.Center),
		style.When(open, style.Background(colors.fill2)))
	b.order.dragHead(bar, it)
	bar.Children(func() {
		b.spaceLink(it)
		b.spaceChevron(it)
		b.newHere(it.path)
	})
}

// spaceShows reports whether the view of a Workspace shows.
func (b *sidebar) spaceShows(id string) func() bool {
	return func() bool { p := b.a.panes.now.Get().space; return p != nil && p.id == id }
}

// spaceLink builds the button over a Workspace's header, which opens its
// view, and what it holds: the room of the chevron over it, the icon, the name
// and, in a folded group, the count that gives its place to the plus under the
// pointer.
func (b *sidebar) spaceLink(it sideItem) {
	a, open := b.a, b.spaceShows(it.space)
	link := ui.ButtonBase().Key("open").Style(headLook, style.Grow(1), style.MinWidth(0), style.Height(style.Fill))
	link.Tooltip("Open workspace · " + it.name)
	link.Children(func() {
		sideHeadLine(func() {}, func() {
			sidePlaceMark(a.spaces.marks.forID(it.space), headIcon)
			groupName(it.name).Style(style.When(open, style.TextColor(colors.text)))
		}, func() { yieldingEnd(it) })
	})
	link.OnClick(func() { a.spaces.open(it.space) })
	b.spaceMenu(link, it)
}

// spaceChevron builds the button that folds the group of a Workspace or
// unfolds it, over the start of the button that opens the Workspace. It stands
// beside that one and not in it, since a screen reader finds no button inside another.
func (b *sidebar) spaceChevron(it sideItem) {
	label := it.foldLabel()
	chevron := ui.ButtonBase().Key("fold").Label(label).Tooltip(label).Expanded(!it.folded).
		Style(foldColumn, style.Position(style.Absolute), style.Top((headHeight-plusSize)/2), style.Left(foldPad), style.Radius(radiusControl-padPlus), ground)
	chevron.Children(it.headChevron)
	chevron.OnClick(func() { b.toggleFold(it.path) })
	b.spaceMenu(chevron, it)
}

// spaceMenu gives a part of a Workspace's header its menu: start a conversation
// in it, open its view, and open the view with the name in its field, or with
// the second step of Delete.
func (b *sidebar) spaceMenu(head ui.Element, it sideItem) {
	a := b.a
	a.popups.contextMenu(head, func(m *letterMenu) {
		m.Item("New conversation here", ui.KeyN).Icon(iconCompose).OnClick(func() { a.startNewIn(it.path) })
		m.Item("Open", ui.KeyO).Icon(iconLaunch).OnClick(func() { a.spaces.open(it.space) })
		m.Item("Rename", ui.KeyR).Icon(iconEdit).OnClick(func() {
			if w, ok := a.spaces.byID(it.space); ok {
				a.spaces.open(it.space).startRename(w)
			}
		})
		b.order.resetItem(m)
		m.Separator()
		m.Item("Delete", ui.KeyD).Danger(iconTrash).OnClick(func() {
			a.spaces.open(it.space).askDelete()
		})
	})
}
