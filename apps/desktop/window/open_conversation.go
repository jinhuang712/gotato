package window

// NewConversation opens an empty conversation. It is what the menu's New
// Conversation does.
func (a *App) NewConversation() { a.startNew() }

// OpenSession brings the Session requested by the CLI into view, even if
// the window was inspecting Context. Call it on the UI thread.
func (a *App) OpenSession(id string) {
	// What went wrong before the window opened is not read yet.
	problem := a.problem.Peek()
	a.open(id)
	a.problem.Set(problem)
}

// open shows the conversation of a Session and follows it.
func (a *App) open(id string) {
	a.panes.showOnly(paneBody)
	a.focusComposer()
	a.choose(id)
}

// choose makes a conversation the one the window shows, under Settings or
// whatever else is in its place, and follows it.
func (a *App) choose(id string) {
	a.problem.Set("")
	a.picker.pickedModel.Set("")
	a.picker.pickedEffort.Set("")
	if a.daemon.Backend != nil {
		a.convs.followNow(id)
	}
	a.convs.selected.Set(id)
}
