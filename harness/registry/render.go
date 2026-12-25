package registry

import (
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/harness/wording"
)

// render writes the texts of the Snapshot from what it holds: the workspace,
// the files of instructions, the rules that always hold, the files in folders
// below, and the skills. The same Snapshot gives the same bytes, so a replay
// stays deterministic.
func (s *Snapshot) render(named *Named, defaultWorkspace string) {
	s.WorkspaceSection = renderWorkspaceBlock(s.Workspace, defaultWorkspace, named)
	var sections []wording.Text
	for _, file := range s.InstructionFiles {
		sections = append(sections, rules.RenderInstructions(file.Layer, file.Path, file.Text))
	}
	if text := rules.RenderAlwaysOn(s.Rules); len(text) > 0 {
		sections = append(sections, text)
	}
	if len(s.Folders) > 0 {
		s.FoldersText = wording.Block("folder_instructions", wording.Plain(renderFolderLines(s.Folders)))
		sections = append(sections, s.FoldersText)
	}
	if len(s.Skills) > 0 {
		s.SkillsText = wording.Block("skills", wording.Plain(renderSkillLines(s.Skills)))
		sections = append(sections, s.SkillsText)
	}
	s.WorkspaceContext = s.WorkspaceSection
	if len(sections) > 0 {
		s.WorkspaceContext = wording.Join("\n\n", s.WorkspaceSection, wording.Join("\n", sections...))
	}
}

// renderWorkspaceBlock says where a Session works: in a named Workspace, in a
// folder, or in none of the person's.
func renderWorkspaceBlock(workspace, defaultWorkspace string, named *Named) wording.Text {
	var place wording.Place
	lead, more := unboundText, ""
	switch {
	case named != nil:
		place = wording.Place{Folder: workspace, Name: named.Name}
		lead, more = "Workspace: "+wording.Inline(named.Name), "\n"+aboutNamed(workspace, named)
	case workspace != "":
		place, lead = wording.Place{Folder: workspace}, wording.Inline(workspace)
	case defaultWorkspace != "":
		more = "\n" + defaultWorkspaceLead + wording.Inline(defaultWorkspace)
	}
	return wording.LineBlock("workspace", wording.Join("", wording.Tell(wording.Fact{Place: &place}, lead), wording.Plain(more)))
}

func renderFolderLines(folders []string) string {
	var b strings.Builder
	b.WriteString(folderLinesLead)
	for _, folder := range folders {
		b.WriteString("\n- " + wording.Inline(folder))
	}
	return b.String()
}

func renderSkillLines(skills []Skill) string {
	var b strings.Builder
	fmt.Fprintf(&b, skillLinesLead, contract.SkillTool(skills[0].Name))
	for _, skill := range skills {
		b.WriteString("\n- " + wording.OneLine(contract.SkillTool(skill.Name)+": "+skill.Description))
	}
	return b.String()
}
