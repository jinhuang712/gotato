package window

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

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
	a *App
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
func newSpaceState(a *App) spaceState {
	return spaceState{
		a:      a,
		list:   ui.NewSignalFunc(contract.WorkspaceList{}, nil),
		target: ui.NewSignal(wsTarget{}),
		skills: ui.NewSignalFunc([]contract.SkillInfo(nil), slices.Equal[[]contract.SkillInfo]),
		edit:   newSpaceEdit(), rules: map[string]*rulesDraft{}, pickOpen: ui.NewSignal(false),
	}
}

// reload asks the Daemon for its list of named Workspaces. A Daemon
// that cannot answer leaves the list as it is.
func (s *spaceState) reload() {
	gen := s.gen
	ask(s.a.daemon, s.a.daemon.Workspaces, func(list contract.WorkspaceList, err error) {
		if err == nil && gen == s.gen {
			s.set(list)
			s.loadSkills()
			s.a.rules.refreshRules()
		}
	})
}

// set takes the list of Workspaces the Daemon gave. The rules of each
// follow the file unless the person has typed what is not saved, and the
// view of a Workspace that is gone closes.
func (s *spaceState) set(list contract.WorkspaceList) {
	s.heard = true
	s.list.Set(list)
	for _, w := range list.Workspaces {
		if d := s.rules[w.ID]; d != nil {
			d.read(w.Rules)
		}
	}
	t := s.target.Peek()
	if _, ok := s.byID(t.id); t.id != "" && !ok {
		s.close()
	}
}

// replace puts a Workspace the Daemon answered with in the list, in
// place of the one of its ID, or by its name when the list had none.
func (s *spaceState) replace(w contract.WorkspaceInfo) {
	list := s.list.Peek()
	list.Workspaces = slices.Clone(list.Workspaces)
	if i := slices.IndexFunc(list.Workspaces, func(o contract.WorkspaceInfo) bool { return o.ID == w.ID }); i >= 0 {
		list.Workspaces[i] = w
	} else {
		list.Workspaces = append(list.Workspaces, w)
		slices.SortStableFunc(list.Workspaces, func(x, y contract.WorkspaceInfo) int {
			return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		})
	}
	s.gen++
	s.set(list)
}

// drop takes a Workspace out of the list.
func (s *spaceState) drop(id string) {
	list := s.list.Peek()
	list.Workspaces = slices.DeleteFunc(slices.Clone(list.Workspaces), func(w contract.WorkspaceInfo) bool { return w.ID == id })
	s.gen++
	delete(s.rules, id)
	s.set(list)
}

// byID finds a named Workspace by its ID. A binding that calls it
// follows the list.
func (s *spaceState) byID(id string) (contract.WorkspaceInfo, bool) {
	for _, w := range s.list.Get().Workspaces {
		if w.ID == id {
			return w, true
		}
	}
	return contract.WorkspaceInfo{}, false
}

// byDir finds the named Workspace whose directory is dir. A binding that
// calls it follows the list.
func (s *spaceState) byDir(dir string) (contract.WorkspaceInfo, bool) {
	if dir == "" {
		return contract.WorkspaceInfo{}, false
	}
	for _, w := range s.list.Get().Workspaces {
		if w.Dir == dir {
			return w, true
		}
	}
	return contract.WorkspaceInfo{}, false
}

// show opens the Workspace view on target with nothing else showing in
// the conversation's place, and with what the person did in an earlier view
// forgotten.
func (s *spaceState) show(target wsTarget, folders []string) {
	s.a.panes.showOnly(paneWorkspace)
	s.edit.reset(folders)
	s.skills.Set(nil)
	s.target.Set(target)
}

// loadSkills asks for the skills of the shown Workspace and of its
// folders, without the global ones.
func (s *spaceState) loadSkills() {
	t := s.target.Peek()
	w, ok := s.byID(t.id)
	if !ok || s.a.daemon.Backend == nil {
		return
	}
	ask(s.a.daemon, func(ctx context.Context) (contract.Catalog, error) {
		return s.a.daemon.Catalog(ctx, w.Dir)
	}, func(catalog contract.Catalog, err error) {
		if err == nil && s.target.Peek() == t {
			s.skills.Set(slices.DeleteFunc(slices.Clone(catalog.Skills), func(sk contract.SkillInfo) bool { return sk.Layer == layerGlobal }))
		}
	})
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
