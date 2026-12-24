package harness

import (
	"maps"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/internal/keylock"
	"github.com/jinhuang712/gotato/models"
)

// messageFate is what became of a message in the queue of a Run.
type messageFate int

const (
	messageWaits messageFate = iota
	messageRead
	// messageDropped is one that left the queue unread, as at a Stop.
	messageDropped
)

// report is what a background helper tells its parent once its Run ended. A
// helper has one parent for life, and reports once.
type report struct {
	helper, parent string

	// comes says that a goroutine waits for the end of the helper's Run, and
	// hands over the report then.
	comes bool
	// handed says that the report is being sent, waits in the queue of the
	// parent's Run in flight, or found that queue full, and was not read yet.
	handed bool
	status core.RunStatus
	text   string
	// message is the queued message that carries the report, and empty while no
	// queue has it.
	message models.MessageID
	// unsure says that the watch missed Events, so the message may have left.
	unsure bool
	// seen is what became of the parent's messages while the report was sent.
	seen map[models.MessageID]messageFate
}

// reports holds the reports that are on their way, by helper. Whoever works on
// one keeps the pointer, and one that is no longer held here is not given: its
// helper was detached or deleted, or another gave it.
type reports struct {
	// turns lets one delivery or detach of a helper go at a time.
	turns keylock.Locks

	mu sync.Mutex
	of map[string]*report
}

func newReports() reports { return reports{of: map[string]*report{}} }

// expect adds the report of a helper whose Run just started.
func (r *reports) expect(helper, parent string) *report {
	r.mu.Lock()
	defer r.mu.Unlock()
	added := &report{helper: helper, parent: parent, comes: true}
	r.of[helper] = added
	return added
}

// take returns the report of a helper that ended, for somebody who comes across
// it.
func (r *reports) take(helper, parent string) *report {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.of[helper] == nil {
		r.of[helper] = &report{helper: helper, parent: parent}
	}
	return r.of[helper]
}

// came notes that nobody waits for the helper's Run any more.
func (r *reports) came(one *report) {
	r.mu.Lock()
	defer r.mu.Unlock()
	one.comes = false
	r.sweepLocked(one)
}

// drop takes back the report of a helper that was detached.
func (r *reports) drop(helper string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.of, helper)
}

// isDue reports whether the report is still to be given: nobody dropped it, and
// no queue is known to have it.
func (r *reports) isDue(one *report) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.of[one.helper] == one && (one.message == "" || one.unsure)
}

// hand keeps the report for as long as its parent has not read it.
func (r *reports) hand(one *report, status core.RunStatus, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	one.handed, one.status, one.text = true, status, text
	one.message, one.unsure, one.seen = "", false, map[models.MessageID]messageFate{}
}

// release lets go of a report that was read, or that will not be sent again
// before the parent's next Run ends.
func (r *reports) release(one *report) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.releaseLocked(one)
}

func (r *reports) releaseLocked(one *report) {
	one.handed, one.message = false, ""
	r.sweepLocked(one)
}

// sweepLocked forgets a report that is neither to come nor handed over; the
// caller holds mu.
func (r *reports) sweepLocked(one *report) {
	if r.of[one.helper] == one && !one.comes && !one.handed {
		delete(r.of, one.helper)
	}
}

// queued notes the message that carries the report, and says what became of it
// so far.
func (r *reports) queued(one *report, message models.MessageID) messageFate {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.of[one.helper] != one || !one.handed {
		// The helper was deleted meanwhile, so nobody asks for it again.
		return messageRead
	}
	// [CONCURRENCY] the Run may take the message before Send returned its ID here.
	fate := one.seen[message]
	if fate == messageWaits {
		one.message = message
	}
	return fate
}

// left notes that a message left the queue of the Session parent, and returns
// the report that it carried, or nil. One that was not read is in no queue any
// more, and is still to be read.
func (r *reports) left(parent string, message models.MessageID, fate messageFate) *report {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, one := range r.of {
		switch {
		case one.parent != parent || !one.handed:
		case one.message == message:
			if fate == messageDropped {
				one.message = ""
			}
			return one
		case one.message == "":
			one.seen[message] = fate
		}
	}
	return nil
}

// doubt notes that the watch missed Events, and lists the Sessions that have not
// read a report.
func (r *reports) doubt() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	parents := map[string]bool{}
	for _, one := range r.of {
		if one.handed {
			one.unsure = true
			parents[one.parent] = true
		}
	}
	return slices.Collect(maps.Keys(parents))
}

// pending is how many reports are on their way to the Session, and neither read
// nor in its queue.
func (r *reports) pending(parent string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, one := range r.of {
		if one.parent == parent && (one.comes || one.message == "") {
			n++
		}
	}
	return n
}

// forget lets go of what was handed over from or to a deleted Session. The
// report of one whose Run still ends is given: its parent waits for it.
func (r *reports) forget(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, one := range slices.Collect(maps.Values(r.of)) {
		if one.parent == id || one.helper == id {
			r.releaseLocked(one)
		}
	}
}

// reply is what a report says, for sending it again.
func (r *reports) reply(one *report) (status core.RunStatus, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return one.status, one.text
}
