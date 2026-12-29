package wire

import (
	"bufio"
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// defaultStreamIdleTimeout bounds silence between consecutive bytes on an open
// provider stream, including keepalive comments. Override with WithStreamIdleTimeout.
// [LIVENESS] a stalled provider stream cannot hold a Run open indefinitely after headers arrive.
const defaultStreamIdleTimeout = 5 * time.Minute

// errStreamIdle marks a stream closed by the transport inactivity bound.
var errStreamIdle = errors.New("stream idle timeout")

// idleReader cancels the attempt context and closes body at most once if a
// single Read receives no bytes within limit.
type idleReader struct {
	body      io.ReadCloser
	limit     time.Duration
	cancel    context.CancelFunc
	timedOut  atomic.Bool
	closeOnce sync.Once
	closeErr  error
}

func newIdleReader(body io.ReadCloser, limit time.Duration, cancel context.CancelFunc) *idleReader {
	return &idleReader{body: body, limit: limit, cancel: cancel}
}

func (r *idleReader) Read(p []byte) (int, error) {
	if r.limit <= 0 {
		return r.body.Read(p)
	}
	timer := time.AfterFunc(r.limit, func() {
		r.timedOut.Store(true)
		_ = r.Close()
	})
	n, err := r.body.Read(p)
	timer.Stop()
	if err != nil && r.timedOut.Load() {
		return n, errStreamIdle
	}
	return n, err
}

func (r *idleReader) Close() error {
	r.closeOnce.Do(func() {
		if r.cancel != nil {
			r.cancel()
		}
		r.closeErr = r.body.Close()
	})
	return r.closeErr
}

// stream is the one stream loop of every wire API. It reads the reply of a
// call and hands each event to the Decoder of the wire. Nothing under it reads
// the bytes of the reply, so what a cut becomes is one rule for any wire.
type stream struct {
	call    *call
	body    io.ReadCloser
	reader  *bufio.Reader
	decoder Decoder

	queue []models.ModelEvent
	// failure is why the reply broke off, or nil. It is settled once the queue
	// is drained: what a reply used is told before its failure, also when the
	// request is sent again.
	failure *Failure
	// end is how the reply ended, returned once the queue is drained and by
	// every Recv after: io.EOF when it is complete, or the failure. It is nil
	// while the reply goes on.
	end error
}

func newStream(call *call, body io.ReadCloser) *stream {
	s := &stream{call: call}
	s.follow(body)
	return s
}

// follow starts reading a reply from its beginning, and forgets what was read
// of the one before.
func (s *stream) follow(body io.ReadCloser) {
	s.body = body
	s.reader = bufio.NewReader(body)
	s.decoder = s.call.request.NewDecoder()
	s.queue, s.failure = nil, nil
}

// Recv returns the next event. Events the Decoder returned with a failure are
// delivered before it. When ctx ends while Recv waits for the provider, the
// call ends with it.
func (s *stream) Recv(ctx context.Context) (models.ModelEvent, error) {
	if len(s.queue) == 0 && s.end == nil {
		release := s.call.endWith(ctx)
		defer release()
	}
	for len(s.queue) == 0 {
		switch {
		case s.end != nil:
			return models.ModelEvent{}, s.end
		case s.failure != nil:
			s.recover(*s.failure)
		default:
			s.read()
		}
	}
	event := s.queue[0]
	s.queue = s.queue[1:]
	event.Usage = s.call.counted(event.Usage)
	if event.Kind != models.ModelEventKindUsage {
		s.call.delivered = true
	}
	return event, nil
}

// read reads one event and settles what becomes of the reply. A reply that
// failed, whether it was cut off or its provider said so, is one Failure of the
// call, like a refusal; any other error is final.
func (s *stream) read() {
	if s.end = s.call.over(); s.end != nil {
		return
	}
	done, err := s.next()
	if failure, ok := errors.AsType[Failure](err); ok {
		s.failure = &failure
		return
	}
	if done && err == nil {
		s.drain()
		err = io.EOF
	}
	s.end = err
}

// The most that is read, and waited for, after a reply that is complete: the
// closing words of a stream. A new connection costs about as long.
const (
	drainBytes = 4 << 10
	drainTime  = 50 * time.Millisecond
)

// drain reads what is left of the body once the reply is complete. A connection
// whose body was read to its end serves the next Turn; any other is closed, and
// the next Turn dials and shakes hands again.
//
// [LIVENESS] a provider that leaves the stream open holds the reply back no longer than drainTime.
func (s *stream) drain() {
	enough := time.AfterFunc(drainTime, func() { s.call.end(context.Canceled) })
	defer enough.Stop()
	_, _ = io.CopyN(io.Discard, s.reader, drainBytes)
}

// next reads one event and hands it to the Decoder. A body that ends is told to
// the Decoder, which may know that the reply was complete; if it does not, the
// reply was cut off.
func (s *stream) next() (done bool, err error) {
	event, end := readSSEEvent(s.reader)
	if errors.Is(end, io.EOF) {
		event = SSEEvent{End: true}
	} else if end != nil {
		return false, cutOff(end)
	}
	events, done, err := s.decoder.Decode(event)
	queued := len(s.queue)
	s.queue = append(s.queue, events...)
	s.call.client.writer.seal(s.queue[queued:])
	if event.End && !done && err == nil {
		err = cutOff(end)
	}
	return done, err
}

// cutOff is what the error that ended a body becomes: the Failure of a reply cut
// off, or the error itself when the reply broke a rule of the stream.
//
// [FAILURE-CLASS] the cause keeps the text but not the chain: an Error that unwrapped to io.EOF would read as a clean end.
func cutOff(end error) error {
	if _, broken := errors.AsType[*models.RuntimeError](end); broken {
		return end
	}
	return Failure{Message: streamInterruptedMessage, Err: errors.New(end.Error())}
}

// recover goes on with the reply to the request sent again, or ends the stream
// with what the failure becomes.
func (s *stream) recover(failure Failure) {
	if s.end = s.call.again(failure); s.end != nil {
		return
	}
	_ = s.body.Close()
	body, err := s.call.connect()
	if err != nil {
		s.end = err
		return
	}
	s.follow(body)
}

// Close ends the call, and the connection with it. Closing twice is safe.
func (s *stream) Close() error {
	s.call.end(context.Canceled)
	return nil
}
