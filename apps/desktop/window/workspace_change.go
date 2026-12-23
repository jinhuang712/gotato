package window

import (
	"context"

	"github.com/jinhuang712/gotato/harness/contract"
)

// shows says the Workspace view shows. A binding that calls it
// follows the choice.
func (s *spaceState) shows() bool { return s.target.Get() != (wsTarget{}) }

// open shows the view of the named Workspace id in the place of the
// conversation.
func (s *spaceState) open(id string) {
	s.show(wsTarget{id: id}, nil)
	s.loadSkills()
	s.a.rules.problem.Set("")
	s.a.rules.refreshRules()
}

// openNew shows the view of a Workspace that is yet to be made,
// with the folder the conversation works in, unless that is the home folder or
// another Workspace.
func (s *spaceState) openNew() {
	var folders []string
	dir := s.a.workspaceOf(s.a.convs.current())
	if _, named := s.byDir(dir); dir != "" && dir != s.a.cfg.Home && !named {
		folders = []string{dir}
	}
	s.show(wsTarget{draft: true}, folders)
}

// close closes the Workspace view.
func (s *spaceState) close() { s.target.Set(wsTarget{}) }

// change sends a change of a Workspace. The list takes the Workspace the
// Daemon answers with, and a refusal is said beside part.
func (s *spaceState) change(id string, change contract.ChangeWorkspace, part string) {
	if s.a.daemon.Backend == nil {
		return
	}
	s.edit.failed.Set(spaceFail{})
	ask(s.a.daemon, func(ctx context.Context) (contract.WorkspaceInfo, error) {
		return s.a.daemon.ChangeWorkspace(ctx, id, change)
	}, func(w contract.WorkspaceInfo, err error) {
		if err != nil {
			s.edit.failed.Set(spaceFail{part, reasonOf(err)})
			return
		}
		s.replace(w)
		if change.Folders != nil {
			s.loadSkills()
			s.a.rules.refreshRules()
		}
	})
}
