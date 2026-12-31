package window

import (
	"net/url"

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
func pageOpener(address string) func() {
	// [SECURITY] the address comes from the model, and any scheme but http and https would open an app or a file.
	if !webAddress(address) {
		return nil
	}
	return func() { ui.Current().OpenURL(address) }
}

// usedActOf is what an item does.
func (v *cardsView) usedActOf(it usedItem) usedAct {
	a := v.a
	c := ui.Current()
	switch {
	case it.kind.file:
		return usedAct{
			click: func() { a.viewCode(it.detail, lineRange{}) },
			menu:  func(m *letterMenu) { a.opener.pathItems(m, c, it.detail) },
		}
	case it.kind == usedSkills:
		return usedAct{menu: func(m *letterMenu) {
			m.Item("Copy name", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.title) })
		}}
	case it.kind == usedSearches:
		return usedAct{menu: func(m *letterMenu) {
			m.Item("Copy", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.title) })
		}}
	}
	open := pageOpener(it.address)
	return usedAct{click: open, menu: func(m *letterMenu) {
		if open != nil {
			m.Item("Open in browser", ui.KeyO).Icon(iconToolPage).OnClick(open)
		}
		m.Item("Copy address", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.address) })
	}}
}

// usedUnder is the line under the name of an item: the folder of a file, "Skill",
// the host of a page, or "Search".
func (v *cardsView) usedUnder(it usedItem) func() string {
	if it.kind.file {
		return func() string { return v.a.files.folderOf(it.detail) }
	}
	return func() string { return it.detail }
}

// key names an item among those the conversation used.
func (it usedItem) key() string {
	return it.kind.name + "-" + it.title + "-" + it.detail + "-" + it.address
}

// usedCell builds one item of what the conversation used in its card: the icon
// of its kind, and its name over a second line.
func (v *cardsView) usedCell(card string, it usedItem) {
	v.usedButton(card, it, func() (name ui.Element) {
		rowLead(it.kind.mark, it.kind.ink, cardMarkGap, func() { name = rowText(it.title, colors.text, v.usedUnder(it), s.Of()) })
		return name
	})
}

// usedLine builds one item of what the conversation used on a page, in one
// line: the icon of its kind, its name, and at the end what side reads, or
// nothing without it. The name gives way first, and the end takes at most half
// of the line.
func (v *cardsView) usedLine(card string, it usedItem, side func() string) {
	v.usedButton(card, it, func() ui.Element {
		iconIn(it.kind.mark, it.kind.ink, iconSize)
		name := ui.Text(it.title).Style(s.FontSize(sizeUI), s.TextColor(colors.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
		if side != nil {
			figuresOf(side, colors.muted).Style(s.MaxWidth(s.Percent(sideMost))).TruncateMiddle()
		}
		return name
	}).Style(s.Height(pageRow), s.Align(s.Center))
}

// usedButton builds the row of an item of what the conversation used, with a
// click that opens it where it can be opened. An item that opens nothing has no
// ground under the pointer. A right click offers what the item has and what the
// card's own menu does. inside builds what the row shows and returns its name.
func (v *cardsView) usedButton(card string, it usedItem, inside func() ui.Element) ui.Element {
	act := v.usedActOf(it)
	hover := s.Of()
	if act.click != nil {
		hover = ground
	}
	key := card + "-" + it.key()
	cell := rowCell(key, it.title+", "+it.kind.word(), hover)
	if act.click != nil {
		cell.OnClick(act.click)
	}
	var name ui.Element
	cell.Children(func() { name = inside() })
	switch {
	case card == cardFiles:
		cell.Tooltip(v.a.short(it.detail))
	case it.address != "":
		cell.Tooltip(it.address)
	default:
		tellWhole(cell, name, func() string { return it.title }, it.title)
	}
	v.a.room.besideOverview(cell)
	v.cardRowMenu(cell, card, act.menu)
	v.followRow(cell, key)
	return cell
}
