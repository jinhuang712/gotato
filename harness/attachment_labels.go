package harness

import (
	"context"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/keylock"
	"github.com/jinhuang712/gotato/models"
)

// fileLabels gives the files of each Session's messages their labels. A Client
// numbers a file by the messages it happens to see, so only here, where every
// message comes by, is it known whether a label is taken.
type fileLabels struct {
	// turns lets one message of a Session be numbered at a time.
	turns keylock.Locks

	mu sync.Mutex
	// given are the files numbered here, by Session. Their messages may wait for
	// a Run, or for their turn to start one, and stand in no Record yet.
	given map[string][]contract.Attachment
}

func newFileLabels() fileLabels { return fileLabels{given: map[string][]contract.Attachment{}} }

// of is the files numbered here for a Session.
func (l *fileLabels) of(session string) []contract.Attachment {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.given[session])
}

// add notes files under the labels they got.
func (l *fileLabels) add(session string, files []contract.Attachment) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range files {
		known := func(other contract.Attachment) bool { return other.Label == f.Label && other.Path == f.Path }
		if !slices.ContainsFunc(l.given[session], known) {
			l.given[session] = append(l.given[session], contract.Attachment{Label: f.Label, Path: f.Path})
		}
	}
}

// forget lets go of a deleted Session.
func (l *fileLabels) forget(session string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.given, session)
}

// handedOver is the files of one message as the model is told of them, with the
// label each got by the one its Client gave it.
type handedOver struct {
	files  []contract.Attachment
	labels map[string]string
}

// join returns the message of a text and its files, under the labels they got.
func (o handedOver) join(text string) string {
	if len(o.files) == 0 {
		return text
	}
	return contract.JoinAttachments(contract.RenameMarks(text, o.labels), o.files)
}

// number gives the files of a message for the Session id labels that no other
// file of the Session has.
func (h *Harness) number(ctx context.Context, id string, files []contract.Attachment) (handedOver, error) {
	if len(files) == 0 {
		return handedOver{}, nil
	}
	defer h.labels.turns.Lock(id)()
	events, err := h.runner.Events(ctx, id)
	if err != nil {
		return handedOver{}, err
	}
	labels := contract.Renumber(files, append(filesIn(events), h.labels.of(id)...))
	numbered := slices.Clone(files)
	for i := range numbered {
		numbered[i].Label = labels[numbered[i].Label]
	}
	h.labels.add(id, numbered)
	return handedOver{files: numbered, labels: labels}, nil
}

// filesIn is the files of every message in a Session's Events, also of those the
// Session went back past, which the person may turn to again.
func filesIn(events []core.Event) []contract.Attachment {
	var files []contract.Attachment
	take := func(messages ...models.Message) {
		for _, message := range messages {
			if message.Role == models.RoleUser {
				_, named := contract.SplitAttachments(models.TextOf(message))
				files = append(files, named...)
			}
		}
	}
	for _, event := range events {
		switch e := event.(type) {
		case core.SessionCreated:
			take(e.Messages...)
		case core.SegmentClosed:
			// A fork has the messages from before its history in Segments alone.
			take(e.Segment.Messages...)
		case core.MessageCommitted:
			take(e.Message)
		}
	}
	return files
}
