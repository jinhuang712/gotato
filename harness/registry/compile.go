package registry

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/harness/rules"
)

// compile makes the Snapshot of a workspace from its documents.
func (r *Registry) compile(workspace, stamp string, data WorkspaceData) *Snapshot {
	snap := &Snapshot{
		Workspace:   workspace,
		Instruction: r.baseInstruction(),
		Folders:     slices.Clone(data.Folders),
		Problems:    slices.Clone(data.Problems),
		workRoots:   workRootsOf(workspace, data.Named),
		stamp:       stamp,
	}
	snap.addInstructions(data)
	snap.addRules(data.Rules)
	snap.addSkills(data.Skills)
	snap.render(data.Named, r.cfg.DefaultWorkspace)
	snap.WorkspaceVersion = rules.VersionOf(snap.WorkspaceSection.String())
	snap.FolderVersion = rules.VersionOf(snap.FoldersText.String())
	encoded, _ := json.Marshal([]any{snap.Instruction, snap.WorkspaceContext.String()})
	sum := sha256.Sum256(encoded)
	snap.Hash = hex.EncodeToString(sum[:])
	return snap
}

func (r *Registry) baseInstruction() string {
	if r.cfg.BaseInstruction != "" {
		return r.cfg.BaseInstruction
	}
	return GlobalInstruction()
}

// workRootsOf are the folders that the globs of a rule count from.
func workRootsOf(workspace string, named *Named) []string {
	if named == nil {
		if workspace == "" {
			return nil
		}
		return []string{workspace}
	}
	var roots []string
	for _, f := range named.Folders {
		if !f.Missing && f.Dir != "" {
			roots = append(roots, f.Dir)
		}
	}
	return roots
}

// addInstructions takes the files of instructions, the Global ones first.
func (s *Snapshot) addInstructions(data WorkspaceData) {
	docs := slices.Clone(data.Instructions)
	slices.SortStableFunc(docs, func(a, b InstructionsDoc) int { return rules.CompareLayers(a.Layer, b.Layer) })
	s.InstructionVersions = map[string]string{}
	for _, d := range docs {
		text := strings.TrimRight(d.Text, "\n")
		// A file of nothing but white space adds no block to the instruction of a named Workspace.
		if data.Named != nil && strings.TrimSpace(text) == "" {
			continue
		}
		s.InstructionFiles = append(s.InstructionFiles, InstructionsFile{Layer: d.Layer, Path: d.Path, Bytes: int64(len(d.Text)), Text: text})
		s.InstructionVersions[d.Path] = rules.VersionOf(text)
	}
}

func (s *Snapshot) addRules(files []rules.File) {
	s.RuleVersions, s.PathRuleVersions = map[string]string{}, map[string]string{}
	for _, file := range files {
		rule, err := file.Rule()
		// [DATA-LOSS] a rule that cannot be read is named, so the person sees why it does not hold.
		if err != nil {
			s.Problems = append(s.Problems, file.Problem(err))
			continue
		}
		s.Rules = append(s.Rules, rule)
		switch {
		case !rule.Active():
		case rule.IsPathScoped():
			s.PathRuleVersions[rule.Key] = rule.Hash
		default:
			s.RuleVersions[rule.Key] = rule.Hash
		}
	}
	rules.Sort(s.Rules)
}

// addSkills takes the skills by name. Of two with one name that of the nearer
// layer wins, a bound folder's over the Workspace's over a Global one, and in one
// layer the first.
func (s *Snapshot) addSkills(docs []SkillDoc) {
	docs = slices.Clone(docs)
	slices.SortStableFunc(docs, func(a, b SkillDoc) int { return rules.CompareLayers(b.Layer, a.Layer) })
	s.SkillVersions = map[string]string{}
	for _, d := range docs {
		if err := d.check(); err != nil {
			s.Problems = append(s.Problems, problem.Of(d.Path, err))
			continue
		}
		if i := slices.IndexFunc(s.Skills, func(old Skill) bool { return old.Name == d.Name }); i >= 0 {
			if old := s.Skills[i]; old.Layer == d.Layer {
				s.Problems = append(s.Problems, contract.Problem{Path: d.Path, Why: fmt.Sprintf("a skill named %q is already at %s", d.Name, old.Path)})
			}
			continue
		}
		s.Skills = append(s.Skills, Skill{Name: d.Name, Description: d.Description, Layer: d.Layer, Path: d.Path,
			Bytes: cmp.Or(d.Bytes, int64(len(d.Body))), Body: d.Body})
		s.SkillVersions[d.Name] = rules.VersionOf(d.Description + "\n" + d.Body)
	}
	slices.SortFunc(s.Skills, func(a, b Skill) int { return cmp.Compare(a.Name, b.Name) })
}
