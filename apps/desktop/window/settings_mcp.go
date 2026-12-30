package window

import (
	"cmp"
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpAsk is the word of the button that has the Agent set a server up.
const mcpAsk = "Set up with the agent"

var iconMCPUsage = icon(`<path d="M2.5 2.5v11h11M5.5 7.5v3M9 3.5v7M12.5 6v4.5"/>`)

// page groups the connections separately from the actions for the list.
func (v *mcpView) page() {
	a := v.a
	if v.available.Peek() {
		v.list.reload()
	}
	f := a.newForm()
	pageProblems([]*ui.Signal[string]{v.loadError, f.problem}, v.problems)
	ui.Column().Style(s.Margin(settingsRowInset, 0, 0, 0), s.Gap(settingsGroupGap)).Children(func() {
		ui.Dynamic(func() {
			list := v.list.Get()
			if len(list.Servers) == 0 {
				settingsBlock("empty", func() {
					ui.Row().Style(s.Height(actionRowHeight), s.Align(s.Center)).Children(func() {
						ui.Text("No servers configured").Style(s.FontSize(sizeUI), s.TextColor(colors.text2), s.Grow(1))
						textButton("mcp-ask", mcpAsk, iconCompose, nil).OnClick(v.askAgent)
					})
				})
				return
			}
			settingsBlock("servers", func() {
				for _, server := range list.Servers {
					v.row(server, f)
				}
			})
			v.actions(list)
		})
	})
}

func (v *mcpView) actions(list contract.MCPServerList) {
	a := v.a
	plainBlock("mcp-actions", func() {
		settingsAction("mcp-usage", iconMCPUsage, "Context usage", func() { a.panes.showPage(pageMCPUse) }, func() {
			figures(mcpTokenLabel(estimateMCP(list).total), colors.text2)
			iconIn(iconChevronRight, colors.muted, noteIcon)
		})
		settingsAction("mcp-ask", iconCompose, mcpAsk, v.askAgent, nil)
	})
}

// askAgent opens a new conversation whose composer asks the Agent to set up
// an MCP server, and names the file the servers are listed in.
func (v *mcpView) askAgent() {
	v.a.askAgent(mcpDraft(v.file()))
}

// file is the path of the file the servers are listed in: the one the
// Daemon names, else the one in the configuration folder.
func (v *mcpView) file() string {
	return cmp.Or(v.list.Peek().Path, filepath.Join(v.a.globalDir(), contract.MCPFile))
}

// mcpDraft is what asking the Agent writes in a new conversation's composer.
func mcpDraft(file string) string {
	return "Help me set up or change an MCP server in " + file + ". Ask what I want to connect or change first. In mcp.json, mcpServers maps names to entries with command and args or a url."
}

// problems are what is wrong in the file the servers are listed in, which goes by
// its name alone.
func (v *mcpView) problems() []contract.Problem {
	list := v.list.Get()
	problems := slices.Clone(list.Problems)
	for i, problem := range problems {
		problems[i] = problemUnder(problem, filepath.Dir(list.Path))
	}
	return problems
}
