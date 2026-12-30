package window

import (
	"context"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// conversations is the Sessions the Daemon lists, the one that is open, and
// what the window follows of each. Like all of the window's state, it is read
// and written on the UI thread only.
type conversations struct {
	daemon *daemon
	// sessions is the Daemon's list, most recently updated first, and
	// selected the ID of the open one ("" before the first message of a new
	// conversation).
	sessions *mirror[[]contract.SessionInfo]
	selected *ui.Signal[string]
	// doors are the cards of sub-agents that the person went through to the open
	// conversation, the first one first. There are none for one of the list.
	doors *ui.Signal[[]agentDoor]
	// byID holds the conversations opened or followed so far, by Session ID,
	// most of them let go. followed changes each time one is added, so a view
	// that reads a conversation of byID follows it in the map's place.
	byID     map[string]*conversation
	followed *ui.Signal[int]
	// sends are the messages sent from here whose arrival is not known yet.
	sends *submissions
	// deleted is called for a conversation that is followed and that the Daemon
	// has no more.
	deleted func(id string)
	// onQueued links a queued request to its MessageID, onDropped clears a
	// dropped queued message's pending attachment entry, and onListed fires
	// only after a full Sessions() response from the Daemon (never convs.add).
	onQueued  func(request string, message models.MessageID)
	onDropped func(message models.MessageID)
	onListed  func(list []contract.SessionInfo)
}

// newConversations returns the conversations before the Daemon listed any.
func newConversations(d *daemon, sends *submissions, deleted func(id string)) *conversations {
	c := &conversations{
		daemon:   d,
		deleted:  deleted,
		selected: ui.NewSignal(""),
		doors:    ui.NewSignalFunc[[]agentDoor](nil, slices.Equal[[]agentDoor]),
		byID:     map[string]*conversation{},
		followed: ui.NewSignal(0),
		sends:    sends,
	}
	// [LIMITATION] a list that could not be read stays as it was, and is asked for again with the next notice.
	c.sessions = newMirror(d, always(Backend.Sessions), func(err error) {
		if err == nil && c.onListed != nil {
			c.onListed(c.sessions.Peek())
		}
	})
	return c
}

// current returns the open conversation, or nil for a new one with no Session
// yet. A binding that calls it follows which one is open.
func (c *conversations) current() *conversation {
	return c.byID[c.selected.Get()]
}

// currentPeek returns the open conversation without subscribing to selected.
func (c *conversations) currentPeek() *conversation {
	return c.byID[c.selected.Peek()]
}

// stopping reports whether the open conversation's Run is already stopping.
func (c *conversations) stopping() bool {
	cv := c.current()
	return cv != nil && cv.stopping()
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
	return cv != nil && cv.run().Running
}

// session finds a Session by its ID, in the list or among the sub-agents of the
// conversations, which the list leaves out.
func (c *conversations) session(id string) (contract.SessionInfo, bool) {
	for _, s := range c.sessions.Get() {
		if s.ID == id {
			return s, true
		}
	}
	h, _, ok := c.agent(id)
	return h.SessionInfo, ok
}

// runs reports whether a Run goes in a conversation. It reads both sources
// because the list and the first events of a Run can reach the window in either
// order.
func (c *conversations) runs(id string) bool {
	cv := c.byID[id]
	return c.listedRunning(id) || cv != nil && cv.run().Running
}

// menuRunning is runs for a menu, whose entries follow it.
func (c *conversations) menuRunning(id string) func() bool {
	return ui.NewMemo(func() bool { return c.runs(id) }).Get
}

// add lists a conversation that the Daemon made, before those it lists, unless
// the list has it already.
func (c *conversations) add(info contract.SessionInfo) {
	c.sessions.learn(func(list []contract.SessionInfo) []contract.SessionInfo {
		if slices.ContainsFunc(list, func(s contract.SessionInfo) bool { return s.ID == info.ID }) {
			return list
		}
		return append([]contract.SessionInfo{info}, list...)
	})
}

// changed is a change of what the list says of one conversation, which shows at
// once: edit makes it, and send has the Daemon make it.
func changed(id string, edit func(s *contract.SessionInfo), send func(daemon Backend, ctx context.Context) error) change[[]contract.SessionInfo] {
	return change[[]contract.SessionInfo]{key: id, show: func(list []contract.SessionInfo) []contract.SessionInfo {
		list = slices.Clone(list)
		for i := range list {
			if list[i].ID == id {
				edit(&list[i])
			}
		}
		return list
	}, send: send}
}

// rename gives a conversation another title. refused is called when the Daemon
// does not take it.
func (c *conversations) rename(id, title string, refused func(err error)) {
	c.sessions.change(changed(id, func(s *contract.SessionInfo) { s.Title = title }, func(daemon Backend, ctx context.Context) error {
		return daemon.Rename(ctx, id, title)
	}), func(err error) {
		if err != nil {
			refused(err)
		}
	})
}
