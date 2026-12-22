package window

import "github.com/jinhuang712/gotato/harness/contract"

// showsWorkspace says the Workspace view shows. A binding that calls it
// follows the choice.
func (a *App) showsWorkspace() bool { return a.spaces.target.Get() != (wsTarget{}) }

// openWorkspace shows the view of the named Workspace id in the place of the
// conversation.
func (a *App) openWorkspace(id string) {
	a.showSpace(wsTarget{id: id}, nil)
	a.loadSpaceSkills()
	a.rules.problem.Set("")
	a.rules.refreshRules()
}

// openNewWorkspace shows the view of a Workspace that is yet to be made,
// with the folder the conversation works in, unless that is the home folder or
// another Workspace.
func (a *App) openNewWorkspace() {
	var folders []string
	dir := a.workspaceOf(a.conv())
	if _, named := a.spaceByDir(dir); dir != "" && dir != a.cfg.Home && !named {
		folders = []string{dir}
	}
	a.showSpace(wsTarget{draft: true}, folders)
}

// closeWorkspace closes the Workspace view.
func (a *App) closeWorkspace() { a.spaces.target.Set(wsTarget{}) }

// changeSpace sends a change of a Workspace. The list takes the Workspace the
// Daemon answers with, and a refusal is said beside part.
func (a *App) changeSpace(id string, change contract.ChangeWorkspace, part string) {
	if a.cfg.Backend == nil {
		return
	}
	a.spaces.edit.failed.Set(spaceFail{})
	go func() {
		w, err := a.cfg.Backend.ChangeWorkspace(a.ctx, id, change)
		a.cfg.Post(func() {
			if err != nil {
				a.spaces.edit.failed.Set(spaceFail{part, reasonOf(err)})
				return
			}
			a.replaceSpace(w)
			if change.Folders != nil {
				a.loadSpaceSkills()
				a.rules.refreshRules()
			}
		})
	}()
}
