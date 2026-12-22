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
	if a.cfg.Backend == nil {
		return
	}
	a.trackSeen()
	a.reload()
	go a.listen()
}

// reload asks the Daemon for its state, its catalog and its Sessions. The
// calls run off the UI thread and their answers are set on it.
func (a *App) reload() {
	workspace := a.workspace.Peek()
	go func() {
		status, err := a.cfg.Backend.Status(a.ctx)
		if err != nil {
			a.cfg.Post(func() { a.lost(err) })
			return
		}
		catalog, err := a.cfg.Backend.Catalog(a.ctx, workspace)
		a.cfg.Post(func() {
			a.status.Set(status)
			a.link.Set(linkUp)
			a.startFailed.Set(false)
			if err == nil {
				first := !a.loaded.Peek()
				a.catalog.Set(catalog)
				a.loaded.Set(true)
				// [CONTRACT] first-start setup must not cover a requested Session.
				if first && !catalog.KeySet && a.selected.Peek() == "" {
					a.openModels()
				}
			}
		})
	}()
	a.reloadSessions()
	a.reloadWorkspaces()
	a.reloadTasks()
	a.reloadMCP()
	a.reloadSuggested()
}

// reloadSessions asks the Daemon for its list of Sessions.
func (a *App) reloadSessions() {
	a.sessionRequest++
	request := a.sessionRequest
	go func() {
		list, err := a.cfg.Backend.Sessions(a.ctx)
		a.cfg.Post(func() {
			// [CONCURRENCY] A late list must not restart the marks of a finished Run.
			if request != a.sessionRequest {
				return
			}
			if err != nil {
				a.lost(err)
				return
			}
			a.sessions.Set(list)
			a.link.Set(linkUp)
			a.startFailed.Set(false)
		})
	}()
}

// listen follows the Daemon's notices. When the connection drops it says
// so, waits, and loads everything again once the Daemon answers.
func (a *App) listen() {
	for a.ctx.Err() == nil {
		err := a.cfg.Backend.Notices(a.ctx, func(n contract.Notice) {
			a.cfg.Post(func() { a.noticed(n) })
		})
		if a.ctx.Err() != nil {
			return
		}
		a.cfg.Post(func() {
			a.lost(err)
			if err != nil {
				gone := a.status.Peek()
				gone.PID = 0
				a.status.Set(gone)
			}
		})
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(retryPause):
		}
		a.cfg.Post(a.reload)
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
		if a.mcpVisible() {
			a.reloadMCP()
		}
		a.reloadSessions()
		a.reloadWorkspaces()
	case contract.NoticeWorkspaces:
		a.reloadWorkspaces()
	case contract.NoticeCatalog:
		a.reload()
	case contract.NoticeTasks:
		a.reloadTasks()
	case contract.NoticeMCPServers:
		a.reloadMCP()
	case contract.NoticeRuleProposals, contract.NoticeExperimental:
		a.reloadSuggested()
	}
}

// pickWorkspace lets the person choose the folder a new conversation works
// in. A conversation that has a Session keeps the folder it was made with.
func (a *App) pickWorkspace() {
	if a.cfg.PickFolder == nil || a.conv() != nil {
		return
	}
	from := a.workspace.Peek()
	go func() {
		dir, ok := a.cfg.PickFolder(from)
		if !ok {
			return
		}
		a.cfg.Post(func() {
			a.workspace.Set(dir)
			a.reload()
		})
	}()
}
