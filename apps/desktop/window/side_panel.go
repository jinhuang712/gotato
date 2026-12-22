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
	viewSize  = viewSetting{"Size", sideSizes, sizeUsual, func(p *Prefs) *string { return &p.SideSize }}
	// viewSettings are the choices in the order the panel shows them.
	viewSettings = []viewSetting{viewGroup, viewSort, viewShow, viewSize}
)

// value is what p chooses for the setting: its usual value when p chooses none.
func (v viewSetting) value(p Prefs) string {
	return known(v.choices, *v.field(&p), v.usual)
}

// chooseView keeps one choice of the view, which the list follows at once.
func (a *App) chooseView(v viewSetting, value string) {
	p := a.prefs.Peek()
	if v.value(p) == value {
		return
	}
	*v.field(&p) = value
	a.setPrefs(p)
}

// filtering says the list hides conversations. A binding that calls it
// follows the choice.
func (a *App) filtering() bool { return viewShow.value(a.prefs.Get()) != showAll }

// viewTip is the tooltip of the view button: its name, and what shows while
// a filter is on, so that a person who forgot the filter is told.
func (a *App) viewTip() string {
	if !a.filtering() {
		return "View"
	}
	return "Showing: " + labelOf(showings, viewShow.value(a.prefs.Get()))
}

// viewButton builds the button that opens the panel of the view, and the
// panel under it, over the conversation so that the list stays in view. The
// button is filled while the panel shows and while a filter is on.
func (a *App) viewButton() {
	open := ui.NewSignal(false)
	lit := ui.NewMemo(func() bool { return open.Get() || a.filtering() })
	b := ui.ButtonBase().Key("side-view").Label("View").Tooltip(a.viewTip).
		Style(style.Width(rowHeight), style.Height(rowHeight), style.NoShrink(true), style.Radius(radiusControl), style.Align(style.Center), style.Justify(style.Center),
			style.TextColor(a.look.text2), style.When(lit, style.Background(a.look.fill)), ground).
		Children(func() { ui.Icon(iconView).Style(style.Width(iconSize), style.Height(iconSize)) })
	b.OnClick(func() { open.Set(!open.Peek()) })
	a.popover(b, open, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(style.Padding(viewPad), style.Width(viewWidth), style.Gap(viewGap), panelMotion).Children(func() {
			for _, v := range viewSettings {
				a.viewField(v)
			}
			a.fitField()
		})
	}, ui.Placement{Side: ui.SideBottom, Align: style.Start, Offset: viewDrop})
}

// viewField builds one choice of the panel: its title over a segmented
// control, whose thumb slides to the value chosen. The choice is kept as it
// is made, and the panel stays open.
func (a *App) viewField(v viewSetting) {
	p := a.prefs.Peek()
	at := slices.IndexFunc(v.choices, func(c choice) bool { return c.value == v.value(p) })
	chosen := ui.NewSignal(max(0, at))
	ui.Column().Key(v.title).Style(style.Gap(viewFields)).Children(func() {
		a.label(v.title)
		seg := ui.SegmentedBase(chosen)
		seg.Group.Style(style.Width(style.Fill), style.Padding(2), style.Radius(radiusPick+2), style.Background(a.look.fill)).Label(v.title).Children(func() {
			for i, c := range v.choices {
				a.segment(seg.Segment(), v.title, c.label, func() bool { return chosen.Get() == i })
			}
		})
	})
	ui.Watch(chosen.Get, func(i, _ int) { a.chooseView(v, v.choices[i].value) })
}

// fitField builds the last choice of the panel: whether the cards shrink
// below the size chosen while the conversations do not fit.
func (a *App) fitField() {
	on := ui.NewSignal(a.prefs.Peek().SideFit)
	ui.Row().Key("fit").Style(style.Align(style.Center), style.Gap(gapLoose)).Children(func() {
		ui.Text("Shrink to fit").Style(style.FontSize(sizeCaption), style.TextColor(a.look.text2), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		a.onOff("fit", on, "Shrink to fit")
	})
	ui.Watch(on.Get, func(v, _ bool) { a.setFit(v) })
}

// segmentHeight is the height of one choice of a segmented control, in
// points: a row of a panel less the control's padding, 2 points a side.
const segmentHeight = menuRow - 4

// segment builds one choice of a segmented control, which holds the thumb
// while chosen says so; the thumb slides to it from the one chosen before in
// the same control.
func (a *App) segment(seg ui.Element, control, name string, chosen func() bool) {
	a.segmentOf(seg, control, chosen, func() { ui.Text(name).Style(style.SingleLine(true)) })
}

// segmentOf is segment with what build makes in place of a name.
func (a *App) segmentOf(seg ui.Element, control string, chosen func() bool, build func()) {
	seg.Style(style.Width(0), style.Grow(1), style.MaxLines(1), style.Height(segmentHeight), style.Radius(radiusPick), style.Align(style.Center), style.Justify(style.Center),
		style.FontSize(sizeCaption), style.TextColor(a.look.text2), style.Checked(style.TextColor(a.look.text), underWays)).
		Children(func() {
			ui.Show(chosen, a.segmentThumb(control))
			build()
		})
}

// segmentThumb returns the builder of the thumb of a segmented control,
// under the choice that holds it.
func (a *App) segmentThumb(control string) func() {
	return func() {
		ui.Box().Key("thumb").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radiusPick), style.Background(a.look.raised),
			style.Shadow(style.BoxShadow{Spread: hairline, Color: a.look.line2}), style.ZIndex(-1), thumbMotion(control))
	}
}

// underWays paints the choice that holds the thumb under the others, so the
// thumb passes under their names as it slides to it.
var underWays = style.ZIndex(-1)

// thumbMotion slides the thumb of a segmented control from the choice it
// left to the one chosen.
func thumbMotion(control string) style.Attr {
	return ui.Animate(&ui.Transition{Match: segmentThumb{control}, Animation: foldMotion, Position: true, Size: true, Colors: true, Shadow: true})
}

// segmentThumb is the identity a thumb keeps as it slides: one of its own
// for each control, as the toolkit keeps where one identity showed last.
type segmentThumb struct{ control string }
