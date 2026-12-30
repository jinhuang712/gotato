package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the sidebar, in points.
const (
	// sidePad is the room around the sidebar's rows.
	sidePad = 8
	// rowHeight is the height of an action's row, and rowPad the room left and
	// right in every row.
	rowHeight = 30
	rowPad    = 10
	// sideRowGap separates the top rows and the items in the conversation list.
	sideRowGap = 4
)

// sideOn is an action of the sidebar whose view shows: filled, wherever the
// pointer is.
var sideOn = style.Of(style.Background(colors.fill2), style.Hover(style.Background(colors.fill2)),
	style.Pressed(style.Background(colors.fill2)), style.TextColor(colors.text))

// sidebar is the left pane: the list of conversations, how it is arranged, and
// the actions over and under it.
type sidebar struct {
	// a is the App whose conversations are listed.
	a *App
	// hold keeps the order of the list while the pointer moves over it.
	hold orderHold
	// order is the drag of a group of the list to another place.
	order ordering
	// fit is the list's shrink to fit.
	fit fitting
	// folds are the groups of the list that are folded.
	folds listFolds
	// readings is what the cards say of whole conversations.
	readings sideReadings
	// viewAt receives focus after clearing the filter.
	viewAt ui.Element
	clicks viewClicks
}

func newSidebar(a *App) sidebar {
	return sidebar{
		a: a, hold: newOrderHold(), order: newOrdering(a.prefs, &a.side),
		fit: newFitting(a.prefs, &a.side), folds: newListFolds(a.prefs),
		readings: newSideReadings(),
		clicks:   viewClicks{swallow: ui.NewSignal(false)},
	}
}

// sidebar builds the left pane: New conversation, Search beside View, the list of
// conversations, and at its foot Settings. It holds conversations only, and while Settings
// show, their pages in their place.
func (b *sidebar) sidebar(bar ui.Reader[ui.TitleBar]) {
	a := b.a
	ui.Column().Style(style.Width(sidebarWidth), style.NoShrink(true), style.Height(style.Fill),
		style.Background(colors.chrome), style.When(a.panes.on(paneInspection), style.Background(colors.fill))).Children(func() {
		ui.Box().Style(style.Height(func() style.Length { return style.Px(max(bar.Get().Height, headerHeight)) }), style.NoShrink(true)).DragWindow()
		ui.Show(a.panes.on(paneSettings), a.settingsSide, func() {
			ui.Column().Style(style.Padding(0, sidePad, sidePad, sidePad), style.Gap(sideRowGap), style.NoShrink(true)).Children(func() {
				b.brand()
				sideAction("new", iconCompose, "New conversation").OnClick(a.startNew)
				ui.Row().Style(style.Gap(gapLoose)).Children(func() {
					sideHalf(func() {
						sideAction("search", iconSearch, "Search").Style(style.Grow(1), style.MinWidth(0), style.When(a.panes.on(paneSearch), sideOn)).OnClick(a.OpenSearch)
					})
					viewSplit()
					sideHalf(b.viewControl)
				})
			})
			b.conversations()
			b.sideFoot()
		})
	})
}

// sideHalf builds one of two equal parts of a row. The controls stand in boxes of
// their own, since the padding of a control would add to its part.
func sideHalf(control func()) {
	ui.Row().Style(style.Grow(1), style.MinWidth(0)).Children(control)
}

// sidePane builds the sidebar and the hairline after it in a pane whose
// width opens and closes as the sidebar shows and hides. The sidebar keeps
// its width inside, so nothing in it wraps anew as it moves.
func (b *sidebar) sidePane(bar ui.Reader[ui.TitleBar]) {
	a := b.a
	w := ui.AnimateTo(func() float32 {
		if !a.room.sideShown() {
			return 0
		}
		return sidebarWidth + 1
	}, foldMotion)
	ui.Row().Key("side-pane").Hidden(func() bool { return w.Get() == 0 }).
		Style(style.NoShrink(true), style.Align(style.Stretch), style.Justify(style.End), style.Overflow(style.ClipX),
			style.Width(func() style.Length { return style.Px(w.Get()) })).
		Children(func() {
			b.sidebar(bar)
			ui.Show(a.panes.on(paneInspection), func() { ui.Box().Style(style.Width(1), style.Background(colors.fill)) }, divider)
		})
}

// sideFoot builds the foot of the sidebar: Settings, filled while the
// Settings view shows. How the Daemon stands is said over the composer
// when something is wrong, and in Settings.
func (b *sidebar) sideFoot() {
	a := b.a
	ui.Column().Style(style.NoShrink(true), style.Padding(sidePad)).Children(func() {
		sideAction("settings", iconSettings, "Settings").
			Style(style.When(a.panes.on(paneSettings), sideOn)).
			OnClick(a.ToggleSettings)
	})
}
