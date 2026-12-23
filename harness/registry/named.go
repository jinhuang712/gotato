package registry

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Named is a named Workspace as the registry reads it. A named Workspace is a
// directory like any workspace, with rules and skills of its own; it binds
// folders besides, whose rules and skills its Sessions carry too.
type Named struct {
	// Name is the name the person reads.
	Name string
	// Home is the person's home folder, where a file the person should find
	// goes when no folder is bound.
	Home string
	// Folders are the bound folders, in the order the person gave them.
	Folders []NamedFolder
	// Problems are what could not be read of the Workspace's own files.
	Problems []string
}

// NamedFolder is one folder a named Workspace binds.
type NamedFolder struct {
	// Dir is its absolute path.
	Dir string
	// Missing is true when it is not there now.
	Missing bool
}

// named is the Named of a workspace path, or nil when it is a plain folder.
func (r *Registry) named(workspace string) *Named {
	if r.cfg.Named == nil {
		return nil
	}
	n, ok := r.cfg.Named(workspace)
	if !ok {
		return nil
	}
	return &n
}

// addBound adds what the bound folders carry: each one's rules (AGENTS.md,
// else CLAUDE.md), its skills, and the rule files below it.
func (s *scan) addBound(n *Named) {
	s.problems = append(s.problems, n.Problems...)
	for _, f := range n.Folders {
		if f.Missing {
			continue
		}
		if !s.addFile(LayerFolder, filepath.Join(f.Dir, rulesFile), "") {
			s.addFile(LayerFolder, filepath.Join(f.Dir, fallbackFile), "")
		}
		s.addSkills(LayerFolder, filepath.Join(f.Dir, ".gotato", "skills"))
		s.addFolders(f.Dir, f.Dir)
	}
}

// fingerprint is what of a named Workspace the instruction depends on, for
// the stamp: its name, its folders and whether each is there, so a change of
// workspace.json or a disk that comes back counts at the next Run.
func (n *Named) fingerprint() string {
	if n == nil {
		return ""
	}
	return fmt.Sprintf("%+v", *n)
}

// workspaceSection is the block of a named Workspace: where the work is, where
// commands start, and what the directory dir is for.
func workspaceSection(dir string, n *Named) string {
	return contract.NamedPlace(n.Name, dir, workOf(n), contract.Inline(dir)+" holds only the Workspace's settings, which are "+
		contract.WorkspaceFile+" (its name and folders), "+rulesFile+" (its rules) and .gotato/skills (its skills). No file of the work belongs there. "+
		"Change the settings only when the person asks; a change counts from the person's next message.")
}

// workOf says where the work of a named Workspace is.
func workOf(n *Named) string {
	if len(n.Folders) == 0 {
		none := "No folder is bound to it."
		if n.Home != "" {
			none += " A file the person should find goes into their home folder, " + contract.Inline(n.Home) + "."
		}
		return none
	}
	lines := []string{"The work is in these folders:"}
	for _, f := range n.Folders {
		line := "- " + contract.Inline(f.Dir)
		if f.Missing {
			line += " (not there now)"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
