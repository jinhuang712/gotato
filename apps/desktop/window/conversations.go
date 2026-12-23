package window

import (
	"context"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// conversations is the Sessions the Daemon lists, the one that is open, and
// what the window follows of each. Like all of the window's state, it is read
// and written on the UI thread only.
type conversations struct {
	daemon *daemon
	// sessions is the Daemon's list, most recently updated first, and
	// selected the ID of the open one ("" before the first message of a new
	// conversation).
	sessions *ui.Signal[[]contract.SessionInfo]
	selected *ui.Signal[string]
	// request is the latest request of the list.
	request uint64
	// byID holds the conversations opened or followed so far, by Session ID,
	// most of them let go. followed changes each time one is added, so a view
	// that reads a conversation of byID follows it in the map's place.
	byID     map[string]*conversation
	followed *ui.Signal[int]
}

// newConversations returns the conversations before the Daemon listed any.
func newConversations(d *daemon) *conversations {
	return &conversations{
		daemon:   d,
		sessions: ui.NewSignalFunc([]contract.SessionInfo(nil), nil),
		selected: ui.NewSignal(""),
		byID:     map[string]*conversation{},
		followed: ui.NewSignal(0),
	}
}

// current returns the open conversation, or nil for a new one with no Session
// yet. A binding that calls it follows which one is open.
func (c *conversations) current() *conversation {
	return c.byID[c.selected.Get()]
}

// currentID is the ID of the open conversation, and "" while none is open. It
// is the key what shows one conversation is made anew by.
func (c *conversations) currentID() string {
	if cv := c.current(); cv != nil {
		return cv.id
	}
	return ""
}

// running reports whether a Run goes in the open conversation. A binding
// that calls it follows the conversation and its Events.
func (c *conversations) running() bool {
	cv := c.current()
	return cv != nil && cv.state().Run().Running
}

// session finds a Session of the list by its ID.
func (c *conversations) session(id string) (contract.SessionInfo, bool) {
	for _, s := range c.sessions.Get() {
		if s.ID == id {
			return s, true
		}
	}
	return contract.SessionInfo{}, false
}

// runs reports whether a Run goes in a conversation. It reads both sources
// because the list and the first events of a Run can reach the window in either
// order.
func (c *conversations) runs(id string) bool {
	cv := c.byID[id]
	return c.listedRunning(id) || cv != nil && cv.state().Run().Running
}

// menuRunning is runs for a menu, whose entries follow it.
func (c *conversations) menuRunning(id string) func() bool {
	return ui.NewMemo(func() bool { return c.runs(id) }).Get
}

// rename gives a conversation another title: in the list at once, and at the
// Daemon. refused is called when the Daemon does not take it.
func (c *conversations) rename(id, title string, refused func(err error)) {
	sessions := slices.Clone(c.sessions.Peek())
	for i := range sessions {
		if sessions[i].ID == id {
			sessions[i].Title = title
		}
	}
	c.sessions.Set(sessions)
	tell(c.daemon, func(daemon Backend, ctx context.Context) error {
		return daemon.Rename(ctx, id, title)
	}, func(err error) {
		if err != nil {
			refused(err)
		}
	})
}
