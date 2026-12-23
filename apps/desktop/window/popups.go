package window

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// popups opens the menus and the panels that stand over the window.
type popups struct {
	prefs *preferences
	// ranKey is the key that last ran an entry of a menu, until another is
	// pressed.
	ranKey ui.Key
}

// contextMenu gives target a menu that a right click, the menu key or
// Shift+F10 opens. fill makes its entries anew each time it opens; a menu with
// no entry does not show.
func (p *popups) contextMenu(target ui.Element, fill func(m *letterMenu)) {
	open := ui.NewSignal(false)
	p.popupMenu(ui.ContextMenuBase(target, open), open, fill)
}

// buttonMenu returns the button that opens a menu placed by it as place says,
// showing while open is true. fill makes the entries anew each time it opens.
func (p *popups) buttonMenu(open *ui.Signal[bool], place ui.Placement, fill func(m *letterMenu)) ui.Element {
	parts := ui.MenuBase(open)
	p.popupMenu(parts, open, fill, place)
	return parts.Trigger
}

// popupMenu makes the menu of parts while open is true.
func (p *popups) popupMenu(parts *ui.MenuParts, open *ui.Signal[bool], fill func(m *letterMenu), place ...ui.Placement) {
	m := &letterMenu{parts: parts, ran: &p.ranKey}
	parts.Popup(func(panel ui.Element) {
		m.items = nil
		ui.Untrack(func() struct{} { fill(m); return struct{}{} })
		if !slices.ContainsFunc(m.items, func(it *letterItem) bool { return !it.line }) {
			open.Set(false)
			return
		}
		p.panelEscape(panel, open)
		m.draw(panel)
	}, place...)
}

// popover lets the configured close key dismiss a panel before the window
// can use it to stop a Run.
func (p *popups) popover(anchor ui.Element, open *ui.Signal[bool], build func(ui.Element), place ...ui.Placement) {
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		p.panelEscape(panel, open)
		build(panel)
	}, place...)
}

func (p *popups) panelEscape(panel ui.Element, open *ui.Signal[bool]) {
	if b := p.prefs.keys[shortcutEscape]; !b.IsZero() && !b.matches(ui.KeyEscape, 0) {
		panel.OverlayShortcut(b.Mods, b.Key, func() { open.Set(false) })
	}
}

// heldKey takes the repeats of the key that ran an entry of a menu, until
// another press. The window's root hears them after a text field, which leaves
// the keys that type, and before they type.
func (p *popups) heldKey(k ui.KeyEvent) bool {
	if !k.Repeat {
		p.ranKey = ui.KeyUnknown
		return false
	}
	// [DATA-LOSS] R held a little long on Rename would type over the title, which is selected in its field.
	return k.Key != ui.KeyUnknown && k.Key == p.ranKey
}
