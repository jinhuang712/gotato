package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/host"
)

// eventStream writes server-sent events. Every method hands what it wrote to
// the network at once, through any middleware's writer that can be unwrapped.
// From start to end it also keeps itself alive: a stream on which nothing was
// written for keepAlive gets a comment, which a client skips and a proxy with an
// idle limit counts as traffic.
type eventStream struct {
	control   *http.ResponseController
	keepAlive time.Duration
	started   bool

	// mu guards what follows, which the keep-alive writes from a goroutine of its
	// own.
	mu sync.Mutex
	w  http.ResponseWriter
	// idle sends the next keep-alive.
	idle *time.Timer
	// ended is set once the answer is over.
	ended bool
}

func newEventStream(w http.ResponseWriter, keepAlive time.Duration) *eventStream {
	return &eventStream{w: w, control: http.NewResponseController(w), keepAlive: keepAlive}
}

// start sends the status and the headers of a stream. Only the first call does
// anything.
func (s *eventStream) start() {
	if s.started {
		return
	}
	s.started = true
	header := s.w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-cache")
	// A proxy that buffers by default, such as nginx, reads this and does not.
	header.Set("X-Accel-Buffering", "no")
	s.w.WriteHeader(http.StatusOK)
	s.flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	// A keep-alive that cannot be written has no reader, and ends the request.
	s.idle = time.AfterFunc(s.keepAlive, func() { _ = s.write(": keepalive\n\n") })
}

// end stops the keep-alive. A handler calls it before it returns.
func (s *eventStream) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
	if s.idle != nil {
		s.idle.Stop()
	}
}

// event sends one Event. A stored Event carries its number as the id, which a
// browser's EventSource sends back as Last-Event-ID when it reconnects. A delta
// has none: it is not a position, and what it carried ends up whole in a
// Message.
func (s *eventStream) event(event core.Event) error {
	data, err := core.MarshalEvent(event)
	if err != nil {
		return err
	}
	var id string
	if number := event.Head().Number; number > 0 && event.Class() == core.EventClassStored {
		id = "id: " + strconv.FormatUint(number, 10) + "\n"
	}
	return s.write("%sevent: %s\ndata: %s\n\n", id, event.Kind(), data)
}

// send sends value as JSON in an event of the stream's own.
func (s *eventStream) send(name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.write("event: %s\ndata: %s\n\n", name, data)
}

// sendWithRetry is send with the wait, in milliseconds, that a browser's
// EventSource takes before it reconnects.
func (s *eventStream) sendWithRetry(name string, retryMS int64, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.write("retry: %d\nevent: %s\ndata: %s\n\n", retryMS, name, data)
}

// reconnect sends the advice to reconnect: the retry field and the data say the
// same wait, and the data says why.
func (s *eventStream) reconnect(hint *host.Reconnect) error {
	return s.sendWithRetry("reconnect", hint.RetryAfterMS, hint)
}

// write sends one whole frame, and puts the next keep-alive off.
func (s *eventStream) write(format string, args ...any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// [CONCURRENCY] a keep-alive that comes due as the handler returns must not write to an answer that is over.
	if s.ended {
		return nil
	}
	if _, err := fmt.Fprintf(s.w, format, args...); err != nil {
		return err
	}
	s.flush()
	s.idle.Reset(s.keepAlive)
	return nil
}

// flush hands what was written to the network. A writer that cannot flush sends
// it when the answer ends, which is late and not wrong.
func (s *eventStream) flush() { _ = s.control.Flush() }
