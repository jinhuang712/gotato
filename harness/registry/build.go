package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// frontMatterFence opens and closes the front matter of a SKILL.md.
const frontMatterFence = "---"

// ruleText is a rule and the text the instruction carries for it.
type ruleText struct {
	Rule

	text string
}

// build reads the files a scan found and compiles them into a Snapshot.
func build(workspace, baseInstruction, defaultWorkspace string, sc *scan) *Snapshot {
	snap := &Snapshot{
		Workspace: workspace, Folders: sc.folders,
		ruleTexts: map[string]string{}, bodies: map[string]string{}, stamp: sc.stamp(),
		RuleVersions: map[string]string{}, SkillVersions: map[string]string{},
	}
	snap.Problems = append(snap.Problems, sc.problems...)
	var rules []ruleText
	for _, f := range sc.rules {
		rule, err := readRule(f)
		// [DATA-LOSS] a rule file that cannot be read is named in Problems and left out.
		if err != nil {
			snap.Problems = append(snap.Problems, err.Error())
			continue
		}
		// A rule file of nothing but white space adds no block to the instruction of a named Workspace.
		if sc.named != nil && strings.TrimSpace(rule.text) == "" {
			continue
		}
		rules = append(rules, rule)
		snap.Rules = append(snap.Rules, rule.Rule)
		snap.ruleTexts[rule.Path] = rule.text
		snap.RuleVersions[rule.Path] = versionOf(rule.text)
	}
	snap.addSkills(sc.skills)
	populateAtomicRules(snap, sc.atomicRules)
	finalizeSnapshot(snap, baseInstruction, renderInput{
		workspace:        workspace,
		defaultWorkspace: defaultWorkspace,
		named:            sc.named,
		fileRules:        rules,
		atomicRules:      snap.AtomicRules,
		folders:          snap.Folders,
		skills:           snap.Skills,
	})
	return snap
}

func finalizeSnapshot(snap *Snapshot, baseInstruction string, in renderInput) {
	snap.Instruction = baseInstruction
	snap.workRoots = workRootsOf(in.workspace, in.named)
	out := render(in)
	snap.WorkspaceSection = out.wsSection
	snap.AlwaysOnRulesText = out.alwaysOnText
	snap.FoldersText = out.foldersText
	snap.SkillsText = out.skillsText
	snap.WorkspaceContext = out.wsContext
	snap.Blocks = out.blocks
	snap.WorkspaceVersion = versionOf(snap.WorkspaceSection)
	snap.FolderVersion = versionOf(snap.FoldersText)
	encoded, _ := json.Marshal([]any{snap.Instruction, snap.WorkspaceContext})
	sum := sha256.Sum256(encoded)
	snap.Hash = hex.EncodeToString(sum[:])
}

func workRootsOf(workspace string, named *Named) []string {
	if named != nil {
		roots := make([]string, 0, len(named.Folders))
		for _, f := range named.Folders {
			if !f.Missing && f.Dir != "" {
				roots = append(roots, f.Dir)
			}
		}
		return roots
	}
	if workspace != "" {
		return []string{workspace}
	}
	return nil
}

// versionBytes is how much of a text's SHA-256 its version keeps.
const versionBytes = 6

// versionOf is a short version of text, which changes when text does.
func versionOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:versionBytes])
}

// readRule reads a rule file in full.
func readRule(f found) (ruleText, error) {
	data, err := os.ReadFile(f.path)
	if err != nil {
		return ruleText{}, fmt.Errorf("%s: %w", f.path, err)
	}
	var rule ruleText
	rule.Layer, rule.Path, rule.Bytes = f.layer, f.path, int64(len(data))
	rule.text = strings.TrimRight(string(data), "\n")
	return rule, nil
}

// addSkills reads the skills, skips those with no description, lets the skill
// of a later layer win over one of the same name, a bound folder's over the
// Workspace's over a Global one, and sorts them.
func (s *Snapshot) addSkills(files []found) {
	byName := map[string]Skill{}
	for _, f := range files {
		data, err := os.ReadFile(f.path)
		// [DATA-LOSS] a skill that cannot be read is named in Problems and left out.
		if err != nil {
			s.Problems = append(s.Problems, fmt.Sprintf("%s: %v", f.path, err))
			continue
		}
		name, description, body := parseSkill(string(data))
		if name == "" {
			name = f.name
		}
		if description == "" {
			continue
		}
		if old, ok := byName[name]; ok && old.Layer == f.layer {
			s.Problems = append(s.Problems, fmt.Sprintf("%s: a skill named %q is already at %s", f.path, name, old.Path))
			continue
		}
		byName[name] = Skill{Name: name, Description: description, Layer: f.layer, Path: f.path, Bytes: f.size}
		s.bodies[name] = body
	}
	for _, skill := range byName {
		s.Skills = append(s.Skills, skill)
		s.SkillVersions[skill.Name] = versionOf(skill.Description + "\n" + s.bodies[skill.Name])
	}
	sort.Slice(s.Skills, func(i, j int) bool { return s.Skills[i].Name < s.Skills[j].Name })
}

// parseSkill reads the name and description from a SKILL.md's front matter
// and returns the body after it. A file with no closed front matter has no
// name or description.
func parseSkill(content string) (name, description, body string) {
	lines := strings.SplitAfter(content, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != frontMatterFence {
		return "", "", content
	}
	for i := 1; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == frontMatterFence {
			body = strings.TrimLeft(strings.Join(lines[i+1:], ""), "\r\n")
			return name, description, body
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "name":
			name = unquote(strings.TrimSpace(value))
		case "description":
			description = unquote(strings.TrimSpace(value))
		}
	}
	return "", "", content
}

// unquote strips one pair of matching quotes around a value.
func unquote(value string) string {
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		return value[1 : len(value)-1]
	}
	return value
}
