package window

import (
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/harness/contract"
)

// iconFork is two lines that part from one.
var iconFork = icon(`<circle cx="4.5" cy="3.5" r="1.5"/><circle cx="11.5" cy="3.5" r="1.5"/><circle cx="8" cy="12.5" r="1.5"/><path d="M4.5 5v1.2c0 1.2.8 1.8 1.8 1.8h3.4c1 0 1.8-.6 1.8-1.8V5M8 8v3"/>`)

// forkFrom opens a second conversation that holds what stood before an earlier
// message, and puts that message in the composer unless the person is typing.
// The first conversation stays as it is, and its Run goes on.
func (a *App) forkFrom(cv *conversation, it *timeline.Item) {
	if a.forking {
		// [CONCURRENCY] a double click asks for one conversation, and its second click may come before the Daemon answers the first.
		return
	}
	a.forking = true
	before := string(it.Message)
	go func() {
		info, err := a.cfg.Backend.Fork(a.ctx, cv.id, contract.Fork{Before: before})
		a.cfg.Post(func() {
			a.forking = false
			if err != nil {
				cv.problem.Set(err.Error())
				return
			}
			list := a.sessions.Peek()
			if !slices.ContainsFunc(list, func(s contract.SessionInfo) bool { return s.ID == info.ID }) {
				a.sessions.Set(append([]contract.SessionInfo{info}, list...))
			}
			a.stayHere()
			a.open(info.ID)
			if strings.TrimSpace(a.draft.Peek()) == "" {
				a.write(a.adopt(it.Text, it.Files))
			}
		})
	}()
}
