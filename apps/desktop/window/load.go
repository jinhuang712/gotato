package window

import (
	"errors"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/client"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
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
	a.reload()
	go a.listen()
}

// reload asks the Daemon for its state, its catalog and its Sessions. The
// calls run off the UI thread and their answers are set on it.
func (a *App) reload() {
	workspace := a.workspace
	go func() {
		status, err := a.cfg.Backend.Status(a.ctx)
		if err != nil {
			a.cfg.Post(func() { a.lost(err) })
			return
		}
		catalog, err := a.cfg.Backend.Catalog(a.ctx, workspace)
		a.cfg.Post(func() {
			a.status, a.link, a.startFailed = status, linkUp, false
			if err == nil {
				a.catalog, a.loaded = catalog, true
			}
		})
	}()
	a.reloadSessions()
	a.reloadTasks()
}

// reloadSessions asks the Daemon for its list of Sessions.
func (a *App) reloadSessions() {
	go func() {
		list, err := a.cfg.Backend.Sessions(a.ctx)
		a.cfg.Post(func() {
			if err != nil {
				a.lost(err)
				return
			}
			a.sessions, a.link, a.startFailed = list, linkUp, false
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
				a.status.PID = 0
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
	a.link = linkRetrying
	a.startFailed = errors.Is(err, client.ErrStart)
}

// noticed takes one notice of the Daemon: it loads again what the notice
// says changed.
func (a *App) noticed(n contract.Notice) {
	switch n.Kind {
	case contract.NoticeSessions:
		a.reloadSessions()
	case contract.NoticeCatalog:
		a.reload()
	case contract.NoticeTasks:
		a.reloadTasks()
	}
}

// pickWorkspace lets the person choose the folder a new conversation works
// in. A conversation that has a Session keeps the folder it was made with.
func (a *App) pickWorkspace() {
	if a.cfg.PickFolder == nil || a.conv() != nil {
		return
	}
	go func() {
		dir, ok := a.cfg.PickFolder(a.workspace)
		if !ok {
			return
		}
		a.cfg.Post(func() {
			a.workspace = dir
			a.reload()
		})
	}()
}
