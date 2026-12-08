package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode/utf8"
)

// maxRuleBytes is how much of one rule file the instruction carries.
const maxRuleBytes = 64 << 10

// frontMatterFence opens and closes the front matter of a SKILL.md.
const frontMatterFence = "---"

// ruleText is a rule and the text the instruction carries for it.
type ruleText struct {
	Rule
	text string
}

// build reads the files a scan found and compiles them into a Snapshot.
func build(workspace string, sc *scan) *Snapshot {
	snap := &Snapshot{
		Workspace: workspace, Folders: sc.folders, bodies: map[string]string{}, stamp: sc.stamp(),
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
		snap.RuleVersions[rule.Path] = versionOf(rule.text)
	}
	snap.addSkills(sc.skills)
	snap.Instruction, snap.Blocks = render(workspace, sc.named, rules, snap.Folders, snap.Skills)
	encoded, _ := json.Marshal([]any{snap.Instruction, snap.Blocks})
	sum := sha256.Sum256(encoded)
	snap.Hash = hex.EncodeToString(sum[:])
	return snap
}

// versionBytes is how much of a text's SHA-256 its version keeps.
const versionBytes = 6

// versionOf is a short version of text, which changes when text does.
func versionOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:versionBytes])
}

// readRule reads at most maxRuleBytes of a rule file, cut at a whole
// character, with a note line when the file is longer.
func readRule(f found) (ruleText, error) {
	file, err := os.Open(f.path)
	if err != nil {
		return ruleText{}, fmt.Errorf("%s: %w", f.path, err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxRuleBytes+1))
	if err != nil {
		return ruleText{}, fmt.Errorf("%s: %w", f.path, err)
	}
	var rule ruleText
	rule.Layer, rule.Path, rule.Bytes = f.layer, f.path, f.size
	if len(data) > maxRuleBytes {
		data = data[:maxRuleBytes]
		// The cut may split a character: drop its first bytes.
		for range utf8.UTFMax - 1 {
			if r, size := utf8.DecodeLastRune(data); r != utf8.RuneError || size != 1 {
				break
			}
			data = data[:len(data)-1]
		}
		rule.Cut = true
	}
	rule.text = strings.TrimRight(string(data), "\n")
	if rule.Cut {
		rule.text += fmt.Sprintf("\n[Cut at %d bytes: the file is %d bytes. Read the rest with the read tool.]", maxRuleBytes, f.size)
	}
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
		s.SkillVersions[skill.Name] = versionOf(s.bodies[skill.Name])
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
