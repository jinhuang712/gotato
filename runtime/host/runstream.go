package host

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/store"
)

// runStream is the Run's stream of a StreamRun: it is handed the Subscription
// as soon as the Run holds its Session.
type runStream struct {
	ready func(core.Subscription)
	// admitted receives one value once the Run is starting: it holds its Session and has built its live Session.
	admitted chan struct{}
	sub      core.Subscription
}

// tracker follows the Run the live Session started: its ID, which the
// Run's stream ends at.
type tracker struct {
	mu    sync.Mutex
	runID models.RunID
}

func (t *tracker) set(id models.RunID) {
	t.mu.Lock()
	t.runID = id
	t.mu.Unlock()
}

func (t *tracker) get() models.RunID {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.runID
}

// ends reports whether event is the RunEnded of the tracked Run.
func (t *tracker) ends(event core.Event) bool {
	ended, ok := event.(core.RunEnded)
	return ok && ended.RunID == t.get() && ended.RunID != ""
}

// runStreamBuffer is how many Events a Run's stream holds for its reader.
const runStreamBuffer = 1024

// streamTo subscribes a Run's stream to feed and hands it over. It ends at the
// RunEnded of the Run the tracker follows.
func (r *Runner) streamTo(ctx context.Context, feed *core.Feed, stream *runStream, track *tracker) error {
	if stream == nil {
		return nil
	}
	sub, err := feed.Subscribe(ctx, core.SubscribeBuffer(runStreamBuffer), core.SubscribeUntil(track.ends))
	if err != nil {
		return err
	}
	stream.sub = sub
	stream.ready(sub)
	return nil
}

// deliver reads sub until it ends and calls sink for each Event, on the
// caller's goroutine. A sink error stops delivery, not the Run.
func deliver(ctx context.Context, sub core.Subscription, sink func(core.Event) error) {
	for {
		event, err := sub.Next(ctx)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				_ = sub.Close()
			}
			return
		}
		if sink(event) != nil {
			_ = sub.Close()
			return
		}
	}
}

// loadedEvent and savedEvent build the Instance Event for a load or a save,
// with the time the store took. A failure is only flagged: the store's error
// text can name paths and hosts, and Events reach clients.
func loadedEvent(sessionID string, messages int, elapsed time.Duration, err error) SessionLoaded {
	return SessionLoaded{
		Header:    core.NewHeader(models.SessionID(sessionID), "", 0),
		Messages:  messages,
		ElapsedMS: float64(elapsed) / float64(time.Millisecond),
		Failed:    err != nil,
	}
}

func savedEvent(sessionID string, runID models.RunID, messages int, stats store.WriteStats, err error) SessionSaved {
	return SessionSaved{
		Header:    core.NewHeader(models.SessionID(sessionID), runID, 0),
		Messages:  messages,
		ElapsedMS: float64(stats.Elapsed) / float64(time.Millisecond),
		Writes:    stats.Writes,
		Failed:    err != nil,
	}
}
