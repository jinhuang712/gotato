package window

import (
	"errors"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/client"

	"github.com/jinhuang712/gotato/harness/contract"
)

// retryPause is how long the window waits before it asks a Daemon that did
// not answer again.
const retryPause = time.Second

// Start follows the Daemon's notices until the App closes, and loads what it
// lists. Call it once, before the window draws.
func (a *App) Start() {
	backend, ok := a.daemon.reach()
	if !ok {
		return
	}
	a.trackSeen()
	go a.listen(backend)
}

// reload asks the Daemon for its state, its catalog and its Sessions. The
// calls run off the UI thread and their answers are set on it.
func (a *App) reload() {
	a.status.reload()
	a.catalog.reload()
	a.convs.sessions.reload()
	a.spaces.list.reload()
	a.tasks.reload()
	a.mcp.list.reload()
	a.suggested.list.reload()
}

// catalogAnswered follows an answer about the catalog: the sizes are those of its
// models, and the first one with no key opens the page to connect a model.
func (a *App) catalogAnswered(err error) {
	// [LIMITATION] a catalog that could not be read stays as it was: a Daemon that is gone says so where its notices are followed.
	if err != nil {
		return
	}
	a.sizes.catalogRead()
	first := a.catalog.words.Peek() == 1
	// [CONTRACT] first-start setup must not cover a requested Session, nor what the person opened before the Daemon answered.
	if now := a.stands(); first && !a.catalog.Peek().KeySet && now.conversation == "" && now.pane == paneBody {
		a.panes.showPage(pageModels)
	}
}

// listen follows the Daemon's notices. When the connection drops it says so,
// waits, and connects again. Nothing else sets how the connection stands, so
// the window says that it is up only while a change would be told.
func (a *App) listen(backend Backend) {
	for a.daemon.ctx.Err() == nil {
		err := backend.Notices(a.daemon.ctx, func() { a.daemon.post(a.linked) }, func(n contract.Notice) {
			a.daemon.post(func() { a.noticed(n) })
		})
		if a.daemon.ctx.Err() != nil {
			return
		}
		a.daemon.post(func() { a.lost(err) })
		select {
		case <-a.daemon.ctx.Done():
			return
		case <-time.After(retryPause):
		}
	}
}

// linked notes that the Daemon tells its notices, and reads all that the window
// shows of it. What was read sooner could have changed without a word.
func (a *App) linked() {
	a.link.Set(linkUp)
	if *a.daemon.links == 0 && a.cfg.Problem != "" && a.problem.Peek() == a.cfg.Problem && strings.HasPrefix(a.cfg.Problem, "The Daemon did not start") {
		a.problem.Set("")
	}
	*a.daemon.links++
	a.reload()
	a.convs.followCut()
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
		if a.mcp.visible() {
			a.mcp.list.reload()
		}
		a.convs.sessions.reload()
		a.spaces.list.reload()
	case contract.NoticeWorkspaces:
		a.spaces.list.reload()
	case contract.NoticeCatalog:
		a.reload()
	case contract.NoticeTasks:
		a.tasks.reload()
	case contract.NoticeMCPServers:
		a.mcp.noticed()
	case contract.NoticeRules, contract.NoticeRuleProposals, contract.NoticeExperimental:
		a.rules.refresh()
		a.suggested.list.reload()
	}
}
