package workspaces

import (
	"path/filepath"
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/problem"
)

// List answers GET RouteWorkspaces: every Workspace by name, with what could
// not be read of it. A Store with no configuration directory has none.
func (s *Store) List() contract.WorkspaceList {
	found, problems := s.Scan()
	list := contract.WorkspaceList{Workspaces: make([]contract.WorkspaceInfo, len(found)), Problems: problems}
	for i, w := range found {
		list.Workspaces[i] = readInfo(w)
	}
	return list
}

// info is the Workspace of an ID as the routes answer it.
func (s *Store) info(id string) (contract.WorkspaceInfo, error) {
	w, err := s.Get(id)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	return readInfo(w), nil
}

// readInfo is w as the routes answer it, with the text of its rules.
func readInfo(w Workspace) contract.WorkspaceInfo {
	info := contract.WorkspaceInfo{
		ID: w.ID, Name: w.Name, Dir: w.Dir,
		Folders:  make([]contract.WorkspaceFolder, len(w.Folders)),
		Problems: w.Problems,
	}
	for i, f := range w.Folders {
		info.Folders[i] = contract.WorkspaceFolder{Path: f.Path, Dir: f.Dir, Missing: f.Missing}
	}
	rules, err := readRules(w.Dir)
	info.Rules = rules
	if err != nil {
		info.Problems = append(slices.Clip(info.Problems), problem.Of(filepath.Join(w.Dir, rulesFile), err))
	}
	return info
}
