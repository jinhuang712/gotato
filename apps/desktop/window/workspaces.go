package window

import (
	"cmp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// spaceState is what the window knows of the named Workspaces: the list the
// Daemon gave, the view that shows one, and what the person typed into it.
type spaceState struct {
	a *App
	// list is the Daemon's list, by name.
	list *mirror[contract.WorkspaceList]
	// page is the open Workspace view, and nil while it is closed.
	page *ui.Signal[*spacePage]
	// rules holds the text of the rules the person typed, by Workspace ID,
	// for as long as the window lives, so that no text is lost with a view.
	rules map[string]*rulesDraft
	// pickOpen says the panel that picks where the conversation works shows.
	pickOpen *ui.Signal[bool]
}

// newSpaceState returns the state of a window that knows no Workspace.
func newSpaceState(a *App) *spaceState {
	s := &spaceState{
		a: a, page: ui.NewSignal[*spacePage](nil),
		rules: map[string]*rulesDraft{}, pickOpen: ui.NewSignal(false),
	}
	s.list = newMirror(a.daemon, always(Backend.Workspaces), s.answered)
	return s
}

// answered follows an answer about the list.
func (s *spaceState) answered(err error) {
	// [LIMITATION] a list that could not be read stays as it was, and is asked for again with the next notice.
	if err != nil {
		return
	}
	s.followList()
	if p := s.page.Peek(); p != nil {
		s.loadSkills(p)
	}
	s.a.rules.refreshRules()
}

// followList brings what the window keeps of each Workspace up to the list. The
// rules follow the file unless the person has typed what is not saved, and the
// view of a Workspace that is gone closes.
func (s *spaceState) followList() {
	for _, w := range s.list.Peek().Workspaces {
		if d := s.rules[w.ID]; d != nil {
			d.read(w.Rules)
		}
	}
	if p := s.page.Peek(); p != nil && p.id != "" {
		if _, ok := s.byID(p.id); !ok {
			s.close()
		}
	}
}

// replace puts a Workspace the Daemon answered with in the list, in
// place of the one of its ID, or by its name when the list had none.
func (s *spaceState) replace(w contract.WorkspaceInfo) {
	s.list.learn(func(list contract.WorkspaceList) contract.WorkspaceList {
		list.Workspaces = slices.Clone(list.Workspaces)
		if i := slices.IndexFunc(list.Workspaces, func(o contract.WorkspaceInfo) bool { return o.ID == w.ID }); i >= 0 {
			list.Workspaces[i] = w
			return list
		}
		list.Workspaces = append(list.Workspaces, w)
		slices.SortStableFunc(list.Workspaces, func(x, y contract.WorkspaceInfo) int {
			return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		})
		return list
	})
	s.followList()
}

// drop takes a Workspace out of the list.
func (s *spaceState) drop(id string) {
	delete(s.rules, id)
	s.list.learn(func(list contract.WorkspaceList) contract.WorkspaceList {
		list.Workspaces = slices.DeleteFunc(slices.Clone(list.Workspaces), func(w contract.WorkspaceInfo) bool { return w.ID == id })
		return list
	})
	s.followList()
}

// byID finds a named Workspace by its ID. A binding that calls it
// follows the list.
func (s *spaceState) byID(id string) (contract.WorkspaceInfo, bool) {
	return s.first(func(w contract.WorkspaceInfo) bool { return w.ID == id })
}

// first finds the first named Workspace that is asked for.
func (s *spaceState) first(is func(contract.WorkspaceInfo) bool) (contract.WorkspaceInfo, bool) {
	all := s.list.Get().Workspaces
	if i := slices.IndexFunc(all, is); i >= 0 {
		return all[i], true
	}
	return contract.WorkspaceInfo{}, false
}

// byDir finds the named Workspace whose directory is dir. A binding that
// calls it follows the list.
func (s *spaceState) byDir(dir string) (contract.WorkspaceInfo, bool) {
	return s.first(func(w contract.WorkspaceInfo) bool { return dir != "" && w.Dir == dir })
}

// The layers of the rules and skills that every folder shares, and that a
// Workspace has of its own.
const (
	layerGlobal    = "global"
	layerWorkspace = "workspace"
)

// givenRulesOf reports whether a conversation is given the rules of folder: it
// works in that very folder, or in a named Workspace that binds it. A folder
// under another is not given the rules of the one over it.
func (s *spaceState) givenRulesOf(cv *conversation, folder string) bool {
	info, _ := s.a.convs.session(cv.id)
	if info.Workspace == "" || folder == "" {
		return false
	}
	space, _ := s.byDir(info.Workspace)
	return info.Workspace == folder || slices.ContainsFunc(space.Folders, func(f contract.WorkspaceFolder) bool { return s.expand(f.Path) == folder })
}

// reach is what a rule holds for: the files of its globs, or everything, in
// every project or in the folder it belongs to.
func (s *spaceState) reach(layer string, paths []string, folder string) string {
	files := filesOf(paths)
	switch {
	case layer != contract.RuleScopeGlobal:
		return cmp.Or(files, "everything") + " in " + s.placeNameOf(folder)
	case files == "":
		return "every project"
	}
	return files + " in every project"
}
