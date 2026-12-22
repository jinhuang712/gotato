package window

// pane is what shows under the header.
type pane int

const (
	// paneBody is the conversation with the dock under it.
	paneBody pane = iota
	// paneSettings is the Settings view.
	paneSettings
	// paneContext is the Context view.
	paneContext
	// paneWorkspace is the view of a named Workspace.
	paneWorkspace
	// paneSearch is the search of every conversation.
	paneSearch
)

// pane says what shows under the header. A binding that calls it follows
// the choice.
func (a *App) pane() pane {
	switch {
	case a.settingsShown.Get():
		return paneSettings
	case a.showsWorkspace():
		return paneWorkspace
	case a.search.shows():
		return paneSearch
	case a.showsContext():
		return paneContext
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
func (a *App) showOnly(keep pane) {
	if keep != paneContext {
		a.collapseInspection()
	}
	if keep != paneSettings {
		a.settingsShown.Set(false)
	}
	if keep != paneWorkspace {
		a.closeWorkspace()
	}
	if keep != paneSearch {
		a.search.close()
	}
}
