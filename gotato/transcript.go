package gotato

import (
	"slices"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// check refuses a declaration that stores without what a Session needs of a
// store.
func (c Capabilities) check() error {
	if !c.Durable {
		return nil
	}
	var missing []string
	if c.Journal == nil {
		missing = append(missing, "Journal")
	}
	if c.Events == nil {
		missing = append(missing, "Events")
	}
	if c.Loaded == nil {
		missing = append(missing, "Loaded")
	}
	if len(missing) == 0 {
		return nil
	}
	return runtimeError(models.CodeInvalidArgument, "WithTranscript", "the Transcript declares Durable without "+strings.Join(missing, ", "), nil)
}

// memoryTranscript is the default Transcript: a private slice that lives and
// dies with the Session. It is safe to read while a Run appends to it, since
// Session.Transcript hands it to callers; Messages returns a copy of the
// slice.
type memoryTranscript struct {
	mu       sync.RWMutex
	messages []models.Message
}

func (t *memoryTranscript) Len() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.messages)
}

func (t *memoryTranscript) Messages() []models.Message {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return slices.Clone(t.messages)
}

func (t *memoryTranscript) Append(message models.Message) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.messages = append(t.messages, message)
	return nil
}

// Capabilities declares nothing: a Session over the default Transcript stores
// nothing.
func (t *memoryTranscript) Capabilities() Capabilities { return Capabilities{} }
