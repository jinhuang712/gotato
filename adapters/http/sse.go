package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/host"
)

// heldRoom is how many bytes of frames wait for the next one at most.
const heldRoom = 32 << 10

// eventStream writes server-sent events. Every method hands what it wrote to
// the network at once, through any middleware's writer that can be unwrapped.
// From start to end it also keeps itself alive: a stream on which nothing was
// written for keepAlive gets a comment, which a client skips and a proxy with an
// idle limit counts as traffic.
type eventStream struct {
	control      *http.ResponseController
	keepAlive    time.Duration
	frameTimeout time.Duration
	started      bool

	// mu guards what follows, which the keep-alive writes from a goroutine of its
	// own.
	mu sync.Mutex
	w  http.ResponseWriter
	// held are whole frames that wait for the next ones to go out with them.
	held bytes.Buffer
	// idle sends the next keep-alive.
	idle *time.Timer
	// ended is set once the answer is over.
	ended bool
}

// newEventStream is the stream that h answers a request with on w.
func (h *Handler) newEventStream(w http.ResponseWriter) *eventStream {
	return &eventStream{w: w, control: http.NewResponseController(w), keepAlive: h.keepAlive, frameTimeout: h.frameTimeout}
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
	s.limitWrite()
	s.w.WriteHeader(http.StatusOK)
	// Headers that cannot be sent end the request, as a frame does.
	_ = s.flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	// A keep-alive that cannot be written has no reader, and ends the request.
	s.idle = time.AfterFunc(s.keepAlive, func() { _ = s.write(": keepalive\n\n") })
}

// end sends what is held and stops the keep-alive. A handler calls it before it
// returns.
func (s *eventStream) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held.Len() > 0 {
		s.limitWrite()
		_ = s.sendHeld()
	}
	s.ended = true
	if s.idle != nil {
		s.idle.Stop()
	}
}

// event sends one Event.
func (s *eventStream) event(event core.Event) error {
	frame, err := frameOf(event)
	if err != nil {
		return err
	}
	return s.write("%s", frame)
}

// eventBefore is event for one that others are known to follow without a wait. It
// may be held for them, so a long history goes out in few pieces.
func (s *eventStream) eventBefore(event core.Event) error {
	frame, err := frameOf(event)
	if err != nil || s.hold(frame) {
		return err
	}
	return s.write("%s", frame)
}

// frameOf is the frame of one Event. A stored Event carries its number as the
// id, which a browser's EventSource sends back as Last-Event-ID when it
// reconnects. A delta has none: it is not a position, and what it carried ends
// up whole in a Message.
func frameOf(event core.Event) (string, error) {
	data, err := core.MarshalEvent(event)
	if err != nil {
		return "", err
	}
	var id string
	if number := event.Head().Number; number > 0 && event.Class() == core.EventClassStored {
		id = "id: " + strconv.FormatUint(number, 10) + "\n"
	}
	return fmt.Sprintf("%sevent: %s\ndata: %s\n\n", id, event.Kind(), data), nil
}

// hold keeps frame for the next write, and reports whether it had room.
func (s *eventStream) hold(frame string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held.Len()+len(frame) > heldRoom {
		return false
	}
	s.held.WriteString(frame)
	return true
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

// write sends one whole frame behind those that were held, and puts the next
// keep-alive off.
func (s *eventStream) write(format string, args ...any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// [CONCURRENCY] a keep-alive that comes due as the handler returns must not write to an answer that is over.
	if s.ended {
		return nil
	}
	s.limitWrite()
	_, _ = fmt.Fprintf(&s.held, format, args...)
	if err := s.sendHeld(); err != nil {
		return err
	}
	s.idle.Reset(s.keepAlive)
	return nil
}

// sendHeld hands the frames that are held to the network. The caller holds mu.
func (s *eventStream) sendHeld() error {
	_, err := s.held.WriteTo(s.w)
	if err != nil {
		return err
	}
	if s.held.Cap() >= heldRoom {
		// A stream that is idle after a long history keeps no room for one.
		s.held = bytes.Buffer{}
	}
	return s.flush()
}

// limitWrite gives the writes until the next flush ends the time a frame has. A
// writer that takes no deadline goes without.
//
// [LIVENESS] a write that waits for a client that reads nothing does not see the request end, and would hold the handler, its Feed and the server's Shutdown.
func (s *eventStream) limitWrite() {
	_ = s.control.SetWriteDeadline(time.Now().Add(s.frameTimeout))
}

// flush hands what was written to the network. A writer that cannot flush sends
// it when the answer ends, which is late and not wrong.
func (s *eventStream) flush() error {
	err := s.control.Flush()
	// The next frame has a time of its own, however long the stream is idle.
	_ = s.control.SetWriteDeadline(time.Time{})
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}
