package registry

import (
	"sync/atomic"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/harness/wording"
)

// InstructionsFile is one file of instructions a Session is given whole, such as
// an AGENTS.md.
type InstructionsFile struct {
	Layer rules.Layer
	Path  string
	// Bytes is the file's size.
	Bytes int64
	// Text is what it says, without the line breaks at its end.
	Text string
}

// Skill is one skill the model may load.
type Skill struct {
	Name        string
	Description string
	Layer       rules.Layer
	// Path is the path of its SKILL.md.
	Path string
	// Bytes is the size of its SKILL.md.
	Bytes int64
	// Body is what the model reads when it loads the skill.
	Body string
}

// Snapshot is the compiled configuration of one workspace. It does not change
// after it is built: a Run that pinned it reads the same instruction and the
// same skill bodies to its end, whatever happens to the documents.
type Snapshot struct {
	// Workspace is the workspace as the Registry was asked for it.
	Workspace string
	// Instruction is the static global system instruction shared across all
	// workspaces and Sessions.
	Instruction string
	// WorkspaceSection is the rendered <workspace>...</workspace> block for
	// this workspace.
	WorkspaceSection wording.Text
	// FoldersText is the rendered <folder_instructions>...</folder_instructions>
	// block, or empty when no folder below has instructions.
	FoldersText wording.Text
	// SkillsText is the rendered <skills>...</skills> block, or empty when no
	// skills are available.
	SkillsText wording.Text
	// WorkspaceContext is the full append-only Session context snapshot
	// (<workspace>, <instructions>, <user_rules>, <folder_instructions>, and
	// <skills>).
	WorkspaceContext wording.Text
	// InstructionFiles are the files of instructions, Global first.
	InstructionFiles []InstructionsFile
	// Rules are all rules, off and on, for some files and for all, in the order
	// of rules.Compare. They belong to the Snapshot, and a reader changes none.
	Rules []rules.Rule
	// Folders are the paths of files of instructions in folders below: relative
	// to the workspace, and absolute for those below a folder a named Workspace
	// binds.
	Folders []string
	// Skills are the skills listed in the instruction, sorted by name.
	Skills []Skill
	// WorkspaceVersion and FolderVersion change when WorkspaceSection or
	// FoldersText changes.
	WorkspaceVersion, FolderVersion string
	// InstructionVersions (by path), RuleVersions (of the rules that always
	// hold, by key), PathRuleVersions (of those for some files, by key), and
	// SkillVersions (by name) change with the text the model reads.
	InstructionVersions, RuleVersions, PathRuleVersions, SkillVersions map[string]string
	// Problems are what could not be read, or was left out.
	Problems []contract.Problem
	// Hash is the hex SHA-256 of Instruction and WorkspaceContext.
	Hash string

	workRoots []string
	stamp     string
	readers   atomic.Int64
}

// Readers is how many Runs hold the snapshot.
func (s *Snapshot) Readers() int { return int(s.readers.Load()) }

// MatchPathRules returns the active rules for some files that hold for the file
// at path, in the order of rules.Compare. The path is the real one, by which a
// Tool names what it worked on, and so are those of the folders.
func (s *Snapshot) MatchPathRules(path string) []rules.Rule {
	var matched []rules.Rule
	for _, r := range s.Rules {
		if rules.MatchPathInRoots(r, s.workRoots, path) {
			matched = append(matched, r.Clone())
		}
	}
	return matched
}
