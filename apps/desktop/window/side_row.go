package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// noteMargin is the room over the line of what the filter hides, in points.
const noteMargin = 6

// sideRow builds one line of the list: a conversation, or what stands
// between them.
func (b *sidebar) sideRow(it sideItem, tick *ui.Signal[int]) {
	switch it.kind {
	case itemFolder, itemWorkspace, itemDay, itemPinned:
		b.sideHead(it)
	case itemMore:
		b.moreRow(it)
	default:
		b.conversationRow(it, tick)
	}
}

// conversationRow builds the card of one conversation. While the person renames
// it, its title is a field.
func (b *sidebar) conversationRow(it sideItem, tick *ui.Signal[int]) {
	c := b.sideCardOf(it, tick)
	b.sideGround(c, func() {
		ui.Show(func() bool { return b.a.rename.on(renameTarget{id: c.id}) }, func() { b.sideField(c) }, func() { b.sideButton(c) })
	})
}

// rowMenu gives a conversation's card its menu: Rename, Pin or Unpin, Copy
// the Session ID, and while no Run goes, Fork and Delete.
func (b *sidebar) rowMenu(row ui.Element, id string) {
	a := b.a
	c := ui.Current()
	a.popups.contextMenu(row, func(m *letterMenu) {
		running := a.convs.menuRunning(id)
		m.Item("Rename", ui.KeyR).Icon(iconEdit).OnClick(func() { a.rename.start(renameTarget{id: id}) })
		if a.isPinned(id) {
			m.Item("Unpin", ui.KeyU).Icon(iconPin).OnClick(func() { a.unpin(id) })
		} else {
			m.Item("Pin", ui.KeyP).Icon(iconPin).OnClick(func() { a.pin(id) })
		}
		m.Item("Fork", ui.KeyF).Icon(iconFork).DisabledWhen(running).OnClick(func() { a.forkWhole(id) })
		m.Item("Copy Session ID", ui.KeyI).OnClick(func() { c.WriteClipboard(id) })
		m.Separator()
		m.Item("Delete", ui.KeyD).Danger(iconTrash).DisabledWhen(running).OnClick(func() { a.remove(id) })
	})
}

// moreRow builds the last line of a filtered list: how many conversations
// the filter hides, and that a click shows them again.
func (b *sidebar) moreRow(it sideItem) {
	ui.ButtonBase().Key(it.key).
		Style(style.Height(rowHeight), style.Margin(noteMargin, 0, 0, 0), style.Padding(0, rowPad, 0, rowPad), style.Radius(radiusControl),
			style.FontSize(sizeUI), style.TextColor(colors.muted), ground).
		Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(gapTight/2)).Children(func() {
				ui.Text(grouped(it.count) + " not shown").Style(style.SingleLine(true))
				ui.Text("·")
				ui.Text("Show all").Style(style.SingleLine(true), style.TextColor(colors.text2))
			})
		}).
		OnClick(b.clearFilter)
}
