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
	a    *App
	list *mirror[contract.MCPServerList]
	// by is how the context that the servers take is grouped.
	by *ui.Signal[int]
	// loadError is why the servers could not be read.
	loadError *ui.Signal[string]
	// changed counts the notices of a change of the servers.
	changed *ui.Signal[uint64]
}

func newMCPView(a *App) mcpView {
	loadError := ui.NewSignal("")
	return mcpView{
		a:         a,
		list:      newMirror(a.daemon, always(Backend.MCPServers), saidIn(loadError, "Could not load MCP servers")),
		by:        ui.NewSignal(0),
		loadError: loadError,
		changed:   ui.NewSignal(uint64(0)),
	}
}

// noticed reads the servers again as the Daemon says that they changed.
func (v *mcpView) noticed() {
	bump(v.changed)
	v.list.reload()
}

// visible reports whether the servers show, in Settings or on a card.
func (v *mcpView) visible() bool {
	a := v.a
	if a.panes.now.Peek().kind == paneSettings {
		return ui.Untrack(func() bool { return a.panes.onPage(pageMCP) })
	}
	return a.room.overviewShown.Peek() || a.prefs.Peek().card(cardMCP).Place == placeComposer
}

// mcpAsk is the word of the button that has the Agent set a server up.
const mcpAsk = "Set up with the agent"

var iconMCPUsage = icon(`<path d="M2.5 2.5v11h11M5.5 7.5v3M9 3.5v7M12.5 6v4.5"/>`)

// page groups the connections separately from the actions for the list.
func (v *mcpView) page() {
	a := v.a
	v.list.reload()
	f := a.newForm()
	a.pageProblems([]*ui.Signal[string]{v.loadError, f.problem}, v.problems)
	ui.Column().Style(s.Margin(settingsRowInset, 0, 0, 0), s.Gap(settingsGroupGap)).Children(func() {
		ui.Dynamic(func() {
			list := v.list.Get()
			if len(list.Servers) == 0 {
				a.settingsBlock("empty", func() {
					ui.Row().Style(s.Height(actionRowHeight), s.Align(s.Center)).Children(func() {
						ui.Text("No servers configured").Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.Grow(1))
						a.textButton("mcp-ask", mcpAsk, iconCompose, nil).OnClick(v.askAgent)
					})
				})
				return
			}
			a.settingsBlock("servers", func() {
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
	a.plainBlock("mcp-actions", func() {
		a.settingsAction("mcp-usage", iconMCPUsage, "Context usage", func() { a.panes.showPage(pageMCPUse) }, func() {
			a.figures(mcpTokenLabel(estimateMCP(list).total), a.look.text2)
			a.mark(iconChevronRight, a.look.muted, noteIcon)
		})
		a.settingsAction("mcp-ask", iconCompose, mcpAsk, v.askAgent, nil)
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
	return "Help me set up or change an MCP server in " + file + ". Ask what I want to connect or change first."
}

// problems are what is wrong in the files the servers are listed in.
func (v *mcpView) problems() []string { return v.list.Get().Problems }
