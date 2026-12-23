package window

import "github.com/egoist/mygo/ui"

// pane is what shows under the header.
type pane int

const (
	// paneBody is the conversation with the dock under it.
	paneBody pane = iota
	// paneSettings is the Settings view.
	paneSettings
	// paneInspection is the expanded view of a card.
	paneInspection
	// paneWorkspace is the view of a named Workspace.
	paneWorkspace
	// paneSearch is the search of every conversation.
	paneSearch
)

// panes is what shows under the header: the conversation, or one of the panes
// in its place. A named Workspace and the search each keep themselves whether
// their pane is open.
type panes struct {
	// settingsShown says the Settings view is open, and settingsPage which of
	// its pages.
	settingsShown *ui.Signal[bool]
	settingsPage  *ui.Signal[int]
	// inspection holds the expanded card and any selected timeline entry.
	inspection *ui.Signal[inspectionTarget]
	convs      *conversations
	spaces     *spaceState
	search     *searching
}

// newPanes returns the panes with every one in the conversation's place
// closed.
func newPanes(convs *conversations, spaces *spaceState, search *searching) *panes {
	return &panes{
		settingsShown: ui.NewSignal(false),
		settingsPage:  ui.NewSignal(0),
		inspection:    ui.NewSignal(inspectionTarget{}),
		convs:         convs,
		spaces:        spaces,
		search:        search,
	}
}

// shown says what shows under the header. A binding that calls it follows
// the choice.
func (p *panes) shown() pane {
	switch {
	case p.settingsShown.Get():
		return paneSettings
	case p.spaces.shows():
		return paneWorkspace
	case p.search.shows():
		return paneSearch
	case p.showsInspection():
		return paneInspection
	}
	return paneBody
}

// showOnly closes every pane in the conversation's place but keep, and with
// paneBody all of them. It does not open keep, since only the caller knows
// what that shows, and leaves it as it is when it is open already.
//
// It closes panes and nothing else: the text and the results of the search
// stay, and so do the page of Settings, the rules typed into a Workspace, the
// Overview beside the conversation and the find field over it.
func (p *panes) showOnly(keep pane) {
	if keep != paneInspection {
		p.collapseInspection()
	}
	if keep != paneSettings {
		p.settingsShown.Set(false)
	}
	if keep != paneWorkspace {
		p.spaces.close()
	}
	if keep != paneSearch {
		p.search.close()
	}
}

// openModels shows the Models page of Settings.
func (p *panes) openModels() {
	p.settingsPage.Set(pageModels)
	p.settingsShown.Set(true)
}
