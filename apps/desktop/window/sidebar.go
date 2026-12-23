package window

import (
	"context"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the sidebar, in points.
const (
	// sidePad is the room around the sidebar's rows.
	sidePad = 8
	// rowHeight is the height of an action's row, and rowPad the room left and
	// right in every row.
	rowHeight = 30
	rowPad    = 10
	// sideGap is the room between New conversation and the view button.
	sideGap = 2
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
}

func newSidebar(a *App) sidebar {
	return sidebar{a: a, hold: newOrderHold(), order: newOrdering(a.kit, a.prefs, &a.side), fit: newFitting(a.kit, a.prefs, &a.side)}
}

// sidebar builds the left pane: New conversation, the list of conversations,
// and at its foot Settings. It holds conversations only, and while Settings
// show, their pages in their place.
func (b *sidebar) sidebar(bar ui.Reader[ui.TitleBar]) {
	a := b.a
	ui.Column().Style(style.Width(sidebarWidth), style.NoShrink(true), style.Height(style.Fill),
		style.Background(a.look.chrome), style.When(a.panes.showsContext, style.Background(a.look.fill))).Children(func() {
		ui.Box().Style(style.Height(func() style.Length { return style.Px(max(bar.Get().Height, headerHeight)) }), style.NoShrink(true)).DragWindow()
		ui.Show(a.panes.settingsShown, a.settingsSide, func() {
			ui.Column().Style(style.Padding(0, sidePad, sidePad, sidePad), style.NoShrink(true)).Children(func() {
				ui.Row().Style(style.Gap(sideGap)).Children(func() {
					a.sideAction("new", iconCompose, "New conversation").Style(style.Grow(1), style.MinWidth(0)).OnClick(a.startNew)
					b.viewButton()
				})
				a.sideAction("search", iconSearch, "Search").Style(style.When(a.search.shows, sideOn)).OnClick(a.OpenSearch)
			})
			b.conversations()
			b.sideFoot()
		})
	})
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
			ui.Show(a.panes.showsContext, func() { ui.Box().Style(style.Width(1), style.Background(a.look.fill)) }, a.divider)
		})
}

// remove deletes a conversation that has no Run in flight, and closes it
// when it is the open one.
func (a *App) remove(id string) {
	a.convs.sessions.change(change[[]contract.SessionInfo]{key: id, send: func(daemon Backend, ctx context.Context) error {
		return daemon.Delete(ctx, id)
	}}, func(err error) {
		if err != nil {
			a.problem.Set(problemOf("The conversation could not be deleted", err))
			return
		}
		if cv := a.convs.byID[id]; cv != nil {
			cv.stop()
			delete(a.convs.byID, id)
		}
		a.setPin(id, false)
		if a.convs.selected.Peek() == id {
			a.startNew()
		}
	})
}

// sideFoot builds the foot of the sidebar: Settings, filled while the
// Settings view shows. How the Daemon stands is said over the composer
// when something is wrong, and in Settings.
func (b *sidebar) sideFoot() {
	a := b.a
	ui.Column().Style(style.NoShrink(true), style.Padding(sidePad)).Children(func() {
		a.sideAction("settings", iconSettings, "Settings").
			Style(style.Dynamic(func() style.Attr {
				if a.panes.settingsShown.Get() {
					return sideOn
				}
				return style.Attr{}
			})).
			OnClick(a.ToggleSettings)
	})
}

// short writes a path with the home directory as "~".
func (a *App) short(path string) string {
	if a.cfg.Home != "" && (path == a.cfg.Home || strings.HasPrefix(path, a.cfg.Home+"/")) {
		return "~" + strings.TrimPrefix(path, a.cfg.Home)
	}
	return path
}

// startNew opens an empty conversation: its Session is created with its
// first message.
func (a *App) startNew() {
	a.started.Update(func(n int) int { return n + 1 })
	a.problem.Set("")
	// [IMPORTANT] the conversation is let go before the pane over it closes: were it
	// to show for a moment, followSeen would keep a result nobody saw as looked at.
	a.convs.selected.Set("")
	a.panes.showOnly(paneBody)
	a.picker.pickedModel.Set("")
	a.picker.pickedEffort.Set("")
	a.draft.focus()
}

// askAgent opens a new conversation whose composer asks the Agent for what
// text says, over what the person is typing.
func (a *App) askAgent(text string) {
	a.draft.stayHere()
	typed := a.draft.Peek()
	a.startNew()
	// A second press finds the text of the first.
	if !strings.HasPrefix(typed, text) {
		a.draft.Set(over(text, typed))
	}
}
