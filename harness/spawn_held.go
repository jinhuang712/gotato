package harness

import (
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/core"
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

// heldReport is a report that its parent has not read yet: it is being sent, it
// waits in the queue of the parent's Run in flight, or that queue was full.
type heldReport struct {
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

// holdReport keeps the report for as long as its parent has not read it.
func (o *orchState) holdReport(key report, status core.RunStatus, text string) {
	o.mu.Lock()
	o.held[key] = &heldReport{status: status, text: text, seen: map[models.MessageID]messageFate{}}
	o.mu.Unlock()
}

// releaseReport lets go of a report that was read, or that will not be sent
// again before the parent's next Run ends.
func (o *orchState) releaseReport(key report) {
	o.mu.Lock()
	delete(o.held, key)
	o.mu.Unlock()
}

// reportWaits reports whether a queue is known to have the report now, or its
// parent read it a moment ago.
func (o *orchState) reportWaits(key report) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	held := o.held[key]
	return held != nil && held.message != "" && !held.unsure
}

// reportQueued notes the message that carries the report, and says what became
// of it so far.
func (o *orchState) reportQueued(key report, message models.MessageID) messageFate {
	o.mu.Lock()
	defer o.mu.Unlock()
	held := o.held[key]
	if held == nil {
		// The helper was detached or deleted meanwhile, so nobody asks for it again.
		return messageRead
	}
	// [CONCURRENCY] the Run may take the message before Send returned its ID here.
	fate := held.seen[message]
	if fate == messageWaits {
		held.message = message
	}
	return fate
}

// messageLeft notes that a message left the queue of the Session parent, and
// returns the report that it carried, or nil. One that was not read is in no
// queue any more, and stays held.
func (o *orchState) messageLeft(parent string, message models.MessageID, fate messageFate) (report, *heldReport) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for key, held := range o.held {
		switch {
		case key.parent != parent:
		case held.message == message:
			if fate == messageDropped {
				held.message = ""
			}
			return key, held
		case held.message == "":
			held.seen[message] = fate
		}
	}
	return report{}, nil
}

// doubtReports notes that the watch missed Events, and lists the Sessions that
// have not read a report.
func (o *orchState) doubtReports() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	parents := map[string]bool{}
	for key, held := range o.held {
		held.unsure = true
		parents[key.parent] = true
	}
	return slices.Collect(maps.Keys(parents))
}

// forgetReports lets go of every report from or to a deleted Session. The caller
// holds mu.
func (o *orchState) forgetReports(id string) {
	for key := range o.held {
		if key.parent == id || key.child == id {
			delete(o.held, key)
		}
	}
}

// messageLeft acts on a message that left the queue of the Session parent: a
// report that was read is marked, and one that was dropped is sent again.
func (h *Harness) messageLeft(parent string, message models.MessageID, fate messageFate) {
	key, held := h.orch.messageLeft(parent, message, fate)
	if held == nil {
		return
	}
	// [LIVENESS] the watch reads every Session, so no store is written and no Run started on it.
	h.orch.wg.Go(func() {
		if fate == messageRead {
			h.markNotified(key.child)
			h.orch.releaseReport(key)
			return
		}
		h.deliverNotify(key.child, key.parent, held.status, held.text)
	})
}
