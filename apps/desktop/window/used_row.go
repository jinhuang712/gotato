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

// openPage opens a page's address in the browser, as a link in a reply is
// opened.
func (a *App) openPage(address string) {
	// [SECURITY] the address comes from the model, and any scheme but http and https would open an app or a file.
	if webAddress(address) {
		ui.Current().OpenURL(address)
	}
}

// usedActOf is what an item of the card of the given name does.
func (a *App) usedActOf(card string, it usedItem) usedAct {
	c := ui.Current()
	switch card {
	case cardFiles:
		return usedAct{
			click: func() { a.openFile(handed{Path: it.Detail}) },
			menu: func(m *letterMenu) {
				m.Item("Copy path", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.Detail) })
				if a.cfg.Reveal != nil {
					m.Item("Reveal in Finder", ui.KeyF).Icon(iconFolder).OnClick(func() { a.cfg.Reveal(it.Detail) })
				}
			},
		}
	case cardExtensions:
		return usedAct{menu: func(m *letterMenu) {
			m.Item("Copy name", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.Title) })
		}}
	}
	if it.Address == "" {
		return usedAct{menu: func(m *letterMenu) {
			m.Item("Copy", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.Title) })
		}}
	}
	act := usedAct{menu: func(m *letterMenu) {
		if webAddress(it.Address) {
			m.Item("Open in browser", ui.KeyO).Icon(iconToolPage).OnClick(func() { a.openPage(it.Address) })
		}
		m.Item("Copy address", ui.KeyC).Icon(iconCopy).OnClick(func() { c.WriteClipboard(it.Address) })
	}}
	if webAddress(it.Address) {
		act.click = func() { a.openPage(it.Address) }
	}
	return act
}

// usedUnder is the line under the name of an item: the folder of a file, "Skill",
// the host of a page, or "Search".
func (a *App) usedUnder(card string, it usedItem) func() string {
	switch card {
	case cardFiles:
		return func() string { return a.folderOf(it.Detail) }
	case cardExtensions:
		return func() string { return "Skill" }
	}
	return func() string { return it.Detail }
}

// usedCell builds one item of what the conversation used: the icon of its kind,
// its name over a second line, and a click that opens it where it can be opened.
// An item that opens nothing has no ground under the pointer. A right click
// offers what the item has and what the card's own menu does.
func (a *App) usedCell(card string, it usedItem) {
	act := a.usedActOf(card, it)
	hover := s.Of()
	if act.click != nil {
		hover = ground
	}
	key := card + "-" + it.Kind + "-" + it.Title + "-" + it.Detail + "-" + it.Address
	cell := a.rowCell(key, it.Title+", "+strings.ToLower(it.Kind), hover)
	switch {
	case card == cardFiles:
		cell.Tooltip(it.Detail)
	case it.Address != "":
		cell.Tooltip(it.Address)
	default:
		cell.Tooltip(it.Title)
	}
	if act.click != nil {
		cell.OnClick(act.click)
	}
	cell.Children(func() {
		ui.Box().Style(s.Padding(factTop, 0, 0, 0), s.NoShrink(true)).Children(func() { a.mark(usedMarks[it.Kind], a.look.text2, iconSize) })
		a.rowText(it.Title, a.look.text, a.usedUnder(card, it), s.Of())
	})
	a.cardRowMenu(cell, card, act.menu)
	a.followRow(cell, key)
}
