package window

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// iconFork is two lines that part from one.
var iconFork = icon(`<circle cx="4.5" cy="3.5" r="1.5"/><circle cx="11.5" cy="3.5" r="1.5"/><circle cx="8" cy="12.5" r="1.5"/>` +
	`<path d="M4.5 5v1.2c0 1.2.8 1.8 1.8 1.8h3.4c1 0 1.8-.6 1.8-1.8V5M8 8v3"/>`)

// forkFrom opens a second conversation that holds what stood before an earlier
// message, and puts that message in the composer unless the person is typing.
// The first conversation stays as it is, and its Run goes on.
func (a *App) forkFrom(cv *conversation, it *timeline.Item) {
	a.fork(cv.id, string(it.Message), cv.problem, func() {
		if strings.TrimSpace(a.draft.Peek()) == "" {
			a.draft.write(a.handing.adopt(it.Text, it.Files))
		}
	})
}

// forkWhole opens a second conversation that holds all of the one given, which
// has no Run in flight.
func (a *App) forkWhole(id string) {
	a.fork(id, "", a.problem, func() {})
}

// fork opens a second conversation that holds what stood in the one given
// before a message, or all of it with none, and then runs then. A person who
// went elsewhere meanwhile stays there and finds it in the list. Why it could
// not goes to problem.
func (a *App) fork(id, before string, problem *ui.Signal[string], then func()) {
	if a.forking {
		// [CONCURRENCY] a double click asks for one conversation, and its second click may come before the Daemon answers the first.
		return
	}
	a.forking = true
	asked := a.stands()
	ask(a.daemon, func(daemon Backend, ctx context.Context) (contract.SessionInfo, error) {
		return daemon.Fork(ctx, id, contract.Fork{Before: before})
	}, func(info contract.SessionInfo, err error) {
		a.forking = false
		if err != nil {
			problem.Set(problemOf("The conversation could not be forked", err))
			return
		}
		a.convs.add(info)
		if a.stands() != asked {
			return
		}
		a.draft.stayHere()
		if cur := a.convs.selected.Peek(); cur == id || (cur == "" && a.making == nil) {
			a.drafts.promoteReset(info.ID, a.draft, &a.handing)
		}
		a.open(info.ID)
		then()
	})
}
