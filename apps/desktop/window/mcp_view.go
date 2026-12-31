package window

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpView shares the Daemon's last listing between Overview and Settings.
type mcpView struct {
	// A mount lasts for one connection. Its requests end with that connection.
	mount     asking
	available *ui.Signal[bool]
	// a is the App the view belongs to.
	a    *App
	list *mirror[contract.MCPServerList]
	// keyEntry is the field of a server's key in Settings.
	keyEntry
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
		available: ui.NewSignal(false),
		a:         a,
		list: newMirror(a.daemon, always(Backend.MCPServers), func(err error) {
			saidIn(loadError, "Could not load MCP servers")(err)
			if err == nil && !a.mcp.enabled() {
				a.mcp.closeInspection()
			}
		}),
		keyEntry:  newKeyEntry(),
		by:        ui.NewSignal(0),
		loadError: loadError,
		changed:   ui.NewSignal(uint64(0)),
	}
}

// statusAnswered asks for an initial list once the Daemon advertises MCP.
func (v *mcpView) statusAnswered(err error) {
	if err != nil {
		return
	}
	if !slices.Contains(v.a.status.Peek().Extensions, contract.ExtensionMCP) {
		v.disconnect()
		p := v.a.panes
		if p.page == pageMCP {
			p.page = pageModels
		}
		if p.onPage(pageMCP) {
			p.showPage(pageModels)
		}
		return
	}
	if !v.mount.waits() {
		v.list.daemon = v.mount.next(v.a.daemon)
		v.available.Set(true)
		v.list.reload()
	}
}

// disconnect drops both the shared list and the lists of individual conversations.
func (v *mcpView) disconnect() {
	if !v.mount.waits() {
		return
	}
	v.mount.drop()
	v.list.leave()
	v.list.waiting = nil
	clear(v.list.lines)
	v.list.hear(contract.MCPServerList{})
	v.loadError.Set("")
	v.available.Set(false)
	for _, cv := range v.a.convs.byID {
		cv.servers = nil
	}
	v.closeInspection()
}

// A closed inspection stops sampling per-server CPU and memory.
func (v *mcpView) closeInspection() {
	now := v.a.panes.now.Peek()
	if now.kind == paneInspection && now.target.card == cardMCP {
		v.a.panes.close()
	}
}

// noticed reads the servers again as the Daemon says that they changed.
func (v *mcpView) noticed() {
	if v.available.Peek() {
		bump(v.changed)
		v.list.reload()
	}
}

func (v *mcpView) enabled() bool {
	return slices.ContainsFunc(v.list.Get().Servers, func(server contract.MCPServerInfo) bool {
		return !server.Disabled
	})
}
