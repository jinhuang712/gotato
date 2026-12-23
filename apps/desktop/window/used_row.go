package window

import (
	"net/url"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// usedAct is what a click on an item of what the conversation used does, which
// is nothing for a skill and a search, and what its menu offers before what the
// card's own menu does.
type usedAct struct {
	click func()
	menu  func(m *letterMenu)
}

// webAddress reports whether an address is one the window opens in the browser.
func webAddress(address string) bool {
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// pageOpener returns what opens a page's address in the browser, as a link in a
// reply is opened, and nil for an address of no page.
func (*cardsView) pageOpener(address string) func() {
	// [SECURITY] the address comes from the model, and any scheme but http and https would open an app or a file.
	if !webAddress(address) {
		return nil
	}
	return func() { ui.Current().OpenURL(address) }
}

// usedActOf is what an item of the card of the given name does.
func (v *cardsView) usedActOf(card string, it usedItem) usedAct {
	a := v.a
	c := ui.Current()
	switch card {
	case cardFiles:
		return usedAct{
			click: func() { a.opener.openFile(it.detail) },
			menu:  func(m *letterMenu) { a.opener.pathItems(m, c, it.detail) },
		}
	case cardExtensions:
		return usedAct{menu: func(m *letterMenu) {
			m.Item("Copy name", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.title) })
		}}
	}
	if it.address == "" {
		return usedAct{menu: func(m *letterMenu) {
			m.Item("Copy", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.title) })
		}}
	}
	open := v.pageOpener(it.address)
	return usedAct{click: open, menu: func(m *letterMenu) {
		if open != nil {
			m.Item("Open in browser", ui.KeyO).Icon(iconToolPage).OnClick(open)
		}
		m.Item("Copy address", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.address) })
	}}
}

// usedUnder is the line under the name of an item: the folder of a file, "Skill",
// the host of a page, or "Search".
func (v *cardsView) usedUnder(card string, it usedItem) func() string {
	if card == cardFiles {
		return func() string { return v.a.files.folderOf(it.detail) }
	}
	return func() string { return it.detail }
}

// key names an item among those the conversation used.
func (it usedItem) key() string {
	return it.kind + "-" + it.title + "-" + it.detail + "-" + it.address
}

// usedCell builds one item of what the conversation used in its card: the icon
// of its kind, and its name over a second line.
func (v *cardsView) usedCell(card string, it usedItem) {
	a := v.a
	v.usedButton(card, it, func() {
		ui.Box().Style(s.Padding(factTop, 0, 0, 0), s.NoShrink(true)).Children(func() { a.mark(usedMarks[it.kind], a.look.text2, iconSize) })
		a.rowText(it.title, a.look.text, v.usedUnder(card, it), s.Of())
	})
}

// usedLine builds one item of what the conversation used on a page, in one
// line: the icon of its kind, its name, and at the end what side reads, or
// nothing without it. The name gives way first, and the end takes at most half
// of the line.
func (v *cardsView) usedLine(card string, it usedItem, side func() string) {
	a := v.a
	v.usedButton(card, it, func() {
		a.mark(usedMarks[it.kind], a.look.text2, iconSize)
		ui.Text(it.title).Style(s.FontSize(sizeUI), s.TextColor(a.look.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
		if side != nil {
			a.figuresOf(side, a.look.muted).Style(s.MaxWidth(s.Percent(sideMost))).TruncateMiddle()
		}
	}).Style(s.Height(pageRow), s.Align(s.Center))
}

// usedButton builds the row of an item of what the conversation used, with a
// click that opens it where it can be opened. An item that opens nothing has no
// ground under the pointer. A right click offers what the item has and what the
// card's own menu does.
func (v *cardsView) usedButton(card string, it usedItem, inside func()) ui.Element {
	a := v.a
	act := v.usedActOf(card, it)
	hover := s.Of()
	if act.click != nil {
		hover = ground
	}
	key := card + "-" + it.key()
	cell := a.rowCell(key, it.title+", "+strings.ToLower(it.kind), hover)
	switch {
	case card == cardFiles:
		cell.Tooltip(it.detail)
	case it.address != "":
		cell.Tooltip(it.address)
	default:
		cell.Tooltip(it.title)
	}
	if act.click != nil {
		cell.OnClick(act.click)
	}
	cell.Children(inside)
	v.cardRowMenu(cell, card, act.menu)
	v.followRow(cell, key)
	return cell
}
