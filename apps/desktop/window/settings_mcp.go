package window

import (
	"cmp"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpView shares the Daemon's last listing between Overview and Settings.
type mcpView struct {
	// a is the App the view belongs to.
	a                  *App
	list               *ui.Signal[contract.MCPServerList]
	usage              *ui.Signal[bool]
	by                 *ui.Signal[int]
	busy               *ui.Signal[map[string]contract.MCPState]
	problem, loadError *ui.Signal[string]
	reading            uint64
	// changed counts the notices of a change of the servers.
	changed *ui.Signal[uint64]
}

func newMCPView(a *App) mcpView {
	return mcpView{
		a:         a,
		list:      ui.NewSignalFunc(contract.MCPServerList{}, nil),
		usage:     ui.NewSignal(false),
		by:        ui.NewSignal(0),
		busy:      ui.NewSignalFunc(map[string]contract.MCPState{}, nil),
		problem:   ui.NewSignal(""),
		loadError: ui.NewSignal(""),
		changed:   ui.NewSignal(uint64(0)),
	}
}

func (v *mcpView) mcpVisible() bool {
	a := v.a
	if a.settingsShown.Peek() {
		return a.settingsPage.Peek() == pageMCP
	}
	return a.room.overviewShown.Peek() || a.prefs.Peek().card(cardMCP).Place == placeComposer
}

// reloadMCP reads the shared pool without starting any servers.
func (v *mcpView) reloadMCP() {
	a := v.a
	if a.daemon.Backend == nil {
		return
	}
	v.reading++
	read := v.reading
	go func() {
		list, err := a.daemon.MCPServers(a.daemon.ctx)
		a.daemon.post(func() {
			// [CONCURRENCY] a read begun before a change can finish after its refresh.
			if read != v.reading {
				return
			}
			if err != nil {
				v.loadError.Set(problemOf("Could not load MCP servers", err))
				return
			}
			v.loadError.Set("")
			v.list.Set(list)
		})
	}()
}

const (
	mcpAsk        = "Set up with the agent"
	mcpRowHeight  = 58
	mcpDot        = 6
	mcpPowerWidth = 72
)

var iconMCPUsage = icon(`<path d="M2.5 2.5v11h11M5.5 7.5v3M9 3.5v7M12.5 6v4.5"/>`)

// mcpPage groups the connections separately from the actions for the list.
func (v *mcpView) mcpPage() {
	a := v.a
	a.pageTitle(pageMCP)
	v.mcpProblems()
	ui.Column().Style(s.Margin(settingsRowInset, 0, 0, 0), s.Gap(settingsGroupGap)).Children(func() {
		ui.Dynamic(func() {
			list := v.list.Get()
			if len(list.Servers) == 0 {
				a.settingsBlock("empty", func() {
					ui.Row().Style(s.Height(askRowHeight), s.Align(s.Center)).Children(func() {
						ui.Text("No servers configured").Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.Grow(1))
						a.textButton("mcp-ask", mcpAsk, iconCompose, nil).OnClick(v.askForMCP)
					})
				})
				return
			}
			a.settingsBlock("servers", func() {
				for _, server := range list.Servers {
					v.mcpRow(server)
				}
			})
			v.mcpActions(list)
		})
	})
}

func (v *mcpView) mcpActions(list contract.MCPServerList) {
	a := v.a
	a.plainBlock("mcp-actions", func() {
		a.settingsAction("mcp-usage", iconMCPUsage, "Context usage", func() { v.usage.Set(true) }, func() {
			a.figures(mcpTokenLabel(estimateMCP(list).total), a.look.text2)
			a.mark(iconRight, a.look.muted, noteIcon)
		})
		a.askButton("mcp-ask", iconCompose, mcpAsk, v.askForMCP)
	})
}

// askForMCP opens a new conversation whose composer asks the Agent to set up
// an MCP server, and names the file the servers are listed in.
func (v *mcpView) askForMCP() {
	v.a.startNew()
	v.a.draft.Set(mcpDraft(v.mcpFile()))
}

// mcpFile is the path of the file the servers are listed in: the one the
// Daemon names, else the one in the configuration folder.
func (v *mcpView) mcpFile() string {
	return cmp.Or(v.list.Peek().Path, filepath.Join(v.a.globalDir(), contract.MCPFile))
}

// mcpDraft is what asking the Agent writes in a new conversation's composer.
func mcpDraft(file string) string {
	return "Help me set up or change an MCP server in " + file + ". Ask what I want to connect or change first."
}

func (v *mcpView) mcpProblems() {
	v.a.pageProblems([]*ui.Signal[string]{v.loadError, v.problem}, func() []string { return v.list.Get().Problems })
}
