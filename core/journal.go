package core

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// finalWriteTimeout bounds the Run's last writes, which are made under a
// context detached from the caller's cancellation.
const finalWriteTimeout = 10 * time.Second

// finalContext returns a context for a write that must happen although ctx
// ended: it keeps ctx's values, drops its cancellation, and is bounded.
func finalContext(ctx context.Context) (context.Context, context.CancelFunc) {
	// [DATA-LOSS] the Run's last writes still happen when its caller canceled, and a stalled Journal cannot hold them for good.
	return context.WithTimeoutCause(context.WithoutCancel(ctx), finalWriteTimeout, errFinalWriteTimeout)
}

// replyPartEvery and replyPartBytes bound how much of a streaming reply a
// crash can lose: a ReplyPartKept is stored every second, or as soon as this
// many bytes have streamed, whichever is first.
const (
	replyPartEvery = time.Second
	replyPartBytes = 4096
)

// memoryJournal numbers the Events of a Session whose Transcript keeps none.
type memoryJournal struct {
	mu   sync.Mutex
	last uint64
}

func (j *memoryJournal) Write(_ context.Context, events []Event) ([]Event, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]Event, len(events))
	for i, event := range events {
		j.last++
		out[i] = withNumber(event, j.last)
	}
	return out, nil
}

// journalError turns a failed write into the Run's error. A conflict and a
// store failure keep their code; a Session that was deleted under the Run is
// not_found, an error of a Run that ran, which no retry can cure; anything
// else is a store failure.
func journalError(err error) *models.RuntimeError {
	var runtimeErr *models.RuntimeError
	if errors.As(err, &runtimeErr) && (runtimeErr.Code == models.CodeConflict || runtimeErr.Code == models.CodeStoreFailure) {
		return runtimeErr
	}
	if errors.As(err, &runtimeErr) && runtimeErr.Code == models.CodeNotFound {
		gone := runtimeError(models.CodeNotFound, "Journal", "the Session was deleted while the Run was going on", err)
		gone.NotRun, gone.Retryable = false, false
		return gone
	}
	// [SECURITY] a Journal's error can carry a DSN, a path or a secret, and Message reaches clients.
	return runtimeError(models.CodeStoreFailure, "Journal", PublicText(err, "cannot write the Run's Events"), err)
}
