package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// header builds the bar over the conversation: the sidebar's toggle, the
// title, and the Overview's toggle. The window is dragged by it. It keeps
// clear of the window's controls while the sidebar is hidden.
func (a *App) header(bar ui.Reader[ui.TitleBar]) {
	clear := ui.AnimateTo(func() float32 {
		if a.sidebarHidden.Get() {
			return bar.Get().Left
		}
		return 0
	}, foldMotion)
	ui.Row().Key("header").DragWindow().Style(s.Height(headerHeight), s.NoShrink(true), s.Gap(gapTight), s.Dynamic(func() s.Attr {
		return s.Padding(0, headerPad, 0, headerPad+clear.Get())
	})).Children(func() {
		a.iconButton("toggle-sidebar", iconSidebar, "Toggle sidebar").OnClick(a.ToggleSidebar)
		a.headerTitle()
		ui.Show(func() bool { return a.pane() == paneBody }, func() {
			ui.DynamicOn(a.convID, func(id string) {
				if cv := a.convs[id]; cv != nil {
					a.headerMenu(cv)
				}
			})
			a.iconButton("toggle-overview", iconOverview, "Toggle Overview").OnClick(a.ToggleOverview)
		})
	})
}

// headerTitle builds the title in the header, or the field it is renamed
// in, and under it the folder the conversation works in.
func (a *App) headerTitle() {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Start)).Children(func() {
		ui.Show(func() bool { return a.renaming(a.selected.Get(), true) && !a.settingsShown.Get() }, func() {
			a.renameField().Style(s.FontWeight(s.Weight(weightMedium)), s.LineHeight(titleLine), s.Width(s.Fill))
		}, func() {
			ui.Text(a.title).Style(s.FontSize(sizeUI), s.FontWeight(s.Weight(weightMedium)), s.LineHeight(titleLine), s.SingleLine(true), s.MaxWidth(s.Fill))
		})
		ui.Show(func() bool { return a.pane() == paneBody && a.conv() != nil }, a.headerFolder)
	})
}

// headerFolder builds the folder of the open conversation, which no longer
// changes. A click shows it in Finder.
func (a *App) headerFolder() {
	b := ui.ButtonBase().Key("folder").Tooltip("The folder this conversation works in")
	b.Style(s.FontSize(sizeFolder), s.LineHeight(titleLine), s.TextColor(a.look.muted), s.MaxWidth(s.Fill), s.Hover(s.TextColor(a.look.text2)))
	b.Children(func() {
		ui.Row().Style(s.Gap(headerIconGap), s.Align(s.Center)).Children(func() {
			ui.Show(a.inSpace, func() {
				ui.Icon(iconWorkspace).Style(s.Width(headerIcon), s.Height(headerIcon), s.NoShrink(true))
			})
			ui.Text(a.folder).Style(s.SingleLine(true), s.MinWidth(0))
		})
	})
	b.OnClick(func() {
		dir := a.workspaceOf(a.conv())
		if w, ok := a.spaceByDir(dir); ok {
			a.openWorkspace(w.ID)
			return
		}
		// [SECURITY] opening a folder that is an app would run it, so the folder is shown and not opened.
		if a.cfg.Reveal != nil {
			a.cfg.Reveal(dir)
		}
	})
}

// folder writes the folder of the open conversation, or of a new one: the
// name of its Workspace, when it works in one.
func (a *App) folder() string {
	dir := a.workspaceOf(a.conv())
	if w, ok := a.spaceByDir(dir); ok {
		return w.Name
	}
	return brief(a.short(dir))
}

// headerIcon is the size of the Workspace's icon in the line under the title,
// and headerIconGap the room between it and the name.
const (
	headerIcon    = 12
	headerIconGap = 4
)

// headerPad is the room at each end of the header, and titleLine the height of
// its two lines as a multiple of their text.
const (
	headerPad = 10
	titleLine = 1.25
)

// title is the title of the open conversation, or of the Settings view. A
// conversation with no message yet has none. A binding that calls it
// follows what it reads.
func (a *App) title() string {
	if a.settingsShown.Get() {
		return "Settings"
	}
	if a.showsWorkspace() {
		return "Workspace"
	}
	if a.showsSearch() {
		return "Search"
	}
	if a.showsContext() {
		return "Context"
	}
	if s, ok := a.session(a.selected.Get()); ok {
		return s.Title
	}
	return ""
}
