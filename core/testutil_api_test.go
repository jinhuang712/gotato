package core_test

import (
	"context"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// holdJournal is a Transcript and Journal that holds the write of the first
// Event for which hold says so, until release is closed.
type holdJournal struct {
	mu       sync.Mutex
	messages []models.Message
	events   []core.Event
	last     uint64
	hold     func(core.Event) bool
	entered  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func newHoldJournal(hold func(core.Event) bool) *holdJournal {
	return &holdJournal{hold: hold, entered: make(chan struct{}), release: make(chan struct{})}
}

func (j *holdJournal) Len() int { j.mu.Lock(); defer j.mu.Unlock(); return len(j.messages) }
func (j *holdJournal) Messages() []models.Message {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]models.Message(nil), j.messages...)
}
func (j *holdJournal) Capabilities() core.Capabilities { return core.Capabilities{Journal: j} }
func (j *holdJournal) Append(m models.Message) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.messages = append(j.messages, m)
	return nil
}
func (j *holdJournal) Write(_ context.Context, events []core.Event) ([]core.Event, error) {
	for _, e := range events {
		if j.hold != nil && j.hold(e) {
			j.once.Do(func() {
				close(j.entered)
				<-j.release
			})
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]core.Event, len(events))
	for i, e := range events {
		j.last++
		out[i] = withNumber(e, j.last)
	}
	j.events = append(j.events, out...)
	return out, nil
}
func (j *holdJournal) dropped(why core.DropWhy) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, e := range j.events {
		if d, ok := e.(core.MessageDropped); ok && d.Why == why {
			return true
		}
	}
	return false
}

func (j *holdJournal) rejected(why core.RejectWhy) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, e := range j.events {
		if d, ok := e.(core.MessageRejected); ok && d.Why == why {
			return true
		}
	}
	return false
}
