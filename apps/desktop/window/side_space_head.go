package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// spaceHead gives a Workspace separate buttons to fold it, open its view
// and start a conversation. Their keyboard order follows the visible row.
func (b *sidebar) spaceHead(it sideItem) {
	open := b.spaceShows(it.space)
	bar := ui.Row().Key(it.key).Group().Style(style.Height(headHeight), style.Margin(it.headTop(), 0, 0, 0), style.NoShrink(true), style.Radius(radiusControl), style.Align(style.Center),
		style.When(open, style.Background(colors.fill2)))
	b.order.dragHead(bar, it)
	bar.Children(func() {
		b.spaceChevron(it)
		b.spaceLink(it)
		b.newHere(it.path)
	})
}

// spaceShows reports whether the view of a Workspace shows.
func (b *sidebar) spaceShows(id string) func() bool {
	return func() bool { p := b.a.panes.now.Get().space; return p != nil && p.id == id }
}

// spaceLink opens the Workspace from its mark or name. Folded counts give
// way to the plus on hover or keyboard focus.
func (b *sidebar) spaceLink(it sideItem) {
	a, open := b.a, b.spaceShows(it.space)
	link := ui.ButtonBase().Key("open").Style(headLook, style.Padding(0, rowPad, 0, 0), style.Grow(1), style.MinWidth(0), style.Height(style.Fill))
	link.Tooltip("Open workspace · " + it.name)
	link.Children(func() {
		sideHeadLine(nil, func() {
			sidePlaceMark(a.spaces.marks.forID(it.space), headIcon)
			groupName(it.name).Style(style.When(open, style.TextColor(colors.text)))
		}, func() { yieldingEnd(it) })
	})
	link.OnClick(func() { a.spaces.open(it.space) })
	b.spaceMenu(link, it)
}

// spaceChevron owns the full leading column, including the padding.
func (b *sidebar) spaceChevron(it sideItem) {
	label := it.foldLabel()
	chevron := ui.ButtonBase().Key("fold").Label(label).Tooltip(label).Expanded(!it.folded).
		Style(foldColumn, style.Width(plusSize+foldPad), style.Height(style.Fill), style.Padding(0, 0, 0, foldPad), style.Radius(radiusControl-padPlus), ground)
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
