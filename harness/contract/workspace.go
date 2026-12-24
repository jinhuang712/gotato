package contract

// The names a named Workspace is kept under. A named Workspace is a directory
// directly under WorkspacesDir of the configuration directory, which holds
// WorkspaceFile, its rules in AGENTS.md and its skills in .gotato/skills, as
// any folder a Session works in does.
const (
	// WorkspacesDir is the directory of the configuration directory that holds
	// the named Workspaces, one directory each.
	WorkspacesDir = "workspaces"
	// WorkspaceFile is the file that makes a directory a named Workspace: its
	// name and the folders it binds.
	WorkspaceFile = "workspace.json"
	// WorkspaceRemovedFile is what WorkspaceFile is renamed to when the
	// Workspace is removed. The directory is then a plain folder.
	WorkspaceRemovedFile = "workspace.removed.json"
)

// The names of what a person writes for the Agent in a folder.
const (
	// InstructionsFile is a file of instructions, which the Agent of a Session
	// in its folder is given whole.
	InstructionsFile = "AGENTS.md"
	// FolderSettingsDir is the hidden directory of a folder that holds what is
	// Gotato's alone: its rules and its skills.
	FolderSettingsDir = ".gotato"
	// RulesDir is the directory that holds the rules, one file each.
	RulesDir = "rules"
	// SkillsDir is the directory that holds the skills, one directory each.
	SkillsDir = "skills"
)

// WorkspaceFolder is one folder a Workspace binds.
type WorkspaceFolder struct {
	// Path is the folder as the person or the Agent wrote it: absolute, or
	// starting with "~/" for the home folder.
	Path string `json:"path"`
	// Dir is its real path, by which its rules and the Sessions in it go.
	Dir string `json:"dir"`
	// Missing is true when the folder is not there now, such as one on a disk
	// that is not plugged in. It stays in the list.
	Missing bool `json:"missing,omitempty"`
}

// WorkspaceInfo is one named Workspace.
type WorkspaceInfo struct {
	// ID is the name of its directory. It never changes: the Sessions of the
	// Workspace hold the path.
	ID string `json:"id"`
	// Name is the name the person reads, which a rename changes.
	Name string `json:"name"`
	// Dir is the directory of the Workspace, which a Session works in. Its
	// rules and skills are those of any folder: the Catalog of Dir lists them
	// with their sizes.
	Dir     string            `json:"dir"`
	Folders []WorkspaceFolder `json:"folders"`
	// Rules is the text of its AGENTS.md; empty when it has none.
	Rules string `json:"rules"`
	// Problems are the files of the Workspace that could not be read, and
	// what is wrong in them.
	Problems []Problem `json:"problems,omitempty"`
}

// WorkspaceList is the answer of GET RouteWorkspaces, by name.
type WorkspaceList struct {
	Workspaces []WorkspaceInfo `json:"workspaces"`
	// Problems are what keeps the list itself from being read.
	Problems []Problem `json:"problems,omitempty"`
}

// NewWorkspace is the body of POST RouteWorkspaces.
type NewWorkspace struct {
	Name    string   `json:"name"`
	Folders []string `json:"folders,omitempty"`
}

// ChangeWorkspace is the body of POST RouteWorkspace. Each part is changed
// only when it is given.
type ChangeWorkspace struct {
	// Name renames the Workspace, and leaves its directory as it is.
	Name *string `json:"name,omitempty"`
	// AddFolder binds a folder more, absolute or starting with "~/". One that
	// is bound already stays as it is. The Agent changes the list too, so a
	// change says what it adds or takes away and never the whole list.
	AddFolder string `json:"add_folder,omitempty"`
	// RemoveFolder binds a folder no longer, and leaves the folder itself
	// alone. One that is not bound changes nothing.
	RemoveFolder string `json:"remove_folder,omitempty"`
	// Rules replaces the text of AGENTS.md.
	Rules *ChangeRules `json:"rules,omitempty"`
}

// ChangeRules is a change of the rules of a Workspace. The Agent changes the
// file too, so the change says what text it started from.
type ChangeRules struct {
	// From is the text the change started from. The change is refused as a
	// conflict when the file says something else by now.
	From string `json:"from"`
	// Text is the new text; empty removes the file.
	Text string `json:"text"`
}
