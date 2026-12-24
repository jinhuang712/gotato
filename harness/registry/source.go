package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
)

// InstructionsDoc is one file of instructions, such as an AGENTS.md, which a
// Session is given whole.
type InstructionsDoc struct {
	Layer rules.Layer
	Path  string
	Text  string
}

// SkillDoc is one skill.
type SkillDoc struct {
	Name        string
	Description string
	Layer       rules.Layer
	Path        string
	Body        string
	// Bytes is the size of the document the skill was read from. Zero is that
	// of Body.
	Bytes int64
}

// WorkspaceData describes one workspace by its documents. Their order says
// which of two in one layer comes first, or wins when they have one name.
type WorkspaceData struct {
	// Stamp changes whenever anything else here does. When it is empty the
	// Registry takes a hash of the documents.
	Stamp string
	// Named is the named Workspace the workspace is, nil for a plain folder.
	Named        *Named
	Instructions []InstructionsDoc
	Rules        []rules.File
	Skills       []SkillDoc
	// Folders are the paths of the files of instructions in folders below,
	// which the model reads itself before it works there.
	Folders []string
	// Problems are what could not be read.
	Problems []contract.Problem
}

// Source describes the workspaces a Registry compiles.
type Source interface {
	Load(workspace string) (WorkspaceData, error)
}

// stamp is Stamp, or a hash of everything else.
func (d *WorkspaceData) stamp() string {
	if d.Stamp != "" {
		return d.Stamp
	}
	raw, _ := json.Marshal(d)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
