package window

import (
	"fmt"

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
			m.Item("Unpin", ui.KeyU).Icon(iconPin).OnClick(func() { a.setPin(id, false) })
		} else {
			m.Item("Pin", ui.KeyP).Icon(iconPin).OnClick(func() { a.setPin(id, true) })
		}
		m.Item("Fork", ui.KeyF).Icon(iconFork).DisabledWhen(running).OnClick(func() { a.forkWhole(id) })
		m.Item("Copy Session ID", ui.KeyI).OnClick(func() { c.WriteClipboard(id) })
		m.Separator()
		m.Item("Delete", ui.KeyD).Danger(menuTrash).DisabledWhen(running).OnClick(func() { a.remove(id) })
	})
}

// moreRow builds the last line of a filtered list: how many conversations
// the filter hides, which a click shows again.
func (b *sidebar) moreRow(it sideItem) {
	ui.ButtonBase().Key(it.key).
		Style(style.Height(rowHeight), style.Margin(noteMargin, 0, 0, 0), style.Padding(0, rowPad, 0, rowPad), style.Radius(radiusControl),
			style.FontSize(sizeUI), style.TextColor(b.a.look.muted), ground).
		Children(func() {
			ui.Row().Style(style.Width(style.Fill)).Children(func() { ui.Text(fmt.Sprintf("%d not shown", it.count)).Style(style.SingleLine(true)) })
		}).
		OnClick(func() { b.chooseView(viewShow, showAll) })
}
