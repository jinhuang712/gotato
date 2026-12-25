package registry

import (
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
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
	Problems []contract.Problem
}

// NamedFolder is one folder a named Workspace binds.
type NamedFolder struct {
	// Dir is its real path, by which a Tool names the files in it.
	Dir string
	// Missing is true when it is not there now.
	Missing bool
}

// aboutNamed says of a named Workspace where the work is, where commands start,
// and what the directory dir is for.
func aboutNamed(dir string, n *Named) string {
	dir = wording.Inline(dir)
	return workOf(n) + "\nCommands start in " + dir + ", so name files by absolute paths. " +
		dir + " holds only the Workspace's settings, which are " +
		contract.WorkspaceFile + " (its name and folders), " + contract.InstructionsFile + " (its rules) and " +
		contract.FolderSettingsDir + "/" + contract.SkillsDir + " (its skills). No file of the work belongs there. " +
		"Change the settings only when the person asks; a change counts from the person's next message."
}

// workOf says where the work of a named Workspace is.
func workOf(n *Named) string {
	if len(n.Folders) == 0 {
		none := "No folder is bound to it."
		if n.Home != "" {
			none += " A file the person should find goes into their home folder, " + wording.Inline(n.Home) + "."
		}
		return none
	}
	lines := []string{"The work is in these folders:"}
	for _, f := range n.Folders {
		line := "- " + wording.Inline(f.Dir)
		if f.Missing {
			line += " (not there now)"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
