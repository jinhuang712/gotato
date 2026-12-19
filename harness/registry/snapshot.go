package registry

import (
	"fmt"
	"sync/atomic"

	"github.com/jinhuang712/gotato/core"
)

// Layer is where a rule file or a skill comes from.
type Layer string

const (
	// LayerGlobal is the Global directory, shared by every workspace.
	LayerGlobal Layer = "global"
	// LayerWorkspace is the Session's workspace.
	LayerWorkspace Layer = "workspace"
	// LayerFolder is a subdirectory of the workspace, or a folder a named
	// Workspace binds.
	LayerFolder Layer = "folder"
)

// Rule is one rule file the instruction carries.
type Rule struct {
	Layer Layer
	// Path is the file's absolute path.
	Path string
	// Bytes is the file's size.
	Bytes int64
}

// Skill is one skill the model may load.
type Skill struct {
	Name        string
	Description string
	Layer       Layer
	// Path is the absolute path of its SKILL.md.
	Path string
	// Bytes is the size of its SKILL.md.
	Bytes int64
}

// Snapshot is the compiled configuration of one workspace. It does not change
// after it is built: a Run that pinned it reads the same instruction and the
// same skill bodies to its end, whatever happens to the files.
type Snapshot struct {
	// Workspace is the workspace's absolute path.
	Workspace string
	// Instruction is the static global system instruction shared across all
	// workspaces and Sessions.
	Instruction string
	// WorkspaceSection is the rendered <workspace>...</workspace> block for
	// this workspace.
	WorkspaceSection string
	// FoldersText is the rendered <folder_instructions>...</folder_instructions>
	// block, or empty when no subfolder rules exist.
	FoldersText string
	// WorkspaceContext is the full append-only Session context snapshot
	// (<workspace>, <instructions>, <folder_instructions>, and <skills>).
	WorkspaceContext string
	// Blocks are the tagged rule, folder-instruction, and skill blocks of this
	// workspace.
	Blocks []core.ContextBlock
	// Rules are the rule files in the instruction, Global first.
	Rules []Rule
	// Folders are the paths of Folder rule files: relative to the workspace,
	// and absolute for those below a folder a named Workspace binds.
	Folders []string
	// Skills are the skills listed in the instruction, sorted by name.
	Skills []Skill
	// WorkspaceVersion and FolderVersion change when WorkspaceSection or
	// FoldersText changes.
	WorkspaceVersion, FolderVersion string
	// RuleVersions, by path, and SkillVersions, by name, change with the
	// text the model reads of each rule file and each skill.
	RuleVersions, SkillVersions map[string]string
	// Problems are the files and directories that could not be read.
	Problems []string
	// Hash is the hex SHA-256 of Instruction and WorkspaceContext.
	Hash string

	ruleTexts map[string]string
	bodies    map[string]string
	stamp     string
	readers   atomic.Int64
}

// Readers is how many Runs hold the snapshot.
func (s *Snapshot) Readers() int { return int(s.readers.Load()) }

// RuleBody returns the trimmed text of the rule file at path as it stood when
// the snapshot was built.
func (s *Snapshot) RuleBody(path string) (string, bool) {
	body, ok := s.ruleTexts[path]
	return body, ok
}

// Skill is the skill of a name.
func (s *Snapshot) Skill(name string) (Skill, bool) {
	for _, skill := range s.Skills {
		if skill.Name == name {
			return skill, true
		}
	}
	return Skill{}, false
}

// SkillBody is a skill's SKILL.md without its front matter, as it was when
// the snapshot was built.
func (s *Snapshot) SkillBody(name string) (string, error) {
	body, ok := s.bodies[name]
	if !ok {
		return "", fmt.Errorf("registry: no skill named %q", name)
	}
	return body, nil
}
