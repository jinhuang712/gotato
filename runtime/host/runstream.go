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

// runStream is the stream of a StreamRun, and nil for a Run that nobody
// streams. The Run's goroutine sets it up; the caller's reads it once started is
// closed or the Run has returned.
type runStream struct {
	// started is closed once the Run is starting: it holds its Session and has
	// built its live Session.
	started chan struct{}
	sub     core.Subscription
}

// runStreamBuffer is how many Events a Run's stream holds for its reader.
const runStreamBuffer = 1024

// follow subscribes to feed, until the Event that ends reports. It takes the
// place of what the stream followed before, which was a Session the Run could
// not claim.
func (s *runStream) follow(ctx context.Context, feed *core.Feed, ends func(core.Event) bool) error {
	if s == nil {
		return nil
	}
	s.close()
	sub, err := feed.Subscribe(ctx, core.SubscribeBuffer(runStreamBuffer), core.SubscribeUntil(ends))
	if err != nil {
		return err
	}
	s.sub = sub
	return nil
}

// start says that the Run is starting.
func (s *runStream) start() {
	if s != nil {
		close(s.started)
	}
}

// hasStarted reports whether the Run started.
func (s *runStream) hasStarted() bool {
	select {
	case <-s.started:
		return true
	default:
		return false
	}
}

// end ends the stream after what is queued for it.
func (s *runStream) end() {
	if s != nil && s.sub != nil {
		s.sub.End()
	}
}

// close ends the stream at once.
func (s *runStream) close() {
	if s.sub != nil {
		_ = s.sub.Close()
	}
}

// deliver reads the stream until it ends and calls sink for each Event, on the
// caller's goroutine. A sink error stops delivery, not the Run.
func (s *runStream) deliver(ctx context.Context, sink func(core.Event) error) {
	if s.sub == nil {
		return
	}
	for {
		event, err := s.sub.Next(ctx)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				s.close()
			}
			return
		}
		if sink(event) != nil {
			s.close()
			return
		}
	}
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
