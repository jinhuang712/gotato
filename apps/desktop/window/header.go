package window

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// header builds the bar over the conversation: the sidebar's toggle, the
// title, and the Overview's toggle. The window is dragged by it. It keeps
// clear of the window's controls while the sidebar is hidden.
func (a *App) header(bar ui.Reader[ui.TitleBar]) {
	controls := ui.AnimateTo(func() float32 {
		if !a.room.sideShown() {
			return bar.Get().Left
		}
		return 0
	}, foldMotion)
	ui.Row().Key("header").DragWindow().Style(s.Height(headerHeight), s.NoShrink(true), s.Gap(gapTight), s.Dynamic(func() s.Attr {
		return s.Padding(0, headerPad, 0, headerPad+controls.Get())
	})).Children(func() {
		ui.Show(func() bool { return a.inAgent() && a.talks() }, a.backButton, func() {
			iconButton("toggle-sidebar", iconSidebar, "Toggle sidebar").OnClick(a.ToggleSidebar)
		})
		a.headerTitle()
		ui.Show(a.talks, func() {
			ui.DynamicOn(a.convs.currentID, func(id string) {
				if cv := a.convs.byID[id]; cv != nil {
					a.headerMenu(cv)
				}
			})
		})
		ui.Show(a.panes.on(paneBody), func() {
			iconButton("toggle-overview", iconOverview, "Toggle Overview").OnClick(a.ToggleOverview)
		})
	})
}

// headerTitle builds the title in the header, or the field it is renamed
// in, and under it the folder the conversation works in. That of a sub-agent
// says whose it is.
func (a *App) headerTitle() {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Start)).Children(func() {
		ui.DynamicOn(func() agentDoor {
			if !a.talks() {
				return agentDoor{}
			}
			return a.convs.door()
		}, func(door agentDoor) {
			if (door == agentDoor{}) {
				a.conversationTitle()
				return
			}
			a.agentTitle(door)
		})
	})
}

func (a *App) conversationTitle() {
	ui.Show(func() bool {
		return a.rename.on(renameTarget{id: a.convs.selected.Get(), inHeader: true}) && a.panes.shown() != paneSettings
	}, func() {
		a.rename.field().Style(s.FontWeight(weightMedium), s.LineHeight(titleLine), s.Width(s.Fill))
	}, func() {
		ui.Text(a.title).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.LineHeight(titleLine), s.SingleLine(true), s.MaxWidth(s.Fill))
	})
	ui.Show(func() bool { return a.talks() && a.convs.current() != nil }, a.headerFolder)
}

// headerFolder builds the folder of the open conversation. A click opens the
// panel that picks another.
func (a *App) headerFolder() {
	b := ui.ButtonBase().Key("folder")
	b.Style(s.FontSize(sizeUnder), s.LineHeight(titleLine), s.TextColor(colors.muted), s.MaxWidth(s.Fill), s.Radius(radiusControl), s.Padding(1, gapTight), s.Margin(0, 0, 0, -gapTight),
		s.When(a.spaces.pickOpen, s.Background(colors.fill)), ground)
	b.Children(func() {
		ui.Row().Style(s.Gap(headerIconGap), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(a.spaces.currentMark, func(mark symbol) {
				if mark.svg != nil {
					mark.draw(headerIcon)
				}
			})
			ui.Text(a.folder).Style(s.SingleLine(true), s.MinWidth(0))
		})
	})
	tellPlace(b, a.folder)
	a.spaces.placePanel(b, ui.SideBottom)
}

// folder writes the folder of the open conversation, or of a new one: the
// name of its Workspace, when it works in one.
func (a *App) folder() string {
	dir := a.here()
	if w, ok := a.spaces.places().byDir(dir); ok {
		return w.Name
	}
	return cmp.Or(brief(a.short(dir)), noFolder)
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

// title is what the header names: the open conversation, or the view of a
// Workspace or of the search. It is empty while Settings show, whose page has a
// title of its own, and for a conversation with no message yet. A binding that
// calls it follows what it reads.
func (a *App) title() string {
	switch a.panes.shown() {
	case paneSettings:
		return ""
	case paneWorkspace:
		return "Workspace"
	case paneSearch:
		return "Search"
	}
	return a.nameOf(a.convs.selected.Get())
}
