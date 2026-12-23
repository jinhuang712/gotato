package registry

import (
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
)

// render writes the texts of the Snapshot from what it holds: the workspace,
// the files of instructions, the rules that always hold, the files in folders
// below, and the skills. The same Snapshot gives the same bytes, so a replay
// stays deterministic.
func (s *Snapshot) render(named *Named, defaultWorkspace string) {
	s.WorkspaceSection = renderWorkspaceBlock(s.Workspace, defaultWorkspace, named)
	var sections []string
	for _, file := range s.InstructionFiles {
		sections = append(sections, contract.Block(contract.InstructionsTag, file.Text,
			contract.Attr(contract.RuleLayerAttr, string(file.Layer)), contract.Attr(contract.RulePathAttr, file.Path)))
	}
	if text := rules.RenderAlwaysOn(s.Rules); text != "" {
		sections = append(sections, text)
	}
	if len(s.Folders) > 0 {
		s.FoldersText = contract.Block("folder_instructions", renderFolderLines(s.Folders))
		sections = append(sections, s.FoldersText)
	}
	if len(s.Skills) > 0 {
		s.SkillsText = contract.Block("skills", renderSkillLines(s.Skills))
		sections = append(sections, s.SkillsText)
	}
	s.WorkspaceContext = s.WorkspaceSection
	if len(sections) > 0 {
		s.WorkspaceContext += "\n\n" + strings.Join(sections, "\n")
	}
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
