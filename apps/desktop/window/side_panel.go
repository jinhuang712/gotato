package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the panel that says how the list is arranged, in points: its
// width, the height of a row and of the note at its foot, the size of the icon of
// a row, and the width of the menu that a row opens.
const (
	viewWidth     = 240
	viewRowHeight = 31
	viewNote      = 22
	viewIcon      = 16
	viewMenuWidth = 170
	// viewLineGap is the room over and under a line between two groups. The panel
	// then fits the lowest window at the largest zoom.
	viewLineGap = 2
)

// iconRows is the icon of the size of the cards.
var iconRows = icon(`<rect x="2.5" y="2.5" width="11" height="4" rx="1"/><rect x="2.5" y="9.5" width="11" height="4" rx="1"/>`)

// viewPanel builds the panel of the view, which shows while open is true. It stands
// beside the sidebar so that the list stays in view.
func (b *sidebar) viewPanel(open *ui.Signal[bool]) {
	b.a.popups.popover(b.viewAt, open, func(panel ui.Element) {
		floating(panel, radiusPanel).Label("Conversation view").Style(style.Padding(panelPad), style.Width(viewWidth), panelMotion).FocusGroup(ui.Vertical).OnKey(enterOnce)
		b.clicks.watch(panel)
		b.viewRow(viewShow, iconView).AutoFocus()
		viewLine()
		b.viewRow(viewGroup, iconLayers)
		b.viewRow(viewSort, iconSort)
		b.detailsRow()
		viewLine()
		b.viewRow(viewSize, iconRows)
		b.fit.field()
	}, ui.Placement{Side: ui.SideRight, Align: style.Start, Offset: sidePad + panelGap})
}

// viewLine builds the line between two groups of the panel's rows.
func viewLine() {
	ui.Box().Style(style.Height(1), style.NoShrink(true), style.Margin(viewLineGap, menuPad), style.Background(colors.line))
}

// viewRow builds the row of a setting, whose menu, under it, offers the values.
func (b *sidebar) viewRow(v setting, svg *ui.SVG) ui.Element {
	prefs := b.a.prefs
	return b.viewMenu(viewEntry{
		name: v.name, icon: svg, chevron: iconChevronDown,
		title: func() string {
			if v.name == viewSize.name && prefs.Get().SideFit {
				return "Max size"
			}
			return v.title
		},
		chosen: func() string {
			if v.name == viewShow.name && !b.filtering() {
				return "All"
			}
			return v.labelIn(prefs.Get())
		},
		changed: func() bool { return v.value(prefs.Get()) != v.usual },
		place:   ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: menuPlaceGap},
		fill: func(open *ui.Signal[bool]) {
			for _, c := range v.choices {
				b.viewChoice(v, c, open)
			}
		},
	})
}

// viewEntry is a row of the panel that opens a menu: its key, its icon and the
// chevron at its end, its title and what is chosen, whether that is not the usual,
// and where its menu stands and what fills it.
type viewEntry struct {
	name          string
	icon, chevron *ui.SVG
	title, chosen func() string
	changed       func() bool
	place         ui.Placement
	fill          func(open *ui.Signal[bool])
}

// viewMenu builds a row that opens a menu. What is chosen has the color of the text
// when it is not the usual.
func (b *sidebar) viewMenu(e viewEntry) ui.Element {
	open := ui.NewSignal(false)
	row := menuRowOf(e.name, func() {
		iconIn(e.icon, colors.text2, viewIcon)
		ui.Text(e.title).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		ui.Text(e.chosen).Style(style.SingleLine(true), style.FontSize(sizeCaption), style.TextColor(colors.text2), style.When(e.changed, style.TextColor(colors.text)))
		iconIn(e.chevron, colors.muted, iconSmall)
	}).Role(ui.RolePopUpButton).Label(e.title).Value(e.chosen).
		Style(style.Height(viewRowHeight), style.When(open, style.Background(colors.fill2))).
		OnClick(func() { open.Set(!open.Peek()) })
	b.a.popups.popover(row, open, func(menu ui.Element) {
		floating(menu, radiusPanel).Role(ui.RoleMenu).Style(style.Padding(panelPad), style.Width(viewMenuWidth), panelMotion).FocusGroup(ui.Vertical).OnKey(enterOnce)
		e.fill(open)
	}, e.place)
	return row
}

// viewChoice builds one value of the menu of a row, which takes the focus as the
// menu opens while it is the one in use. Choosing it is kept at once and closes the
// menu, and the panel stays open.
func (b *sidebar) viewChoice(v setting, c choice, open *ui.Signal[bool]) {
	prefs := b.a.prefs
	inUse := func() bool { return v.value(prefs.Get()) == c.value }
	row := menuChoice(c.value, c.label, inUse).Role(ui.RoleMenuItemRadio).Checked(inUse)
	if ui.Untrack(inUse) {
		row.AutoFocus()
	}
	row.OnClick(func() {
		prefs.choose(v, c.value)
		open.Set(false)
		b.clicks.dismissed = true
	})
}

// field builds the foot of the panel: the switch that lets the cards shrink below
// the size chosen while the conversations do not fit, and what it does.
func (f *fitting) field() {
	on := ui.NewSignal(f.prefs.Peek().SideFit)
	menuRowIn(ui.SwitchBase(on).Key("fit").Label("Shrink to fit"), func() {
		menuLabel("Shrink to fit")
		switchTrack(ui.Box(), on)
	}).Style(style.Height(viewRowHeight))
	labelOf(func() string {
		if viewSize.value(f.prefs.Get()) == sideMinimal {
			return "Minimal is already one line."
		}
		return "Idle conversations shrink first."
	}).Style(style.Height(viewNote), style.Padding(0, menuPad), style.TextColor(colors.text2))
	ui.Watch(on.Get, func(v, _ bool) {
		f.prefs.change(func(p *Prefs) { p.SideFit = v })
	})
}

// [CONTRACT] Holding Enter must not activate the control that regains focus.
func enterOnce(k ui.KeyEvent) bool { return k.Repeat && k.Key == ui.KeyEnter }

// A choice or a filter can disappear on the first click. A second click at
// the same point would reach a different control, sometimes outside View.
type viewClicks struct {
	dismissed bool
	swallow   *ui.Signal[bool]
}

func (c *viewClicks) follow(window ui.Element) {
	c.watch(window)
	// [WORKAROUND] Until MyGo lets an input observer consume a press, an empty layer takes the extra click before hit testing.
	ui.PopoverBase(ui.Element{}, c.swallow, func(ui.Element) {}, ui.Placement{SwallowOutside: true})
}

// Each overlay has its own input tree. Watch both the window and the panel.
func (c *viewClicks) watch(el ui.Element) {
	el.ObserveInput(func(in ui.InputEvent) {
		if in.Kind == ui.InputPointerDown {
			c.dismissed = c.dismissed && in.Clicks > 1
			c.swallow.Set(c.dismissed)
		}
	})
}
