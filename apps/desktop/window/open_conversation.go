package window

import "github.com/egoist/mygo/ui"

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
	a.draft.focus()
	a.choose(id)
}

// choose makes a conversation the one the window shows, under Settings or
// whatever else is in its place, and follows it.
func (a *App) choose(id string) {
	a.problem.Set("")
	a.picker.pickedModel.Set("")
	a.picker.pickedEffort.Set("")
	a.convs.followNow(id)
	a.convs.selected.Set(id)
}

// standpoint is where the person stands in the window: what shows under the
// header, and the conversation, or which of the new ones.
type standpoint struct {
	pane         pane
	conversation string
	started      int
}

// stands is where the person stands now. An answer moves only a person who
// still stands where they asked.
func (a *App) stands() standpoint {
	return standpoint{ui.Untrack(a.panes.shown), a.convs.selected.Peek(), a.started.Peek()}
}
