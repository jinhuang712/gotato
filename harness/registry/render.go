package registry

import (
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
)

type renderInput struct {
	workspace        string
	defaultWorkspace string
	named            *Named
	fileRules        []ruleText
	atomicRules      []rules.Rule
	folders          []string
	skills           []Skill
}

type renderOutput struct {
	wsSection    string
	alwaysOnText string
	foldersText  string
	skillsText   string
	wsContext    string
	blocks       []core.ContextBlock
}

// render compiles the per-workspace session context (workspace block,
// instructions, active always-on atomic rules, folder instructions, and skills).
// The same inputs give the same bytes so snapshots and replays stay deterministic.
func render(in renderInput) renderOutput {
	out := renderOutput{wsSection: renderWorkspaceBlock(in.workspace, in.defaultWorkspace, in.named)}
	var sections []string
	for _, rule := range in.fileRules {
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "instructions", Attrs: map[string]string{"layer": string(rule.Layer), "path": rule.Path}, Text: rule.text})
		sections = append(sections, wrapTag("instructions", fmt.Sprintf(` layer="%s" path="%s"`, rule.Layer, strings.ReplaceAll(rule.Path, `"`, `&quot;`)), rule.text))
	}
	if out.alwaysOnText = rules.RenderAlwaysOn(in.atomicRules); out.alwaysOnText != "" {
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "user_rules", Text: out.alwaysOnText})
		sections = append(sections, out.alwaysOnText)
	}
	if len(in.folders) > 0 {
		text := renderFolderLines(in.folders)
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "folder_instructions", Text: text})
		out.foldersText = wrapTag("folder_instructions", "", text)
		sections = append(sections, out.foldersText)
	}
	if len(in.skills) > 0 {
		text := renderSkillLines(in.skills)
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "skills", Text: text})
		out.skillsText = wrapTag("skills", "", text)
		sections = append(sections, out.skillsText)
	}
	out.wsContext = out.wsSection
	if len(sections) > 0 {
		out.wsContext += "\n\n" + strings.Join(sections, "\n")
	}
	return out
}

func renderWorkspaceBlock(workspace, defaultWorkspace string, named *Named) string {
	if named != nil {
		return workspaceSection(workspace, named)
	}
	if workspace != "" {
		return "<workspace>\n" + workspace + "\n</workspace>"
	}
	if defaultWorkspace != "" {
		return "<workspace>\n" + unboundWorkspaceText + "\n" + defaultWorkspaceLead + inline(defaultWorkspace) + "\n</workspace>"
	}
	return "<workspace>\n" + unboundWorkspaceText + "\n</workspace>"
}

func renderFolderLines(folders []string) string {
	var b strings.Builder
	b.WriteString(folderLinesLead)
	for _, folder := range folders {
		b.WriteString("\n- " + folder)
	}
	return b.String()
}

func renderSkillLines(skills []Skill) string {
	var b strings.Builder
	fmt.Fprintf(&b, skillLinesLead, contract.SkillTool(skills[0].Name))
	for _, skill := range skills {
		b.WriteString("\n- " + contract.SkillTool(skill.Name) + ": " + skill.Description)
	}
	return b.String()
}

func wrapTag(tag, attrs, body string) string {
	if strings.Contains(body, "\n") {
		return fmt.Sprintf("<%s%s>\n%s\n</%s>", tag, attrs, body, tag)
	}
	return fmt.Sprintf("<%s%s>%s</%s>", tag, attrs, body, tag)
}
