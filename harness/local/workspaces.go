package local

import (
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/workspaces"
)

// namedWith tells the registry which workspace paths are named Workspaces,
// and what each binds.
func namedWith(store *workspaces.Store) func(string) (*registry.Named, error) {
	return func(dir string) (*registry.Named, error) {
		w, ok := store.Find(dir)
		if !ok || w.Unknown != nil {
			return nil, w.Unknown
		}
		named := &registry.Named{Name: w.Name, Home: store.Home(), Problems: w.Problems}
		for _, f := range w.Folders {
			named.Folders = append(named.Folders, registry.NamedFolder{Dir: f.Dir, Missing: f.Missing})
		}
		return named, nil
	}
}

// foldersWith tells the sandbox which folders, besides the workspace, a
// command's changes are named in: those a named Workspace binds.
func foldersWith(store *workspaces.Store) func(string) []string {
	return func(dir string) []string {
		w, ok := store.Find(dir)
		if !ok {
			return nil
		}
		return boundDirs(w)
	}
}

// boundDirs returns the folders w binds.
func boundDirs(w workspaces.Workspace) []string {
	dirs := make([]string, len(w.Folders))
	for i, f := range w.Folders {
		dirs[i] = f.Dir
	}
	return dirs
}
