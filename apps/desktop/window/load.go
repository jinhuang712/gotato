package window

import (
	"context"
	"errors"
	"time"

	"github.com/jinhuang712/gotato/harness/client"

	"github.com/jinhuang712/gotato/harness/contract"
)

// retryPause is how long the window waits before it asks a Daemon that did
// not answer again.
const retryPause = time.Second

// Start loads what the Daemon lists and follows its notices until the App
// closes. Call it once, before the window draws.
func (a *App) Start() {
	if a.daemon.Backend == nil {
		return
	}
	a.trackSeen()
	a.reload()
	go a.listen()
}

// reload asks the Daemon for its state, its catalog and its Sessions. The
// calls run off the UI thread and their answers are set on it.
func (a *App) reload() {
	if a.daemon.Backend == nil {
		return
	}
	a.reloadState()
	a.reloadSessions()
	a.spaces.reload()
	a.tasks.reload()
	a.mcp.reloadMCP()
	a.suggested.reloadSuggested()
}

// daemonState is what the Daemon said of itself and of the models it offers,
// with why it said nothing of the models.
type daemonState struct {
	status    contract.Status
	catalog   contract.Catalog
	noCatalog error
}

// reloadState asks the Daemon for its state and for the catalog of the folder
// that is picked.
func (a *App) reloadState() {
	a.daemon.reads++
	read, workspace := a.daemon.reads, a.workspace.Peek()
	ask(a.daemon, func(ctx context.Context) (daemonState, error) {
		status, err := a.daemon.Status(ctx)
		if err != nil {
			return daemonState{}, err
		}
		catalog, noCatalog := a.daemon.Catalog(ctx, workspace)
		return daemonState{status, catalog, noCatalog}, nil
	}, func(state daemonState, err error) {
		// [CONCURRENCY] an answer that comes after a later question would show the models of another folder.
		if read != a.daemon.reads {
			return
		}
		if err != nil {
			a.lost(err)
			return
		}
		a.answered(state)
	})
}

// answered takes the state the Daemon gave. The first catalog with no key opens
// the page to connect a model.
func (a *App) answered(state daemonState) {
	a.status.Set(state.status)
	a.link.Set(linkUp)
	a.startFailed.Set(false)
	if state.noCatalog != nil {
		return
	}
	first := !a.loaded.Peek()
	a.catalog.Set(state.catalog)
	a.loaded.Set(true)
	// [CONTRACT] first-start setup must not cover a requested Session.
	if first && !state.catalog.KeySet && a.convs.selected.Peek() == "" {
		a.panes.openModels()
	}
}

// reloadSessions asks the Daemon for its list of Sessions.
func (a *App) reloadSessions() {
	a.convs.request++
	request := a.convs.request
	ask(a.daemon, a.daemon.Sessions, func(list []contract.SessionInfo, err error) {
		// [CONCURRENCY] A late list must not restart the marks of a finished Run.
		if request != a.convs.request {
			return
		}
		if err != nil {
			a.lost(err)
			return
		}
		a.convs.sessions.Set(list)
		a.link.Set(linkUp)
		a.startFailed.Set(false)
	})
}

// listen follows the Daemon's notices. When the connection drops it says
// so, waits, and loads everything again once the Daemon answers.
func (a *App) listen() {
	for a.daemon.ctx.Err() == nil {
		err := a.daemon.Notices(a.daemon.ctx, func(n contract.Notice) {
			a.daemon.post(func() { a.noticed(n) })
		})
		if a.daemon.ctx.Err() != nil {
			return
		}
		a.daemon.post(func() {
			a.lost(err)
			if err != nil {
				gone := a.status.Peek()
				gone.PID = 0
				a.status.Set(gone)
			}
		})
		select {
		case <-a.daemon.ctx.Done():
			return
		case <-time.After(retryPause):
		}
		a.daemon.post(a.reload)
	}
}

// lost notes a call to the Daemon that failed with err: the connection is
// made again, and when no Daemon answers and none started, the window says
// so.
func (a *App) lost(err error) {
	a.link.Set(linkRetrying)
	a.startFailed.Set(errors.Is(err, client.ErrStart))
}

// noticed takes one notice of the Daemon: it loads again what the notice
// says changed.
func (a *App) noticed(n contract.Notice) {
	switch n.Kind {
	case contract.NoticeSessions:
		// Admitting a Run can start an idle server or discover a file edit.
		if a.mcp.mcpVisible() {
			a.mcp.reloadMCP()
		}
		a.reloadSessions()
		a.spaces.reload()
	case contract.NoticeWorkspaces:
		a.spaces.reload()
	case contract.NoticeCatalog:
		a.reload()
	case contract.NoticeTasks:
		a.tasks.reload()
	case contract.NoticeMCPServers:
		a.mcp.changed.Set(a.mcp.changed.Peek() + 1)
		a.mcp.reloadMCP()
	case contract.NoticeRules, contract.NoticeRuleProposals, contract.NoticeExperimental:
		a.rules.refreshRules()
		a.suggested.reloadSuggested()
	}
}
