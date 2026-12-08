package registry

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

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

// inline is text that can stand on one line of the instruction: a line
// break or another control character becomes a space, and the angle brackets
// become entities, so no name or path can end the block or start a line.
//
// [SECURITY] a name or a path is the person's, or the Agent's, text in an instruction the model obeys.
func inline(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case unicode.IsControl(r) || r == ' ' || r == ' ':
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// workspaceSection is the <workspace> block of a named Workspace: where the
// work is, where commands start, and what the directory is for.
func workspaceSection(dir string, n *Named) string {
	var b strings.Builder
	b.WriteString("<workspace>\nWorkspace: " + inline(n.Name) + "\n")
	if len(n.Folders) == 0 {
		b.WriteString("No folder is bound to it.")
		if n.Home != "" {
			b.WriteString(" A file the person should find goes into their home folder, " + inline(n.Home) + ".")
		}
		b.WriteString("\n")
	} else {
		b.WriteString("The work is in these folders:\n")
		for _, f := range n.Folders {
			b.WriteString("- " + inline(f.Dir))
			if f.Missing {
				b.WriteString(" (not there now)")
			}
			b.WriteString("\n")
		}
	}
	d := inline(dir)
	b.WriteString("Commands start in " + d + ", so name files by absolute paths. " + d + " holds only the Workspace's settings, which are " +
		contract.WorkspaceFile + " (its name and folders), " + rulesFile + " (its rules) and .gotato/skills (its skills). No file of the work belongs there. " +
		"Change the settings only when the person asks; a change counts from the person's next message.\n</workspace>")
	return b.String()
}
