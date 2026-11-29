package registry

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestGlobalLayerAlone(t *testing.T) {
	l := newLayout(t)
	writeFile(t, filepath.Join(l.global, "AGENTS.md"), "global rule\n")
	writeFile(t, filepath.Join(l.global, "skills", "deploy", "SKILL.md"), skillFile("deploy", "Ship it", "steps"))
	snap := current(t, l.registry(), l.workspace)
	path := filepath.Join(l.global, "AGENTS.md")
	block := "<instructions layer=\"global\" path=\"" + path + "\">\nglobal rule\n</instructions>"
	if !strings.Contains(snap.Instruction, block) {
		t.Errorf("instruction lacks %q:\n%s", block, snap.Instruction)
	}
	skills := "<skills>\nLoad a skill with load_skill before you follow it:\n- deploy: Ship it\n</skills>"
	if !strings.HasSuffix(snap.Instruction, skills) {
		t.Errorf("instruction does not end with %q:\n%s", skills, snap.Instruction)
	}
	if len(snap.Rules) != 1 || snap.Rules[0] != (Rule{Layer: LayerGlobal, Path: path, Bytes: 12}) {
		t.Errorf("rules = %+v", snap.Rules)
	}
	if len(snap.Skills) != 1 || snap.Skills[0].Layer != LayerGlobal || snap.Skills[0].Name != "deploy" {
		t.Errorf("skills = %+v", snap.Skills)
	}
}

func TestWorkspaceLayerAloneAndBothInOrder(t *testing.T) {
	l := newLayout(t)
	writeFile(t, filepath.Join(l.workspace, "AGENTS.md"), "workspace rule")
	snap := current(t, New(Config{}), l.workspace)
	if len(snap.Rules) != 1 || snap.Rules[0].Layer != LayerWorkspace {
		t.Fatalf("rules = %+v, want the workspace rule alone", snap.Rules)
	}
	writeFile(t, filepath.Join(l.global, "AGENTS.md"), "global rule")
	snap = current(t, l.registry(), l.workspace)
	g := strings.Index(snap.Instruction, "global rule")
	w := strings.Index(snap.Instruction, "workspace rule")
	if g < 0 || w < 0 || g > w {
		t.Errorf("global at %d, workspace at %d, want global first:\n%s", g, w, snap.Instruction)
	}
	if len(snap.Rules) != 2 || snap.Rules[0].Layer != LayerGlobal || snap.Rules[1].Layer != LayerWorkspace {
		t.Errorf("rules = %+v, want global then workspace", snap.Rules)
	}
}

func TestClaudeFileIsTheFallback(t *testing.T) {
	l := newLayout(t)
	writeFile(t, filepath.Join(l.workspace, "CLAUDE.md"), "claude rule")
	snap := current(t, l.registry(), l.workspace)
	if len(snap.Rules) != 1 || filepath.Base(snap.Rules[0].Path) != "CLAUDE.md" {
		t.Fatalf("rules = %+v, want CLAUDE.md", snap.Rules)
	}
	writeFile(t, filepath.Join(l.workspace, "AGENTS.md"), "agents rule")
	snap = current(t, l.registry(), l.workspace)
	if len(snap.Rules) != 1 || filepath.Base(snap.Rules[0].Path) != "AGENTS.md" {
		t.Errorf("rules = %+v, want AGENTS.md alone", snap.Rules)
	}
	if strings.Contains(snap.Instruction, "claude rule") {
		t.Errorf("instruction holds CLAUDE.md beside AGENTS.md")
	}
}

func TestALargeRuleFileIsCut(t *testing.T) {
	l := newLayout(t)
	size := maxRuleBytes + 100
	writeFile(t, filepath.Join(l.workspace, "AGENTS.md"), strings.Repeat("a", size))
	snap := current(t, l.registry(), l.workspace)
	rule := snap.Rules[0]
	if !rule.Cut || rule.Bytes != int64(size) {
		t.Errorf("rule = %+v, want cut with %d bytes", rule, size)
	}
	if strings.Count(snap.Instruction, "a") < maxRuleBytes || strings.Contains(snap.Instruction, strings.Repeat("a", maxRuleBytes+1)) {
		t.Errorf("instruction does not hold exactly the first %d bytes", maxRuleBytes)
	}
	if !strings.Contains(snap.Instruction, fmt.Sprintf("[Cut at %d bytes", maxRuleBytes)) {
		t.Errorf("instruction has no cut note")
	}
}

func TestSkillsMergeSortAndSkip(t *testing.T) {
	l := newLayout(t)
	writeFile(t, filepath.Join(l.global, "skills", "review", "SKILL.md"), skillFile("review", "Global review", "global body"))
	writeFile(t, filepath.Join(l.global, "skills", "zeta", "SKILL.md"), skillFile("", "Named by its directory", "z"))
	writeFile(t, filepath.Join(l.global, "skills", "silent", "SKILL.md"), skillFile("silent", "", "no description"))
	writeFile(t, filepath.Join(l.global, "skills", "plain", "SKILL.md"), "no front matter")
	ws := filepath.Join(l.workspace, ".gotato", "skills")
	writeFile(t, filepath.Join(ws, "review", "SKILL.md"), skillFile("review", "Workspace review", "\nworkspace body\n"))
	writeFile(t, filepath.Join(ws, "alpha", "SKILL.md"), skillFile("alpha", "First", "a"))
	snap := current(t, l.registry(), l.workspace)
	var names []string
	for _, s := range snap.Skills {
		names = append(names, s.Name+"/"+string(s.Layer))
	}
	if got := strings.Join(names, ","); got != "alpha/workspace,review/workspace,zeta/global" {
		t.Errorf("skills = %s", got)
	}
	body, err := snap.SkillBody("review")
	if err != nil || body != "workspace body\n" {
		t.Errorf("SkillBody(review) = %q, %v, want the workspace body", body, err)
	}
	if !strings.Contains(snap.Instruction, "- review: Workspace review\n") {
		t.Errorf("instruction lacks the workspace review:\n%s", snap.Instruction)
	}
	if _, ok := snap.Skill("silent"); ok {
		t.Errorf("a skill with no description is listed")
	}
	if _, err := snap.SkillBody("missing"); err == nil {
		t.Errorf("SkillBody(missing) gives no error")
	}
}

func TestCurrentRefusesAMissingWorkspace(t *testing.T) {
	l := newLayout(t)
	if _, err := l.registry().Current(filepath.Join(l.workspace, "absent")); err == nil {
		t.Error("Current on a missing workspace gives no error")
	}
}
