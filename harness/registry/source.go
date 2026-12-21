package registry

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/jinhuang712/gotato/harness/rules"
)

// RuleDoc is one external instruction file (AGENTS.md / CLAUDE.md) supplied by
// a custom Source.
type RuleDoc struct {
	Layer Layer
	Path  string
	Text  string
}

// AtomicRuleDoc is one Gotato-specific atomic rule document supplied by a
// custom Source. Content is parsed with rules.Parse using the same validation
// and defaults as local rule files.
type AtomicRuleDoc struct {
	Layer   rules.Layer
	Source  string
	Slug    string
	Path    string
	Content string
}

// SkillDoc is one skill supplied by a custom Source.
type SkillDoc struct {
	Name        string
	Description string
	Layer       Layer
	Path        string
	Body        string
}

// WorkspaceData holds the rules, atomic rules, skills, folders, and version
// stamp for one workspace returned by a custom Source.
type WorkspaceData struct {
	// Stamp changes whenever any rule, atomic rule, skill, folder, or workspace
	// metadata changes. When empty, Registry computes a content hash stamp.
	// Callers supplying Stamp must include atomic rule changes in it.
	Stamp       string
	Named       *Named
	Rules       []RuleDoc
	AtomicRules []AtomicRuleDoc
	Skills      []SkillDoc
	Folders     []string
	Problems    []string
}

// Source loads rules and skills for a workspace from an external store (such
// as a database) instead of the local filesystem.
type Source interface {
	Load(workspace string) (WorkspaceData, error)
}

func (r *Registry) currentFromSource(workspace string) (*Snapshot, error) {
	entry := r.entry(workspace)
	entry.build.Lock()
	defer entry.build.Unlock()
	data, err := r.cfg.Source.Load(workspace)
	if err != nil {
		r.dropEmptyWorkspace(workspace, entry)
		return nil, fmt.Errorf("registry: load workspace %q: %w", workspace, err)
	}
	base := r.baseInstruction()
	stamp := sourceStamp(workspace, base, data)
	if cur := entry.current.Load(); cur != nil && cur.stamp == stamp {
		r.recordWorkspace(workspace, entry)
		return cur, nil
	}
	snap := buildFromData(workspace, base, r.cfg.DefaultWorkspace, stamp, data)
	entry.current.Store(snap)
	r.recordWorkspace(workspace, entry)
	return snap, nil
}

func sourceStamp(workspace, baseInstruction string, data WorkspaceData) string {
	if data.Stamp != "" {
		return versionOf(baseInstruction) + "\x00" + data.Stamp
	}
	raw, _ := json.Marshal(struct {
		Workspace   string
		Base        string
		Named       string
		Rules       []RuleDoc
		AtomicRules []AtomicRuleDoc
		Skills      []SkillDoc
		Folders     []string
		Problems    []string
	}{workspace, baseInstruction, data.Named.fingerprint(), data.Rules, data.AtomicRules, data.Skills, data.Folders, data.Problems})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func buildFromData(workspace, baseInstruction, defaultWorkspace, stamp string, data WorkspaceData) *Snapshot {
	snap := &Snapshot{
		Workspace:     workspace,
		Folders:       slices.Clone(data.Folders),
		Problems:      slices.Clone(data.Problems),
		ruleTexts:     map[string]string{},
		bodies:        map[string]string{},
		stamp:         stamp,
		RuleVersions:  map[string]string{},
		SkillVersions: map[string]string{},
	}
	fileRules := addSourceRules(snap, data.Named, data.Rules)
	atomicRules, probs := parseSourceAtomicRules(data.AtomicRules)
	snap.Problems = append(snap.Problems, probs...)
	populateAtomicRules(snap, atomicRules)
	addSourceSkills(snap, data.Skills)
	finalizeSnapshot(snap, baseInstruction, renderInput{
		workspace:        workspace,
		defaultWorkspace: defaultWorkspace,
		named:            data.Named,
		fileRules:        fileRules,
		atomicRules:      snap.AtomicRules,
		folders:          snap.Folders,
		skills:           snap.Skills,
	})
	return snap
}

const (
	layerRankUnknown = iota
	layerRankGlobal
	layerRankWorkspace
	layerRankFolder
)

func layerRank(l Layer) int {
	switch l {
	case LayerGlobal:
		return layerRankGlobal
	case LayerWorkspace:
		return layerRankWorkspace
	case LayerFolder:
		return layerRankFolder
	default:
		return layerRankUnknown
	}
}

func addSourceRules(snap *Snapshot, named *Named, docs []RuleDoc) []ruleText {
	ordered := slices.Clone(docs)
	slices.SortStableFunc(ordered, func(a, b RuleDoc) int {
		return cmp.Compare(layerRank(a.Layer), layerRank(b.Layer))
	})
	var rules []ruleText
	for _, d := range ordered {
		text := strings.TrimRight(d.Text, "\n")
		if named != nil && strings.TrimSpace(text) == "" {
			continue
		}
		meta := Rule{Layer: d.Layer, Path: d.Path, Bytes: int64(len(d.Text))}
		rule := ruleText{Rule: meta, text: text}
		rules = append(rules, rule)
		snap.Rules = append(snap.Rules, rule.Rule)
		snap.ruleTexts[d.Path] = text
		snap.RuleVersions[d.Path] = versionOf(text)
	}
	return rules
}

func addSourceSkills(snap *Snapshot, docs []SkillDoc) {
	ordered := slices.Clone(docs)
	slices.SortStableFunc(ordered, func(a, b SkillDoc) int {
		return cmp.Compare(layerRank(a.Layer), layerRank(b.Layer))
	})
	byName := map[string]Skill{}
	for _, d := range ordered {
		if d.Name == "" || d.Description == "" {
			continue
		}
		if old, ok := byName[d.Name]; ok && old.Layer == d.Layer {
			snap.Problems = append(snap.Problems, fmt.Sprintf("%s: a skill named %q is already at %s", d.Path, d.Name, old.Path))
			continue
		}
		byName[d.Name] = Skill{
			Name:        d.Name,
			Description: d.Description,
			Layer:       d.Layer,
			Path:        d.Path,
			Bytes:       int64(len(d.Body)),
		}
		snap.bodies[d.Name] = d.Body
	}
	for _, skill := range byName {
		snap.Skills = append(snap.Skills, skill)
		snap.SkillVersions[skill.Name] = versionOf(skill.Description + "\n" + snap.bodies[skill.Name])
	}
	sort.Slice(snap.Skills, func(i, j int) bool { return snap.Skills[i].Name < snap.Skills[j].Name })
}
