package core

import (
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/models"
)

// inbox holds what waits for a Run and outlives it: the messages, and the keys
// that pause the Run. A Session makes one of its own, or is given that of its
// host (withInbox), which goes from the Session of a Run to that of the Run that
// follows it. The mu of the queue guards all of it, and is a leaf lock.
type inbox struct {
	controlQueue

	// run is the Run the keys hold now, empty between two Runs.
	run   models.RunID
	pause pauseGate
	// next is the message that a Run which follows another starts with (refill).
	next control
}

// hostInbox is an inbox as the host that owns it has it. It is an alias because
// the host names the type too (see internal/hostlink).
type hostInbox = interface {
	// Paused reports whether a key holds the Run, or is to hold the one that
	// follows it.
	Paused() bool
	// Resume is Session.Resume, at any moment: between two Runs too. It reports
	// whether the Run named had a say.
	Resume(runID models.RunID, key string) (PauseState, bool)
	// Empty removes all that waits, once no Run is to come for it, and returns
	// the messages.
	Empty() []Queued
	// Waiting returns the IDs of the messages that wait, in order.
	Waiting() []models.MessageID
	// Keep returns and removes the waiting messages whose IDs are absent from ids.
	Keep(ids []models.MessageID) []Queued
}

// begin says that the Run runID goes, under the keys that wait for it.
func (b *inbox) begin(runID models.RunID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.run = runID
}

// end says that the Run writes its end, and its keys go with it.
func (b *inbox) end() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.run, b.pause = "", pauseGate{}
}

// handOver is end, except that the keys which still hold the Run stay for the one
// that follows with its messages.
func (b *inbox) handOver() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.run, b.pause = "", newPauseGate(b.pause.handOver(b.run))
}

// settle reports whether messages are left, for a Run that follows. With none,
// no Run follows, and the keys go too.
func (b *inbox) settle() (follows bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.items) == 0 {
		b.pause = pauseGate{}
	}
	return len(b.items) > 0
}

// refill readies the inbox for a Run. The notices that waited elsewhere come
// first. Of the messages that the Run before left, the first is what this one
// starts with, and the others wait in the order they had: among the Steers while
// there is room and then among the FollowUps, which a Run takes after the
// Steers. It returns those that no queue has room for.
func (b *inbox) refill(notices []control) (rest []control) {
	b.mu.Lock()
	defer b.mu.Unlock()
	left := b.split(isMessage)
	for _, c := range notices {
		if !b.put(c, kindNotice) {
			rest = append(rest, c)
		}
	}
	for i, c := range left {
		if c.source == MessageSourceInterrupt {
			// No model call is in flight to cut short.
			c.source = MessageSourceSteer
		}
		switch {
		case i == 0:
			b.next = c
		case !b.put(c, kindSteer) && !b.put(c, kindFollowUp):
			rest = append(rest, c)
		}
	}
	return rest
}

// takeNext takes the message the Run starts with.
func (b *inbox) takeNext() control {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := b.next
	b.next = control{}
	return next
}

func (b *inbox) Empty() []Queued {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pause = pauseGate{}
	return queuedOf(b.split(everyControl))
}

func (b *inbox) Waiting() (ids []models.MessageID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.items {
		ids = append(ids, c.message.ID)
	}
	return ids
}

func (b *inbox) Keep(ids []models.MessageID) []Queued {
	return queuedOf(b.drain(func(c control) bool { return !slices.Contains(ids, c.message.ID) }))
}

// queuedOf converts the removed entries to the messages the host sees.
func queuedOf(taken []control) (out []Queued) {
	for _, c := range taken {
		out = append(out, Queued{Message: c.message, Source: c.source, number: c.number})
	}
	return out
}

// hold pauses the Run going under key. It reports false when that is not the
// one runID names; an empty runID names any.
func (b *inbox) hold(runID models.RunID, key string) (PauseState, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run == "" || (runID != "" && runID != b.run) {
		return PauseState{}, false
	}
	b.pause.hold(key)
	return b.stateLocked(), true
}

func (b *inbox) Resume(runID models.RunID, key string) (PauseState, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, held := b.pause.keys[key][runID]; !held && (runID == "" || runID != b.run) {
		return PauseState{}, false
	}
	b.pause.release(key)
	return b.stateLocked(), true
}

func (b *inbox) Paused() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pause.resumed != nil
}

// pauseState is how the pause of the Run going stands now.
func (b *inbox) pauseState() PauseState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stateLocked()
}

// stateLocked is pauseState, zero between two Runs. The caller holds mu.
func (b *inbox) stateLocked() PauseState {
	if b.run == "" {
		return PauseState{}
	}
	return PauseState{RunID: b.run, Keys: slices.Sorted(maps.Keys(b.pause.keys)), Waiting: b.pause.waiting}
}

// await says that the Run waits, when it is paused, and returns the channel that
// closes as it is resumed, nil when it is not paused.
func (b *inbox) await() (resumed <-chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pause.waiting = b.pause.resumed != nil
	return b.pause.resumed
}

// stopWaiting says that the paused Run waits no more, since it is to end.
func (b *inbox) stopWaiting() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pause.waiting = false
}
