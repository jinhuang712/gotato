package window

import (
	"slices"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// workIn makes a conversation work in dir, or in no folder when dir is "". With
// cv nil it is the place of the next conversation.
func (a *App) workIn(cv *conversation, dir string) {
	switch {
	case cv != nil:
		a.move(cv, dir)
	case dir != a.workspace.Peek():
		a.workspace.Set(dir)
		if a.cfg.Backend != nil {
			a.reload()
		}
	}
}

// move makes a conversation work in dir from its next message on. The window
// shows the place at once, and says so when the Daemon refuses it.
func (a *App) move(cv *conversation, dir string) {
	if a.cfg.Backend == nil || dir == a.workspaceOf(cv) {
		return
	}
	cv.problem.Set("")
	a.placeSession(cv.id, dir)
	// [CONCURRENCY] a message sent right after a pick waits for the Daemon's answer, so its Run goes in the folder picked.
	cv.inOrder(func() {
		_, err := a.cfg.Backend.SetSessionWorkspace(a.ctx, cv.id, contract.SetSessionWorkspace{Workspace: dir, Detach: dir == ""})
		if err == nil {
			return
		}
		a.cfg.Post(func() {
			cv.problem.Set(notMoved(err))
			a.reloadSessions()
		})
	})
}

// notMoved says why a conversation still works where it did.
func notMoved(err error) string {
	if client.IsCode(err, string(models.CodeBusy)) {
		return "The folder did not change, since a task runs. Pick it again once the task ends."
	}
	return "The folder did not change. " + sentence(reasonOf(err))
}

// placeSession shows a conversation in dir, in the header and in the sidebar.
func (a *App) placeSession(id, dir string) {
	sessions := slices.Clone(a.sessions.Peek())
	if i := slices.IndexFunc(sessions, func(s contract.SessionInfo) bool { return s.ID == id }); i >= 0 {
		sessions[i].Workspace = dir
		a.sessions.Set(sessions)
	}
}

// pickWorkspace lets the person choose the folder the conversation works in
// with the system's dialog.
func (a *App) pickWorkspace() {
	if a.cfg.PickFolder == nil {
		return
	}
	cv := a.conv()
	from := a.workspaceOf(cv)
	go func() {
		if dir, ok := a.cfg.PickFolder(from); ok {
			a.cfg.Post(func() { a.workIn(cv, dir) })
		}
	}()
}
