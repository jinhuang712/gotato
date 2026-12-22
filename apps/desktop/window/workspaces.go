package window

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// wsTarget is what the Workspace view shows: the named Workspace of an ID,
// or one that is yet to be made. The zero wsTarget is no view.
type wsTarget struct {
	id    string
	draft bool
}

// spaceState is what the window knows of the named Workspaces: the list the
// Daemon gave, the view that shows one, and what the person typed into it.
type spaceState struct {
	// list is the Daemon's list, by name. heard says the Daemon answered at
	// least once, and gen counts the changes the window made to the list
	// itself, so that an answer that was asked for before one is dropped.
	list  *ui.Signal[contract.WorkspaceList]
	heard bool
	gen   int
	// target is what the view shows, skills the skills of the shown
	// Workspace and of its folders, and edit what the person is doing in
	// the view.
	target *ui.Signal[wsTarget]
	skills *ui.Signal[[]contract.SkillInfo]
	edit   spaceEdit
	// rules holds the text of the rules the person typed, by Workspace ID,
	// for as long as the window lives, so that no text is lost with a view.
	rules map[string]*rulesDraft
	// making says a Workspace is being made, which the Daemon has not
	// answered.
	making bool
	// pickOpen says the panel that picks where the conversation works shows.
	pickOpen *ui.Signal[bool]
}

// newSpaceState returns the state of a window that knows no Workspace.
func newSpaceState() spaceState {
	return spaceState{
		list:   ui.NewSignalFunc(contract.WorkspaceList{}, nil),
		target: ui.NewSignal(wsTarget{}),
		skills: ui.NewSignalFunc([]contract.SkillInfo(nil), slices.Equal[[]contract.SkillInfo]),
		edit:   newSpaceEdit(), rules: map[string]*rulesDraft{}, pickOpen: ui.NewSignal(false),
	}
}

// reloadWorkspaces asks the Daemon for its list of named Workspaces. A Daemon
// that cannot answer leaves the list as it is.
func (a *App) reloadWorkspaces() {
	gen := a.spaces.gen
	go func() {
		list, err := a.cfg.Backend.Workspaces(a.ctx)
		a.cfg.Post(func() {
			if err == nil && gen == a.spaces.gen {
				a.setSpaces(list)
				a.loadSpaceSkills()
				a.refreshRules()
			}
		})
	}()
}

// setSpaces takes the list of Workspaces the Daemon gave. The rules of each
// follow the file unless the person has typed what is not saved, and the
// view of a Workspace that is gone closes.
func (a *App) setSpaces(list contract.WorkspaceList) {
	a.spaces.heard = true
	a.spaces.list.Set(list)
	for _, w := range list.Workspaces {
		if d := a.spaces.rules[w.ID]; d != nil {
			d.read(w.Rules)
		}
	}
	t := a.spaces.target.Peek()
	if _, ok := a.spaceByID(t.id); t.id != "" && !ok {
		a.closeWorkspace()
	}
}

// replaceSpace puts a Workspace the Daemon answered with in the list, in
// place of the one of its ID, or by its name when the list had none.
func (a *App) replaceSpace(w contract.WorkspaceInfo) {
	list := a.spaces.list.Peek()
	list.Workspaces = slices.Clone(list.Workspaces)
	if i := slices.IndexFunc(list.Workspaces, func(o contract.WorkspaceInfo) bool { return o.ID == w.ID }); i >= 0 {
		list.Workspaces[i] = w
	} else {
		list.Workspaces = append(list.Workspaces, w)
		slices.SortStableFunc(list.Workspaces, func(x, y contract.WorkspaceInfo) int {
			return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		})
	}
	a.spaces.gen++
	a.setSpaces(list)
}

// dropSpace takes a Workspace out of the list.
func (a *App) dropSpace(id string) {
	list := a.spaces.list.Peek()
	list.Workspaces = slices.DeleteFunc(slices.Clone(list.Workspaces), func(w contract.WorkspaceInfo) bool { return w.ID == id })
	a.spaces.gen++
	delete(a.spaces.rules, id)
	a.setSpaces(list)
}

// spaceByID finds a named Workspace by its ID. A binding that calls it
// follows the list.
func (a *App) spaceByID(id string) (contract.WorkspaceInfo, bool) {
	for _, w := range a.spaces.list.Get().Workspaces {
		if w.ID == id {
			return w, true
		}
	}
	return contract.WorkspaceInfo{}, false
}

