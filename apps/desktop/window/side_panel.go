package window

import (
	"strings"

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

// The sizes of the pill that names a filter, in points: its height, and the room
// before its word and after its cross.
const (
	filterHeight = 22
	filterLead   = 9
	filterEnd    = 6
)

// iconView is the icon of the view button and of the filter in its panel: three
// lines that shrink. iconRows is that of the size of the cards.
var (
	iconView = icon(`<path d="M3 4.75h10M5 8h6M7 11.25h2"/>`)
	iconRows = icon(`<rect x="2.5" y="2.5" width="11" height="4" rx="1"/><rect x="2.5" y="9.5" width="11" height="4" rx="1"/>`)
)

// filtering says the list hides conversations. A binding that calls it
// follows the choice.
func (b *sidebar) filtering() bool { return viewShow.value(b.a.prefs.Get()) != showAll }

// viewTip is the tooltip of the view button: its name, and what shows while
// a filter is on, so that a person who forgot the filter is told.
func (b *sidebar) viewTip() string {
	if !b.filtering() {
		return "View"
	}
	return "Showing: " + viewShow.labelIn(b.a.prefs.Get())
}

// viewButton builds the button that opens the panel of the view, and the
// panel, which stands beside the sidebar so that the list stays in view. The
// button is filled while the panel shows and while a filter is on.
func (b *sidebar) viewButton() {
	a := b.a
	open := ui.NewSignal(false)
	lit := ui.NewMemo(func() bool { return open.Get() || b.filtering() })
	b.viewAt = ui.ButtonBase().Key("side-view").Label("View").Tooltip(b.viewTip).
		Style(style.Width(rowHeight), style.Height(rowHeight), style.NoShrink(true), style.Radius(radiusControl), style.Align(style.Center), style.Justify(style.Center),
			style.TextColor(colors.text2), style.When(lit, style.Background(colors.fill)), ground).
		OnKey(enterOnce).
		Children(func() { ui.Icon(iconView).Style(style.Width(iconSize), style.Height(iconSize)) }).
		OnClick(func() { open.Set(!open.Peek()) })
	a.popups.popover(b.viewAt, open, func(panel ui.Element) {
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

// filterPill builds the pill beside Search that names the filter in the fewest words
// and ends it.
func (b *sidebar) filterPill() {
	word := func() string { return strings.TrimPrefix(viewShow.labelIn(b.a.prefs.Get()), "Last ") }
	ui.ButtonBase().Key("side-filter").Label(func() string { return "Clear filter: " + word() }).Tooltip("Show all conversations").
		Style(style.Height(filterHeight), style.NoShrink(true), style.Padding(0, filterEnd, 0, filterLead), style.Gap(gapTight/2), style.Radius(filterHeight/2),
			style.FontSize(sizeCaption), style.TextColor(colors.text), style.Background(colors.fill2), style.Hover(style.Background(colors.text.Alpha(alphaLineStrong)))).
		Children(func() {
			ui.Text(word).Style(style.SingleLine(true))
			iconIn(iconClose, colors.text2, iconSmall)
		}).
		OnClick(b.clearFilter)
}

// clearFilter shows every conversation again. The button of the view takes the
// focus, since what ended the filter goes with it.
func (b *sidebar) clearFilter() {
	b.a.prefs.choose(viewShow, showAll)
	b.viewAt.Focus()
	b.clicks.dismissed = true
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
