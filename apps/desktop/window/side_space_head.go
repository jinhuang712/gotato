package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// spaceHead gives a Workspace separate buttons to fold it, open its view
// and start a conversation. Their keyboard order follows the visible row.
func (b *sidebar) spaceHead(it sideItem) {
	open := b.spaceShows(it.space)
	bar := ui.Row().Key(it.key).Group().Style(style.Height(headHeight), style.Margin(headTop, 0, 0, 0), style.NoShrink(true), style.Radius(radiusControl), style.Align(style.Center),
		style.When(open, style.Background(colors.fill2)))
	b.order.dragHead(bar, it)
	bar.Children(func() {
		b.spaceFold(it)
		b.spaceLink(it)
		b.newHere(it.path)
	})
}

// spaceShows reports whether the view of a Workspace shows.
func (b *sidebar) spaceShows(id string) func() bool {
	return func() bool { p := b.a.panes.now.Get().space; return p != nil && p.id == id }
}

// spaceLink opens the Workspace from its name. Folded counts give
// way to the plus on hover or keyboard focus.
func (b *sidebar) spaceLink(it sideItem) {
	a, open := b.a, b.spaceShows(it.space)
	link := ui.ButtonBase().Key("open").Label("Workspace "+it.name).Style(headLook, style.Padding(0, rowPad, 0, 0), style.Grow(1), style.MinWidth(0), style.Height(style.Fill))
	besideSidebar(link.Tooltip("Open workspace"))
	link.Children(func() {
		sideHeadLine(func() {
			groupName(it.name).Style(style.When(open, style.TextColor(colors.text)))
		}, func() { yieldingEnd(it) })
	})
	link.OnClick(func() { a.spaces.open(it.space) })
	b.spaceMenu(link, it)
}

// spaceFold folds the Workspace from the column of its mark, up to its name.
func (b *sidebar) spaceFold(it sideItem) {
	label := it.foldLabel()
	fold := besideSidebar(ui.ButtonBase().Key("fold").Label(label).Tooltip(label)).Expanded(!it.folded).
		Style(style.Padding(0, headGap, 0, rowPad), style.Height(style.Fill), style.NoShrink(true), style.Align(style.Center), style.Radius(radiusControl), ground)
	fold.Children(func() {
		it.foldMark(fold, func() { sidePlaceMark(b.a.spaces.marks.forID(it.space), headIcon) })
	})
	fold.OnClick(func() { b.toggleFold(it.path) })
	b.spaceMenu(fold, it)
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
