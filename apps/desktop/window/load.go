package window

import (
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
	backend, ok := a.daemon.reach()
	if !ok {
		return
	}
	a.trackSeen()
	a.reload()
	go a.listen(backend)
}

// reload asks the Daemon for its state, its catalog and its Sessions. The
// calls run off the UI thread and their answers are set on it.
func (a *App) reload() {
	a.status.reload()
	a.catalog.reload()
	a.reloadSessions()
	a.spaces.reload()
	a.tasks.reload()
	a.mcp.reloadMCP()
	a.suggested.reloadSuggested()
}

// catalogAnswered follows an answer about the catalog. The first one with no key
// opens the page to connect a model.
func (a *App) catalogAnswered(err error) {
	// [LIMITATION] a catalog that could not be read stays as it was: a Daemon that is gone says so where its state is read.
	if err != nil {
		return
	}
	first := a.catalog.words.Peek() == 1
	// [CONTRACT] first-start setup must not cover a requested Session.
	if first && !a.catalog.Peek().KeySet && a.convs.selected.Peek() == "" {
		a.panes.openModels()
	}
}

// reloadSessions asks the Daemon for its list of Sessions.
func (a *App) reloadSessions() {
	a.convs.request++
	request := a.convs.request
	fetch(a.daemon, Backend.Sessions, func(list []contract.SessionInfo, err error) {
		// [CONCURRENCY] A late list must not restart the marks of a finished Run.
		if request != a.convs.request {
			return
		}
		if err == nil {
			a.convs.sessions.Set(list)
		}
		a.linked(err)
	})
}

// listen follows the Daemon's notices. When the connection drops it says
// so, waits, and loads everything again once the Daemon answers.
func (a *App) listen(backend Backend) {
	for a.daemon.ctx.Err() == nil {
		err := backend.Notices(a.daemon.ctx, func(n contract.Notice) {
			a.daemon.post(func() { a.noticed(n) })
		})
		if a.daemon.ctx.Err() != nil {
			return
		}
		a.daemon.post(func() {
			a.lost(err)
			if err != nil {
				a.status.learn(func(status contract.Status) contract.Status {
					status.PID = 0
					return status
				})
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

// linked notes how the Daemon answered. With err the connection is made again,
// and when no Daemon answers and none started, the window says so.
func (a *App) linked(err error) {
	if err == nil {
		a.link.Set(linkUp)
		return
	}
	a.lost(err)
}

// lost notes that the connection dropped, with why when that is known.
func (a *App) lost(err error) {
	if errors.Is(err, client.ErrStart) {
		a.link.Set(linkStartFailed)
		return
	}
	a.link.Set(linkRetrying)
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
