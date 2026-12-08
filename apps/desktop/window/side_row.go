package window

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the rows of conversations, in points. A row that names its
// folder under its title takes rowTall, and one under the header of its
// folder is moved in by rowIndent, which lines its title up with the name in
// the header.
const (
	rowTall    = 44
	headIcon   = 14
	headGap    = 7
	rowIndent  = headIcon + headGap
	rowSubGap  = 1
	noteMargin = 6
)

// rowHeightOf is how high the row of a conversation is. It is the one place
// that says so, from the conversation and from how the list groups it.
func rowHeightOf(it sideItem) float32 {
	if it.sub != "" {
		return rowTall
	}
	return rowHeight
}

// rowInset is the room left of a row's title, over rowPad.
func rowInset(it sideItem) float32 {
	if it.nested {
		return rowIndent
	}
	return 0
}

// sideRow builds one line of the list: a conversation, or what stands
// between them.
func (a *App) sideRow(it sideItem, tick *ui.Signal[int]) {
	switch it.kind {
	case itemFolder, itemWorkspace, itemDay:
		a.sideHead(it)
	case itemMore:
		a.moreRow(it)
	default:
		a.conversationRow(it, tick)
	}
}

// conversationRow builds one conversation: its title, and its age or the
// mark of a Run in flight. While the person renames it, its title is a
// field. A row is made anew as its Session changes in the list.
func (a *App) conversationRow(it sideItem, tick *ui.Signal[int]) {
	s := it.row
	pad := style.Padding(0, rowPad, 0, rowPad+rowInset(it))
	ui.Show(func() bool { return a.renaming(s.ID, false) }, func() {
		field := ui.Row().Key(s.ID).Style(style.Height(rowHeight), style.Margin((rowHeightOf(it)-rowHeight)/2, 0), pad)
		a.floating(field, radiusControl).Children(func() { a.renameField().Style(style.Grow(1)) })
	}, func() {
		row := ui.ButtonBase().Key(s.ID).Style(style.Height(rowHeightOf(it)), pad, style.Radius(radiusControl), style.FontSize(sizeUI),
			style.Dynamic(func() style.Attr {
				if a.selected.Get() == s.ID {
					return rowOpen
				}
				return rowShut
			}))
		row.Children(func() { a.rowContent(it, tick) })
		a.rowMenu(row, s)
		row.OnClick(func() { a.open(s.ID) })
	})
}

// rowContent builds what a conversation's row shows: its title with its age
// or the mark of a Run in flight, and under them the name of its folder when
// the row takes two lines. It is the one place that says what a row shows.
func (a *App) rowContent(it sideItem, tick *ui.Signal[int]) {
	if it.sub == "" {
		a.titleLine(it.row, tick)
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(rowSubGap)).Children(func() {
		a.titleLine(it.row, tick)
		ui.Text(it.sub).Style(style.FontSize(sizeFolder), style.TextColor(a.look.muted), style.SingleLine(true))
	})
}

// titleLine builds a conversation's title, and at its end its age, which
// follows tick, or the mark of a Run in flight.
func (a *App) titleLine(s contract.SessionInfo, tick *ui.Signal[int]) {
	ui.Row().Style(style.Width(style.Fill), style.Gap(gapLoose)).Children(func() {
		ui.Text(titleOf(s)).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		if s.Running {
			a.liveDot()
			return
		}
		ui.Text(func() string {
			tick.Get()
			return age(a.cfg.Now().Sub(s.UpdatedAt))
		}).Style(style.FontSize(sizeCaption), style.TextColor(a.look.muted))
	})
}

// rowMenu gives a conversation's row its menu: Rename, Copy the Session
// ID, and Delete while no Run goes.
func (a *App) rowMenu(row ui.Element, s contract.SessionInfo) {
	c := ui.Current()
	a.contextMenu(row, func(m *letterMenu) {
		m.Item("Rename", ui.KeyR).OnClick(func() { a.startRename(s.ID, false) })
		m.Item("Copy the Session ID", ui.KeyC).OnClick(func() { c.WriteClipboard(s.ID) })
		m.Separator()
		m.Item("Delete the conversation", ui.KeyD).Disabled(s.Running).OnClick(func() { a.remove(s.ID) })
	})
}

// moreRow builds the last line of a filtered list: how many conversations
// the filter hides, which a click shows again.
func (a *App) moreRow(it sideItem) {
	ui.ButtonBase().Key(it.key).
		Style(style.Height(rowHeight), style.Margin(noteMargin, 0, 0, 0), style.Padding(0, rowPad, 0, rowPad), style.Radius(radiusControl),
			style.FontSize(sizeUI), style.TextColor(a.look.muted), ground).
		Children(func() {
			ui.Row().Style(style.Width(style.Fill)).Children(func() { ui.Text(fmt.Sprintf("%d not shown", it.count)).Style(style.SingleLine(true)) })
		}).
		OnClick(func() { a.chooseView(viewShow, showAll) })
}
