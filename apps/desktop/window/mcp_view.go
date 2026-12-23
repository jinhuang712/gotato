package window

import (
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
