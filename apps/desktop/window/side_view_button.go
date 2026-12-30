package window

import (
	"cmp"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the View control, in points: the height of the line between Search
// and it, and the width of the cross that ends a filter, which leaves the longest
// word of a filter whole.
const (
	viewSplitHeight  = 14
	filterCrossWidth = 18
)

// iconView is the icon of the View button and of the filter in its panel: three
// lines that shrink.
var iconView = icon(`<path d="M3 4.75h10M5 8h6M7 11.25h2"/>`)

// filtering says the list hides conversations. A binding that calls it
// follows the choice.
func (b *sidebar) filtering() bool { return viewShow.value(b.a.prefs.Get()) != showAll }

// viewTip is the tooltip of the View button: its name, and what shows while
// a filter is on, so that a person who forgot the filter is told.
func (b *sidebar) viewTip() string {
	if !b.filtering() {
		return "View"
	}
	return "Showing: " + viewShow.labelIn(b.a.prefs.Get())
}

// filterWord names the filter in the fewest words, and is empty while none is on.
func (b *sidebar) filterWord() string {
	if !b.filtering() {
		return ""
	}
	return strings.TrimPrefix(viewShow.labelIn(b.a.prefs.Get()), "Last ")
}

// viewWord is the word on the View button: the filter, or its own name.
func (b *sidebar) viewWord() string { return cmp.Or(b.filterWord(), "View") }

// viewSplit builds the short line between Search and the View control.
func viewSplit() {
	ui.Box().Style(style.Width(1), style.Height(viewSplitHeight), style.NoShrink(true), style.Background(colors.line2))
}

// viewControl builds the View button and, over its end while a filter is on, the
// cross that ends the filter. The button and its tint keep their size as the cross
// comes and goes, and so the panel beside them keeps its place.
func (b *sidebar) viewControl() {
	open := ui.NewSignal(false)
	b.viewAt = b.viewButton(open)
	ui.Show(b.filtering, func() { b.filterCross(open) })
	b.viewPanel(open)
}

// viewButton builds the button that opens the panel, with the look of a sideAction.
// It is filled while the panel shows and while a filter is on, whose word it then has.
func (b *sidebar) viewButton(open *ui.Signal[bool]) ui.Element {
	lit := ui.NewMemo(func() bool { return open.Get() || b.filtering() })
	return sideAction("view", iconView, b.viewWord).Label("View").Value(b.filterWord).Tooltip(b.viewTip).
		Style(style.Grow(1), style.MinWidth(0), style.Padding(0, filterCrossWidth, 0, rowPad), style.When(lit, sideOn)).
		OnKey(enterOnce).
		OnClick(func() { open.Set(!open.Peek()) })
}

// filterCross builds the button that ends the filter, over the end of the View button.
func (b *sidebar) filterCross(open *ui.Signal[bool]) {
	ui.ButtonBase().Key("side-filter").Label(func() string { return "Clear filter: " + b.filterWord() }).Tooltip("Show all conversations").
		Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Width(filterCrossWidth), style.Height(rowHeight), style.Radius(filterCrossWidth/2),
			style.Align(style.Center), style.Justify(style.Center), style.TextColor(colors.text2), style.Hover(style.TextColor(colors.text)), ground).
		Children(func() { ui.Icon(iconClose).Style(style.Width(iconSmall), style.Height(iconSmall)) }).
		OnClick(func() {
			// A press over the View button counts as one on it, which leaves the panel open.
			open.Set(false)
			b.clearFilter()
		})
}

// clearFilter shows every conversation again. The View button takes the focus,
// since what ended the filter goes with it.
func (b *sidebar) clearFilter() {
	b.a.prefs.choose(viewShow, showAll)
	b.viewAt.Focus()
	b.clicks.dismissed = true
}
