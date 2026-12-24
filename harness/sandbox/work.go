package sandbox

import (
	"path/filepath"

	"github.com/jinhuang712/gotato/harness/internal/folder"
)

// work tells the files a person works on from those the Daemon keeps, by where
// a file lies. The file tools ask it of the file they worked on, and a command
// of all it changed.
type work struct {
	// bound is Config.Folders.
	bound func(workspace string) []string
	// kept are the folders of the Daemon, and unbound is the one in them that
	// it made for the Sessions without a workspace. All are real paths.
	kept    []string
	unbound string
}

func workOf(cfg Config) work {
	w := work{bound: cfg.Folders}
	for _, dir := range []string{cfg.DataDir, cfg.ScratchDir} {
		if dir != "" {
			w.kept = append(w.kept, folder.Real(dir))
		}
	}
	if cfg.DefaultWorkspace != "" {
		w.unbound = folder.Real(cfg.DefaultWorkspace)
	}
	return w
}

// folders are the folders a Session in ws works in, by their real paths: the
// workspace and the folders bound to it.
func (w work) folders(ws string) []string {
	folders := []string{folder.Real(ws)}
	if w.bound != nil {
		for _, dir := range w.bound(ws) {
			if abs, err := filepath.Abs(dir); err == nil {
				folders = append(folders, folder.Real(abs))
			}
		}
	}
	return folders
}

// leavesOut reports whether the file or folder at the real path is the
// Daemon's, for a Session that works in folders, which is asked for them only
// when it may be. The innermost folder around the path decides: a person may
// work in the home folder around the data directory, and in a folder inside it.
//
// [LIMITATION] the rules and skills of a home folder that is a workspace lie in the data directory too, so a change of one is not listed.
func (w work) leavesOut(path string, folders func() []string) bool {
	kept := innermost(w.kept, path)
	return kept > 0 && kept >= max(innermost(folders(), path), innermost([]string{w.unbound}, path))
}

// innermost is how long the path of the innermost of dirs around path is, or 0
// when none is around it.
func innermost(dirs []string, path string) int {
	longest := 0
	for _, dir := range dirs {
		if holds(dir, path) {
			longest = max(longest, len(dir))
		}
	}
	return longest
}