// spaceByDir finds the named Workspace whose directory is dir. A binding that
// calls it follows the list.
func (a *App) spaceByDir(dir string) (contract.WorkspaceInfo, bool) {
	if dir == "" {
		return contract.WorkspaceInfo{}, false
	}
	for _, w := range a.spaces.list.Get().Workspaces {
		if w.Dir == dir {
			return w, true
		}
	}
	return contract.WorkspaceInfo{}, false
}

// expand writes a path of a Workspace's folder in full: "~/" is the home
// folder.
func (a *App) expand(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(a.cfg.Home, rest)
	}
	return path
}

// showsWorkspace says the Workspace view shows. A binding that calls it
// follows the choice.
func (a *App) showsWorkspace() bool { return a.spaces.target.Get() != (wsTarget{}) }

// openWorkspace shows the view of the named Workspace id in the place of the
// conversation.
func (a *App) openWorkspace(id string) {
	a.showSpace(wsTarget{id: id}, nil)
	a.loadSpaceSkills()
	a.rules.problem.Set("")
	a.refreshRules()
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

// showSpace opens the Workspace view on target with nothing else showing in
// the conversation's place, and with what the person did in an earlier view
// forgotten.
func (a *App) showSpace(target wsTarget, folders []string) {
	a.settingsShown.Set(false)
	a.collapseInspection()
	a.closeSearch()
	a.spaces.edit.reset(folders)
	a.spaces.skills.Set(nil)
	a.spaces.target.Set(target)
}

// closeWorkspace closes the Workspace view.
func (a *App) closeWorkspace() { a.spaces.target.Set(wsTarget{}) }

// loadSpaceSkills asks for the skills of the shown Workspace and of its
// folders, without the global ones.
func (a *App) loadSpaceSkills() {
	t := a.spaces.target.Peek()
	w, ok := a.spaceByID(t.id)
	if !ok || a.cfg.Backend == nil {
		return
	}
	go func() {
		catalog, err := a.cfg.Backend.Catalog(a.ctx, w.Dir)
		a.cfg.Post(func() {
			if err == nil && a.spaces.target.Peek() == t {
				a.spaces.skills.Set(slices.DeleteFunc(slices.Clone(catalog.Skills), func(s contract.SkillInfo) bool { return s.Layer == layerGlobal }))
			}
		})
	}()
}

// The layers of the rules and skills that every folder shares, and that a
// Workspace has of its own.
const (
	layerGlobal    = "global"
	layerWorkspace = "workspace"
)

// reasonOf is the Daemon's reason for a refusal, as it says it without its
// prefix, and with a capital.
func reasonOf(err error) string {
	text := err.Error()
	var e *client.Error
	if errors.As(err, &e) && e.Message != "" {
		text = e.Message
	}
	text = strings.TrimPrefix(text, "workspaces: ")
	for i, r := range text {
		return string(unicode.ToUpper(r)) + text[i+len(string(r)):]
	}
	return text
}

// spaceFail is the last change of the view the Daemon refused, and the part
// of the view it was a change of, which says its reason beside it.
type spaceFail struct{ part, text string }

// The parts of the Workspace view a refusal is said beside.
const (
	partName    = "name"
	partFolders = "folders"
	partDelete  = "delete"
	partCreate  = "create"
)

// spaceEdit is what the person is doing in the view: the name they edit, the
// folders of a Workspace not yet made, whether Delete waits for its second
// step, and the last refusal. A view takes it as it opens.
type spaceEdit struct {
	naming  *ui.Signal[bool]
	name    *ui.Signal[string]
	fresh   bool
	folders *ui.Signal[[]string]
	confirm *ui.Signal[bool]
	failed  *ui.Signal[spaceFail]
}

// newSpaceEdit returns the state of a view with nothing in it.
func newSpaceEdit() spaceEdit {
	return spaceEdit{
		naming: ui.NewSignal(false), name: ui.NewSignal(""),
		folders: ui.NewSignalFunc([]string(nil), slices.Equal[[]string]),
		confirm: ui.NewSignal(false), failed: ui.NewSignal(spaceFail{}),
	}
}

// reset empties the state for a view that opens, with folders in the list of
// a Workspace not yet made.
func (e *spaceEdit) reset(folders []string) {
	e.naming.Set(false)
	e.name.Set("")
	e.fresh = false
	e.folders.Set(folders)
	e.confirm.Set(false)
	e.failed.Set(spaceFail{})
}

// failedAt is what the Daemon refused of part, or "".
func (e *spaceEdit) failedAt(part string) string {
	if f := e.failed.Get(); f.part == part {
		return f.text
	}
	return ""
}
