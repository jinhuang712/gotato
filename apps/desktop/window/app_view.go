package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// View builds the window: the sidebar, the conversation with its header, and
// the Overview pane. It runs once, as the window opens; what it made follows
// the App's signals.
func (a *App) View() {
	a.followTheme()
	ui.Current().SetTooltipStyle(tipLook)
	a.room.follow()
	a.cards.followRoom()
	a.sizes.follow()
	a.followRunning()
	a.followAgents()
	a.page.follow()
	a.followSeen()
	bar := ui.Current().TitleBar()
	window := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).OnKey(a.popups.heldKey)
	a.root = window
	a.files.followChanges()
	a.taskCard.follow()
	a.usage.follow()
	a.used.follow()
	a.lift.lifts()
	a.side.order.aloft()
	a.side.order.takeBeside(window)
	a.side.clicks.follow(window)
	window.Children(func() {
		a.side.sidePane(bar)
		a.prefs.keys[shortcutContext].bind(a.ToggleContext)
		a.prefs.keys[shortcutSearch].bind(a.search.open)
		a.shortcuts()
		a.edge.view(func() {
			a.header(bar)
			a.body()
			ui.DynamicOn(a.panes.now.Get, a.paneView)
		}, func() {
			ui.DynamicOn(a.panes.now.Get, func(now pane) {
				if now.kind == paneInspection {
					a.inspectionView(now.target)
				}
			})
		})
		ui.Show(a.room.overviewMounted, func() {
			ui.DynamicOn(a.convs.currentID, func(string) { a.overview() })
		})
		a.grip.view()
	})
	a.followMoves()
}

// followMoves lets go of the conversations the person has left, and gives the
// composer the focus as the conversation shows again.
func (a *App) followMoves() {
	ui.WatchFunc(a.convs.way, func(_, before []string) {
		for _, id := range before {
			a.convs.letGo(id)
		}
	}, slices.Equal[[]string])
	ui.Watch(a.panes.shown, func(now, was paneKind) {
		if now == paneBody && was != paneBody {
			// The composer takes the focus only once it shows again.
			a.draft.focus()
		}
	})
}

// paneView builds the view that stands in the conversation's place, which Escape
// leaves for the conversation. An expanded card stands over the conversation or
// beside it, and is built apart.
func (a *App) paneView(now pane) {
	if now.kind == paneBody || now.kind == paneInspection {
		return
	}
	a.bindEscape(a.panes.close)
	switch now.kind {
	case paneSettings:
		a.settings(now.page)
	case paneWorkspace:
		a.spaces.view(now.space)
	default:
		a.search.view()
	}
}

// windowWidth is how wide the window is.
func (a *App) windowWidth() float32 { return a.root.LayoutBounds().W }

// body builds what is under the header: the conversation with the dock
// under it, or the start of a new one. Both are the same three parts, so
// that the dock is one element that moves from the middle of a new
// conversation to the foot as the first message is sent. It stays made
// while Settings or the Context view shows in its place, so that the
// composer and the reader's place are as they were on the way back.
func (a *App) body() {
	basis := ui.AnimateTo(a.startHeight, foldMotion)
	ui.Column().Hidden(func() bool { return a.panes.shown() != paneBody && a.panes.shown() != paneInspection }).Style(s.Grow(1), s.MinHeight(0)).
		OnFileDrop(a.takeFiles).OnFileDragOver(a.handing.over.Set).Children(func() {
		over := ui.Column().Key("over-dock").Style(s.Grow(1), s.MinHeight(0), s.Basis(func() s.Length { return s.Px(basis.Get()) }))
		a.page.over = over
		over.Children(a.pages)
		a.compose.dock()
		a.compose.underDock()
	})
}

// bindEscape keeps dismissing a popup from also acting on the window behind it.
func (a *App) bindEscape(action func()) {
	c := ui.Current()
	a.prefs.keys[shortcutEscape].bind(func() {
		// [CONTRACT] Holding Escape through menu dismissal must not close a pane or stop a Run.
		if !c.ShortcutRepeated() {
			action()
		}
	})
}

// talks reports whether the conversation is in reach: alone, or beside a page
// whose edge was dragged. A binding that calls it follows both.
func (a *App) talks() bool { return a.panes.shown() == paneBody || a.edge.beside() }

// shortcuts takes a conversation key only while it has something to do,
// so that it reaches what else would take it.
func (a *App) shortcuts() {
	ui.Show(func() bool { return a.talks() && a.convs.current() != nil }, func() {
		a.prefs.keys[shortcutJumpToEnd].bind(a.jumpToEnd)
	})
	ui.Show(a.findable, func() { a.prefs.keys[shortcutFind].bind(a.findHere) })
	ui.Show(func() bool { return a.inAgent() && a.talks() }, func() { a.prefs.keys[shortcutBack].bind(a.leaveAgent) })
	ui.Show(func() bool { return a.finding() && a.unpaneled() }, func() { a.bindEscape(a.find.close) })
	ui.Show(func() bool { return a.draft.goesBack() && a.unpaneled() && !a.finding() }, func() { a.bindEscape(a.draft.stayHere) })
	ui.Show(func() bool { return a.stoppable() && !a.finding() }, func() { a.bindEscape(a.abort) })
	ui.Show(func() bool { return a.stoppable() && !a.convs.locked() }, func() { a.prefs.keys[shortcutInterrupt].bind(func() { a.send(contract.MessageInterrupt) }) })
}

// finding says the find field is open in the conversation. Escape closes it
// first, also while the composer has the focus.
func (a *App) finding() bool { return a.find.open.Get() && a.convs.current() != nil }

// stoppable says there is a Run to stop or to interrupt: one is in flight in
// the open conversation, with no panel open and no earlier message picked.
func (a *App) stoppable() bool {
	return a.convs.running() && a.unpaneled() && !a.draft.goesBack()
}

// unpaneled says the conversation shows with no panel open that Escape
// closes first.
func (a *App) unpaneled() bool {
	return a.panes.shown() == paneBody && !a.composerPanelOpen()
}

// composerPanelOpen says a panel of the composer shows: the models, the
// efforts, the ways to send or the places to work in.
func (a *App) composerPanelOpen() bool {
	return a.picker.modelOpen.Get() || a.picker.effortOpen.Get() || a.compose.sendOpen.Get() || a.spaces.pickOpen.Get()
}

// ToggleSidebar shows or hides the sidebar. While the window is too
// narrow for it, the choice lasts until the window has room again.
func (a *App) ToggleSidebar() {
	a.showWindow()
	a.room.toggleSidebar()
}

// ToggleOverview shows or hides the Overview pane.
func (a *App) ToggleOverview() {
	a.showWindow()
	if ui.Untrack(a.room.overviewSeen) {
		a.room.closeOverview()
		return
	}
	a.room.openOverview()
}

// ToggleSettings shows the Settings view, or goes back to the conversation.
func (a *App) ToggleSettings() {
	if a.panes.now.Peek().kind == paneSettings {
		a.showWindow()
		a.panes.close()
		return
	}
	a.openSettings(a.panes.page)
}

// openSettings shows a page of Settings, and asks the Daemon anew for what they
// show.
func (a *App) openSettings(page settingsPage) {
	a.showWindow()
	a.panes.showPage(page)
	a.reload()
}
