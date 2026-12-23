package window

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the panel that says how the list is arranged, in points, and
// how far it stands under its button.
const (
	viewWidth  = 268
	viewPad    = 12
	viewGap    = 12
	viewFields = 6
	viewDrop   = 4
)

// iconView is the icon of the view button: three lines that shrink.
var iconView = icon(`<path d="M3 4.75h10M5 8h6M7 11.25h2"/>`)

// viewSetting is one of the choices of the view panel: its title, the
// values it offers, the one of a person who chose none, and where Prefs keeps
// it.
type viewSetting struct {
	title   string
	choices []choice
	usual   string
	field   func(p *Prefs) *string
}

var (
	viewGroup = viewSetting{"Group by", groupings, groupFolder, func(p *Prefs) *string { return &p.SideGroup }}
	viewSort  = viewSetting{"Sort by", sortings, sortRecent, func(p *Prefs) *string { return &p.SideSort }}
	viewShow  = viewSetting{"Show", showings, showAll, func(p *Prefs) *string { return &p.SideShow }}
	viewSize  = viewSetting{"Size", sideSizes, sideUsual, func(p *Prefs) *string { return &p.SideSize }}
	// viewSettings are the choices in the order the panel shows them.
	viewSettings = []viewSetting{viewGroup, viewSort, viewShow, viewSize}
)

// value is what p chooses for the setting: its usual value when p chooses none.
func (v viewSetting) value(p Prefs) string {
	return known(v.choices, *v.field(&p), v.usual)
}

// chooseView keeps one choice of the view, which the list follows at once.
func (b *sidebar) chooseView(v viewSetting, value string) {
	p := b.a.prefs.Peek()
	if v.value(p) == value {
		return
	}
	*v.field(&p) = value
	b.a.prefs.keep(p)
}

// filtering says the list hides conversations. A binding that calls it
// follows the choice.
func (b *sidebar) filtering() bool { return viewShow.value(b.a.prefs.Get()) != showAll }

// viewTip is the tooltip of the view button: its name, and what shows while
// a filter is on, so that a person who forgot the filter is told.
func (b *sidebar) viewTip() string {
	if !b.filtering() {
		return "View"
	}
	return "Showing: " + labelOf(showings, viewShow.value(b.a.prefs.Get()))
}

// viewButton builds the button that opens the panel of the view, and the
// panel under it, over the conversation so that the list stays in view. The
// button is filled while the panel shows and while a filter is on.
func (b *sidebar) viewButton() {
	a := b.a
	open := ui.NewSignal(false)
	lit := ui.NewMemo(func() bool { return open.Get() || b.filtering() })
	button := ui.ButtonBase().Key("side-view").Label("View").Tooltip(b.viewTip).
		Style(style.Width(rowHeight), style.Height(rowHeight), style.NoShrink(true), style.Radius(radiusControl), style.Align(style.Center), style.Justify(style.Center),
			style.TextColor(a.look.text2), style.When(lit, style.Background(a.look.fill)), ground).
		Children(func() { ui.Icon(iconView).Style(style.Width(iconSize), style.Height(iconSize)) })
	button.OnClick(func() { open.Set(!open.Peek()) })
	a.popups.popover(button, open, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(style.Padding(viewPad), style.Width(viewWidth), style.Gap(viewGap), panelMotion).Children(func() {
			for _, v := range viewSettings {
				b.viewField(v)
			}
			b.fit.field()
		})
	}, ui.Placement{Side: ui.SideBottom, Align: style.Start, Offset: viewDrop})
}

// viewField builds one choice of the panel: its title over a segmented
// control, whose thumb slides to the value chosen. The choice is kept as it
// is made, and the panel stays open.
func (b *sidebar) viewField(v viewSetting) {
	a := b.a
	p := a.prefs.Peek()
	at := slices.IndexFunc(v.choices, func(c choice) bool { return c.value == v.value(p) })
	chosen := ui.NewSignal(max(0, at))
	ui.Column().Key(v.title).Style(style.Gap(viewFields)).Children(func() {
		a.label(v.title)
		seg := a.segmentFrame(chosen)
		seg.Group.Style(style.Width(style.Fill)).Label(v.title).Children(func() {
			for i, c := range v.choices {
				a.segment(seg.Segment(), v.title, c.label, func() bool { return chosen.Get() == i })
			}
		})
	})
	ui.Watch(chosen.Get, func(i, _ int) { b.chooseView(v, v.choices[i].value) })
}

// field builds the last choice of the panel: whether the cards shrink
// below the size chosen while the conversations do not fit.
func (f *fitting) field() {
	on := ui.NewSignal(f.prefs.Peek().SideFit)
	ui.Row().Key("fit").Style(style.Align(style.Center), style.Gap(gapLoose)).Children(func() {
		ui.Text("Shrink to fit").Style(style.FontSize(sizeCaption), style.TextColor(f.look.text2), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		f.onOff("fit", on, "Shrink to fit")
	})
	ui.Watch(on.Get, func(v, _ bool) {
		p := f.prefs.Peek()
		p.SideFit = v
		f.prefs.keep(p)
	})
}
