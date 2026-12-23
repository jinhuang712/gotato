package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a named Workspace's header, in points: the room right of its
// name, and the room before the count at its end.
const (
	spaceNamePad = 4
	spaceEndPad  = rowPad
)

// spaceHead builds the header of a named Workspace's group: one button over
// the whole header that opens the Workspace's view, as a folder's header is
// one that folds its group. It holds the Workspace's icon and name, a small
// chevron that folds and unfolds the group, and the count of a folded group;
// over its end is a plus that starts a conversation in it. The chevron shows
// while the pointer or the keyboard is on the header, and always while the
// group is folded. The header whose view shows has the ground of the open
// conversation's row.
func (b *sidebar) spaceHead(it sideItem, top float32) {
	open := b.spaceShows(it.space)
	bar := ui.Row().Key(it.key).Group().Style(style.Height(headHeight), style.Margin(top, 0, 0, 0), style.NoShrink(true), style.Radius(radiusControl), style.Align(style.Center),
		style.When(open, style.Background(b.a.look.fill2)))
	b.order.dragHead(bar, it)
	bar.Children(func() {
		b.spaceLink(it)
		b.newHere(it.path)
	})
}

// spaceShows reports whether the view of a Workspace shows.
func (b *sidebar) spaceShows(id string) func() bool {
	return func() bool { return b.a.spaces.shows() && b.a.spaces.target.Get().id == id }
}

// spaceLink builds the button over a Workspace's header, which opens its
// view, and what it holds: the icon, the name, the chevron and, in a folded
// group, the count that gives its place to the plus under the pointer.
func (b *sidebar) spaceLink(it sideItem) {
	a := b.a
	link := ui.ButtonBase().Key("open").Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(0, spaceEndPad, 0, rowPad), style.Radius(radiusControl),
		style.TextColor(a.look.muted), style.When(b.spaceShows(it.space), style.TextColor(a.look.text)), ground)
	link.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Gap(headGap), style.MinWidth(0), style.Margin(0, spaceNamePad, 0, 0)).Children(func() {
				ui.Icon(iconWorkspace).Style(style.Width(headIcon), style.Height(headIcon), style.NoShrink(true))
				a.headName(it.name).Style(style.When(b.spaceShows(it.space), style.TextColor(a.look.text)))
			})
			b.spaceChevron(it)
			ui.Spacer()
			if it.folded {
				b.yieldingEnd(it)
			}
		})
	})
	link.OnClick(func() { a.spaces.open(it.space) })
	b.spaceMenu(link, it)
}

// spaceChevron builds the button that folds the group of a Workspace or
// unfolds it.
func (b *sidebar) spaceChevron(it sideItem) {
	shown := style.Of(style.Opacity(0), style.GroupHover(style.Opacity(1)), style.GroupFocusWithin(style.Opacity(1)))
	svg, label := iconDown, "Fold"
	if it.folded {
		shown = style.Of(style.Opacity(1))
		svg, label = iconRight, "Unfold"
	}
	ui.ButtonBase().Key("fold").Label(label).Tooltip(label).
		Style(style.Width(plusSize), style.Height(plusSize), style.NoShrink(true), style.Radius(radiusControl-padPlus), style.Align(style.Center), style.Justify(style.Center),
			style.TextColor(b.a.look.muted), ground, shown).
		Children(func() { ui.Icon(svg).Style(style.Width(chevronSize), style.Height(chevronSize)) }).
		OnClick(func() { b.toggleFold(it.path) })
}

// spaceMenu gives a Workspace's header its menu: start a conversation in it,
// open its view, and open the view with the name in its field, or with the
// second step of Delete.
func (b *sidebar) spaceMenu(head ui.Element, it sideItem) {
	a := b.a
	a.popups.contextMenu(head, func(m *letterMenu) {
		m.Item("New conversation here", ui.KeyN).Icon(iconCompose).OnClick(func() { a.startNewIn(it.path) })
		m.Item("Open", ui.KeyO).Icon(menuLaunch).OnClick(func() { a.spaces.open(it.space) })
		m.Item("Rename", ui.KeyR).Icon(iconEdit).OnClick(func() {
			a.spaces.open(it.space)
			if w, ok := a.spaces.byID(it.space); ok {
				a.spaces.startRename(w)
			}
		})
		b.order.resetItem(m)
		m.Separator()
		m.Item("Delete", ui.KeyD).Danger(menuTrash).OnClick(func() {
			a.spaces.open(it.space)
			a.spaces.edit.confirm.Set(true)
		})
	})
}
