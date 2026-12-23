package window

import (
	"context"
	"slices"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// workIn makes a conversation work in dir, or in no folder when dir is "". With
// cv nil it is the place of the next conversation.
func (s *spaceState) workIn(cv *conversation, dir string) {
	switch {
	case cv != nil:
		s.move(cv, dir)
	case dir != s.a.workspace.Peek():
		s.a.workspace.Set(dir)
		s.a.reload()
	}
}

// move makes a conversation work in dir from its next message on. The window
// shows the place at once, and says so when the Daemon refuses it.
func (s *spaceState) move(cv *conversation, dir string) {
	if dir == s.a.workspaceOf(cv) {
		return
	}
	cv.problem.Set("")
	s.placeSession(cv.id, dir)
	// [CONCURRENCY] a message sent right after a pick waits for the Daemon's answer, so its Run goes in the folder picked.
	turn := cv.takeTurn()
	tell(s.a.daemon, func(daemon Backend, ctx context.Context) error {
		defer turn()()
		_, err := daemon.SetSessionWorkspace(ctx, cv.id, contract.SetSessionWorkspace{Workspace: dir, Detach: dir == ""})
		return err
	}, func(err error) {
		if err != nil {
			cv.problem.Set(notMoved(err))
			s.a.reloadSessions()
		}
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
func (s *spaceState) placeSession(id, dir string) {
	sessions := slices.Clone(s.a.convs.sessions.Peek())
	if i := slices.IndexFunc(sessions, func(info contract.SessionInfo) bool { return info.ID == id }); i >= 0 {
		sessions[i].Workspace = dir
		s.a.convs.sessions.Set(sessions)
	}
}

// pickFolder lets the person choose the folder the conversation works in
// with the system's dialog.
func (s *spaceState) pickFolder() {
	if s.a.cfg.PickFolder == nil {
		return
	}
	cv := s.a.convs.current()
	from := s.a.workspaceOf(cv)
	go func() {
		if dir, ok := s.a.cfg.PickFolder(from); ok {
			s.a.daemon.post(func() { s.workIn(cv, dir) })
		}
	}()
}
