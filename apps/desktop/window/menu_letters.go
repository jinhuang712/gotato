package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a menu's letters, in points: the least room between the
// longest label and the letter at the end of its row, the room the row keeps
// between its parts, the width of the column the letters stand in, so that
// they line up, and the width of the column of marks.
const (
	menuLetterGap   = 24
	menuRowGap      = 8
	menuLetterWidth = 12
	menuMarkWidth   = 14
	menuRowMinH     = 24
	menuPanelPad    = 4
	menuPanelEdge   = 1
	menuPlaceGap    = 4
)

// The look of a menu: its panel, a row and the highlight of the row with the
// focus, which is the ground of a selected row, the line between two groups,
// which stops short of the panel's edges as a row's label does, and the letter
// at a row's end, which stays neutral on destructive actions.
// letterOff is a row that cannot be chosen.
var (
	letterPanel = s.Of(s.Padding(menuPanelPad), s.MinWidth(menuWidth), s.Overflow(s.Scroll), s.Radius(radiusPanel),
		s.Background(colors.raised), s.BorderWidth(menuPanelEdge), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: menuShadowDrop, Blur: menuShadowBlur, Color: menuShadow}))
	letterRow = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(menuRowGap), s.Padding(menuRowPadY, menuRowPadX), s.MinHeight(menuRowMinH), s.Radius(radiusPick),
		s.Focused(s.Background(colors.fill2)))
	letterLine = s.Of(s.Height(1), s.NoShrink(true), s.Background(s.Palette.Border), s.Margin(menuLineGap, menuRowPadX))
	letterMark = s.Of(s.FontSize(sizeCaption), s.TextColor(s.Palette.TextMuted), s.Width(menuLetterWidth), s.TextAlign(s.Center), s.NoShrink(true),
		s.Margin(0, 0, 0, menuLetterGap-menuRowGap))
	letterOff = s.TextColor(s.Palette.TextMuted)
	// letterNote is the quiet word after a label.
	letterNote = s.Of(s.FontSize(sizeCaption), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.NoShrink(true))
)

// letterMenu is what a menu holds as it opens: its entries, each with the
// letter that runs it.
type letterMenu struct {
	parts *ui.MenuParts
	items []*letterItem
	// marks says that some row has a mark, which every row then leaves room
	// for.
	marks bool
	// ran is where the key that ran an entry is noted, for heldKey.
	ran *ui.Key
}

// letterItem is an entry of a menu, or a line between two groups of entries.
type letterItem struct {
	label    string
	key      ui.Key
	glyph    *ui.SVG
	danger   bool
	line     bool
	disabled func() bool
	radio    bool
	checked  bool
	// note is a quiet word after the label, such as how many things the
	// entry holds.
	note string
	run  func()
}

// Item adds an entry that the key, one of KeyA to KeyZ, runs as a click does.
func (m *letterMenu) Item(label string, key ui.Key) *letterItem {
	it := &letterItem{label: label, key: key}
	m.items = append(m.items, it)
	return it
}

// Reveal adds the entry that shows a file or a folder in Finder, which show
// does.
func (m *letterMenu) Reveal(show func()) *letterItem {
	return m.Item("Reveal in Finder", ui.KeyF).Icon(iconFolder).OnClick(show)
}

// Separator adds a line between two groups of entries.
func (m *letterMenu) Separator() {
	m.items = append(m.items, &letterItem{line: true})
}

// Icon gives an action a mark in the same column as a selected option.
func (it *letterItem) Icon(glyph *ui.SVG) *letterItem {
	it.glyph = glyph
	return it
}

// Danger marks an action that removes something or stops a task.
func (it *letterItem) Danger(glyph *ui.SVG) *letterItem {
	it.danger = true
	return it.Icon(glyph)
}

// OnClick sets what the entry does when it is chosen, after the menu closed.
func (it *letterItem) OnClick(fn func()) *letterItem {
	it.run = fn
	return it
}

// Note sets the quiet word after the entry's label.
func (it *letterItem) Note(note string) *letterItem {
	it.note = note
	return it
}

// Disabled makes the entry one that cannot be chosen, by a click or by its
// letter, when off is true.
func (it *letterItem) Disabled(off bool) *letterItem {
	return it.DisabledWhen(func() bool { return off })
}

// DisabledWhen keeps the row and its letter in sync while the menu is open.
func (it *letterItem) DisabledWhen(off func() bool) *letterItem {
	it.disabled = off
	return it
}

// Radio makes the entry one of a group of which one is chosen, marked while
// on is true.
func (it *letterItem) Radio(on bool) *letterItem {
	it.radio, it.checked = true, on
	return it
}

// letter is the capital or the digit that shows an entry's key at the end
// of its row.
func (it *letterItem) letter() string {
	if it.key >= ui.Key0 && it.key <= ui.Key9 {
		return string(rune('0' + it.key - ui.Key0))
	}
	return string(rune('A' + it.key - ui.KeyA))
}

// contextMenu gives target a menu that a right click, the menu key or
// Shift+F10 opens. fill makes its entries anew each time it opens; a menu with
// no entry does not show.
func (a *App) contextMenu(target ui.Element, fill func(m *letterMenu)) {
	open := ui.NewSignal(false)
	a.popupMenu(ui.ContextMenuBase(target, open), open, fill)
}

