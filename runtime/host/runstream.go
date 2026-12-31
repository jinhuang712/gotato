package host

import (
	"context"
	"errors"
	"io"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// runStream is the stream of a StreamRun, and nil for a Run that nobody
// streams. The Run's goroutine sets it up; the caller's reads it once started is
// closed or the Run has returned.
type runStream struct {
	// started is closed once the Run is starting: it holds its Session and has
	// built its live Session.
	started chan struct{}
	sub     core.Subscription
	// read holds the Events that awaitStart read, for next.
	read []core.Event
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

// awaitStart reads the stream up to the run_started of the Run, and reports
// whether it came. The stream follows the Session from its claim on, and one that
// ends before is of a Run whose first write failed: nothing of it is delivered.
func (s *runStream) awaitStart(ctx context.Context) bool {
	for {
		event, err := s.sub.Next(ctx)
		if err != nil {
			s.read = nil
			return false
		}
		s.read = append(s.read, event)
		if event.Kind() == core.EventKindRunStarted {
			return true
		}
	}
}

// next returns the Events that awaitStart read, and then those of the
// Subscription.
func (s *runStream) next(ctx context.Context) (core.Event, error) {
	if len(s.read) == 0 {
		return s.sub.Next(ctx)
	}
	event := s.read[0]
	s.read = s.read[1:]
	return event, nil
}

// deliver reads the stream until it ends and calls sink for each Event, on the
// caller's goroutine. A sink error stops delivery, not the Run.
func (s *runStream) deliver(ctx context.Context, sink func(core.Event) error) {
	if s.sub == nil {
		return
	}
	for {
		event, err := s.next(ctx)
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
