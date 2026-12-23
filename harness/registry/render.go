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
		sections = append(sections, contract.Block(contract.InstructionsTag, rule.text,
			contract.Attr(contract.RuleLayerAttr, string(rule.Layer)), contract.Attr(contract.RulePathAttr, rule.Path)))
	}
	if out.alwaysOnText = rules.RenderAlwaysOn(in.atomicRules); out.alwaysOnText != "" {
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "user_rules", Text: out.alwaysOnText})
		sections = append(sections, out.alwaysOnText)
	}
	if len(in.folders) > 0 {
		text := renderFolderLines(in.folders)
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "folder_instructions", Text: text})
		out.foldersText = contract.Block("folder_instructions", text)
		sections = append(sections, out.foldersText)
	}
	if len(in.skills) > 0 {
		text := renderSkillLines(in.skills)
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "skills", Text: text})
		out.skillsText = contract.Block("skills", text)
		sections = append(sections, out.skillsText)
	}
	out.wsContext = out.wsSection
	if len(sections) > 0 {
		out.wsContext += "\n\n" + strings.Join(sections, "\n")
	}
	return out
}

func renderWorkspaceBlock(workspace, defaultWorkspace string, named *Named) string {
	switch {
	case named != nil:
		return workspaceSection(workspace, named)
	case workspace != "":
		return contract.FolderPlace(workspace)
	case defaultWorkspace != "":
		return contract.UnboundPlace(defaultWorkspaceLead + contract.Inline(defaultWorkspace))
	}
	return contract.UnboundPlace("")
}

func renderFolderLines(folders []string) string {
	var b strings.Builder
	b.WriteString(folderLinesLead)
	for _, folder := range folders {
		b.WriteString("\n- " + contract.Inline(folder))
	}
	return b.String()
}

func renderSkillLines(skills []Skill) string {
	var b strings.Builder
	fmt.Fprintf(&b, skillLinesLead, contract.SkillTool(skills[0].Name))
	for _, skill := range skills {
		b.WriteString("\n- " + contract.OneLine(contract.SkillTool(skill.Name)+": "+skill.Description))
	}
	return b.String()
}