// buttonMenu returns the button that opens a menu placed by it as place says,
// showing while open is true. fill makes the entries anew each time it opens.
func (a *App) buttonMenu(open *ui.Signal[bool], place ui.Placement, fill func(m *letterMenu)) ui.Element {
	parts := ui.MenuBase(open)
	a.popupMenu(parts, open, fill, place)
	return parts.Trigger
}

// popupMenu makes the menu of parts while open is true.
func (a *App) popupMenu(parts *ui.MenuParts, open *ui.Signal[bool], fill func(m *letterMenu), place ...ui.Placement) {
	m := &letterMenu{parts: parts, ran: &a.ranKey}
	parts.Popup(func(panel ui.Element) {
		m.items = nil
		ui.Untrack(func() struct{} { fill(m); return struct{}{} })
		if !slices.ContainsFunc(m.items, func(it *letterItem) bool { return !it.line }) {
			open.Set(false)
			return
		}
		a.panelEscape(panel, open)
		m.draw(panel)
	}, place...)
}

// draw makes the panel and the rows of the menu.
func (m *letterMenu) draw(panel ui.Element) {
	panel.Style(letterPanel).OnKey(m.key)
	m.marks = slices.ContainsFunc(m.items, func(it *letterItem) bool { return it.radio || it.glyph != nil })
	for _, it := range m.items {
		if it.line {
			m.parts.Separator().Style(letterLine)
			continue
		}
		m.row(it)
	}
}

// row makes the row of an entry: its label, and its letter at the end.
func (m *letterMenu) row(it *letterItem) {
	row := m.parts.Item().Label(it.label).Group().FocusRing(false).Style(letterRow)
	if it.radio {
		row.Role(ui.RoleMenuItemRadio).Checked(it.checked)
	}
	if it.danger {
		row.Style(s.TextColor(colors.bad))
	}
	if it.disabled != nil {
		row.Disabled(it.disabled).Style(s.When(it.disabled, letterOff))
	}
	if it.run != nil {
		row.OnClick(it.run)
	}
	row.Children(func() {
		if m.marks {
			it.mark()
		}
		ui.Column().Style(s.Grow(1)).Children(func() { ui.Text(it.label) })
		if it.note != "" {
			ui.Text(it.note).Style(letterNote)
		}
		letter := ui.Text(it.letter()).Style(letterMark)
		if !it.danger {
			letter.Style(s.GroupFocusWithin(s.TextColor(colors.text)))
		}
	})
}

// mark keeps the labels aligned even on rows without an icon.
func (it *letterItem) mark() {
	if it.radio || it.glyph == nil {
		dot := ""
		if it.radio && it.checked {
			dot = "•"
		}
		ui.Text(dot).Style(s.Width(menuMarkWidth), s.TextAlign(s.Center), s.NoShrink(true))
		return
	}
	icon := ui.Icon(it.glyph).Style(s.Width(menuMarkWidth), s.Height(menuMarkWidth), s.NoShrink(true))
	if !it.danger {
		icon.Style(s.TextColor(colors.text2), s.GroupFocusWithin(s.TextColor(colors.text)))
	}
	if it.disabled != nil {
		icon.Style(s.When(it.disabled, letterOff))
	}
}

// key runs the entry whose letter is pressed, as a click does: the menu
// closes and gives the focus back, then the action runs. It goes by the key,
// not by the text typed, so that it works while an input method is on. A
// letter or a digit that no entry has, one of a disabled entry, and a key held
// down do nothing, and the toolkit's own jump to the entry that a letter starts
// is kept from the menu. Other keys, and any with Command, Control or Option,
// are left to the toolkit's menu and to the window.
func (m *letterMenu) key(k ui.KeyEvent) bool {
	if k.Mods&^ui.Shift != 0 || !letterOrDigit(k.Key) {
		return false
	}
	// [CONTRACT] a key held down runs an entry once, and a letter no entry has moves nothing.
	if k.Repeat {
		return true
	}
	if run := m.runOf(k.Key); run != nil {
		*m.ran = k.Key
		m.parts.Close()
		run()
	}
	return true
}

// runOf is what the entry of a letter does, or nil when no entry that can be
// chosen has it.
func (m *letterMenu) runOf(key ui.Key) func() {
	for _, it := range m.items {
		if !it.line && it.key == key && (it.disabled == nil || !it.disabled()) {
			return it.run
		}
	}
	return nil
}

// letterOrDigit reports whether a key is one the toolkit's menu would jump to
// a label by.
func letterOrDigit(key ui.Key) bool {
	return key >= ui.KeyA && key <= ui.KeyZ || key >= ui.Key0 && key <= ui.Key9
}

// heldKey takes the repeats of the key that ran an entry of a menu, until
// another press. The window's root hears them after a text field, which leaves
// the keys that type, and before they type.
func (a *App) heldKey(k ui.KeyEvent) bool {
	if !k.Repeat {
		a.ranKey = ui.KeyUnknown
		return false
	}
	// [DATA-LOSS] R held a little long on Rename would type over the title, which is selected in its field.
	return k.Key != ui.KeyUnknown && k.Key == a.ranKey
}
