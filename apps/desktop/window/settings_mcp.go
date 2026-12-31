package window

import (
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpAsk and mcpFix are the ways from the page to the Agent, to set a server up
// and to repair one that failed. mcpDraftText is what the first writes in a new
// conversation's composer.
const (
	mcpAsk       = "Set up with the agent"
	mcpFix       = "Fix with the agent"
	mcpDraftText = "Help me set up or change an MCP server. Ask what I want to connect or change first. Make the change with gotato config mcp, and check that the server connects. Leave its key blank, and I enter it in Settings."
)

// mcpFixDraft is what mcpFix writes in a new conversation's composer.
func mcpFixDraft(server string) string {
	return "The MCP server " + server + " does not connect. Find out why with gotato config mcp, and fix it. If its key is wrong, remove the key, and I enter another in Settings. Ask me before you remove or replace the server."
}

var iconMCPUsage = icon(`<path d="M2.5 2.5v11h11M5.5 7.5v3M9 3.5v7M12.5 6v4.5"/>`)

// page groups the connections separately from the actions for the list.
func (v *mcpView) page() {
	a := v.a
	if v.available.Peek() {
		v.list.reload()
	}
	f := a.newForm()
	ui.OnCleanup(v.closeKey)
	pageProblems([]*ui.Signal[string]{v.loadError, f.problem}, v.problems)
	ui.Column().Style(s.Margin(settingsRowInset, 0, 0, 0), s.Gap(settingsGroupGap)).Children(func() {
		ui.Dynamic(func() {
			list := v.list.Get()
			if len(list.Servers) == 0 {
				settingsBlock("empty", func() {
					ui.Row().Style(s.Height(actionRowHeight), s.Align(s.Center)).Children(func() {
						ui.Text("No servers configured").Style(s.FontSize(sizeUI), s.TextColor(colors.text2), s.Grow(1))
						textButton("mcp-ask", mcpAsk, iconCompose, nil).OnClick(func() { a.askAgent(mcpDraftText) })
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
		settingsAction("mcp-ask", iconCompose, mcpAsk, func() { a.askAgent(mcpDraftText) }, nil)
	})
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
