package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// noRegistry is the Registry of a Harness that is given none: a workspace has
// neither rules nor skills, and a request keeps the instruction it came with.
type noRegistry struct{}

var _ Registry = noRegistry{}

func (noRegistry) Pin(models.SessionID, string) (*registry.Snapshot, func(), error) {
	return nil, func() {}, nil
}
func (noRegistry) Held(models.SessionID) *registry.Snapshot   { return nil }
func (noRegistry) Current(string) (*registry.Snapshot, error) { return &registry.Snapshot{}, nil }
func (noRegistry) ContextBuilder() core.ContextBuilder        { return nil }
func (noRegistry) Forget(models.SessionID)                    {}

// versions are the workspace binding, folder instructions, rule files (by
// path), active always-on atomic rules (by key), and skills (by name) that a
// Run is given, each with a short version that changes with its text. A Session
// keeps those of its last Run in its metadata, so any Daemon sees what changed.
type versions struct {
	Scope       string            `json:"scope,omitempty"`
	Workspace   string            `json:"workspace,omitempty"`
	Folders     string            `json:"folders,omitempty"`
	ContextHash string            `json:"context_hash,omitempty"`
	Rules       map[string]string `json:"rules,omitempty"`
	AtomicRules map[string]string `json:"atomic_rules,omitempty"`
	PathRules   map[string]string `json:"path_rules,omitempty"`
	Skills      map[string]string `json:"skills,omitempty"`
	Scenarios   string            `json:"scenarios,omitempty"`
}

// runConfig is the configuration that the Run of a Session holds: the Snapshot
// of its workspace, which is nil for a Session that none is known of, and the
// scenarios of a Session that can spawn.
type runConfig struct {
	*registry.Snapshot

	versions versions
	// scenarios is the block of the scenarios, and context the whole text a
	// Session is told: that of the Snapshot, and the block.
	scenarios, context wording.Text
}

// configOf is the configuration the Run of a Session holds.
func (h *Harness) configOf(id string) (runConfig, error) {
	snap := h.cfg.Registry.Held(models.SessionID(id))
	if snap == nil {
		return runConfig{}, nil
	}
	config := runConfig{Snapshot: snap, context: snap.WorkspaceContext, versions: versions{
		Scope: snap.Workspace, Workspace: snap.WorkspaceVersion, Folders: snap.FolderVersion, ContextHash: snap.Hash,
		Rules: snap.InstructionVersions, AtomicRules: snap.RuleVersions, PathRules: snap.PathRuleVersions, Skills: snap.SkillVersions,
	}}
	if len(config.context) == 0 {
		return config, nil
	}
	if off, err := h.SubagentsDisabled(models.SessionID(id)); off || err != nil {
		return config, err
	}
	config.scenarios = renderScenarios(h.scenarios())
	sum := sha256.Sum256([]byte(config.scenarios.String()))
	config.versions.Scenarios = hex.EncodeToString(sum[:scenarioVersionBytes])
	config.context = wording.Join("\n", config.context, config.scenarios)
	return config, nil
}

// scenarioVersionBytes is how much of the block's SHA-256 its version keeps.
const scenarioVersionBytes = 6

// instructions is the file of instructions at path.
func (c runConfig) instructions(path string) registry.InstructionsFile {
	i := slices.IndexFunc(c.InstructionFiles, func(f registry.InstructionsFile) bool { return f.Path == path })
	if i < 0 {
		return registry.InstructionsFile{}
	}
	return c.InstructionFiles[i]
}

// rule is the rule of a key.
func (c runConfig) rule(key string) rules.Rule {
	i := slices.IndexFunc(c.Rules, func(r rules.Rule) bool { return r.Key == key })
	if i < 0 {
		return rules.Rule{}
	}
	return c.Rules[i].Clone()
}

// skillDescription is what the skill of a name says it is for.
func (c runConfig) skillDescription(name string) string {
	i := slices.IndexFunc(c.Skills, func(s registry.Skill) bool { return s.Name == name })
	if i < 0 {
		return ""
	}
	return c.Skills[i].Description
}

// listConfig adds to a Catalog the rules and skills that a new Run in its
// workspace would carry, and what is wrong with the person's files.
func (h *Harness) listConfig(catalog *contract.Catalog) {
	snap, err := h.cfg.Registry.Current(catalog.Workspace)
	if err != nil {
		catalog.Problems = append(catalog.Problems, problem.Of("", err))
		return
	}
	for _, file := range snap.InstructionFiles {
		catalog.Rules = append(catalog.Rules, contract.RuleInfo{Layer: string(file.Layer), Path: file.Path, Bytes: int(file.Bytes)})
	}
	for _, s := range snap.Skills {
		catalog.Skills = append(catalog.Skills, contract.SkillInfo{Name: s.Name, Description: s.Description, Layer: string(s.Layer), Path: s.Path, Bytes: int(s.Bytes)})
	}
	catalog.Problems = append(catalog.Problems, snap.Problems...)
}
