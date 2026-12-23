package wire

import (
	"bufio"
	"context"
	"errors"
	"io"

	"github.com/jinhuang712/gotato/models"
)

// stream is the one stream loop of every wire API. It reads the reply of a
// call and hands each event to the Decoder of the wire. Nothing under it reads
// the bytes of the reply, so what a cut becomes is one rule for any wire.
type stream struct {
	call    *call
	body    io.ReadCloser
	reader  *bufio.Reader
	decoder Decoder

	queue []models.ModelEvent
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
	s.queue = nil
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
		if s.end != nil {
			return models.ModelEvent{}, s.end
		}
		s.read()
	}
	event := s.queue[0]
	s.queue = s.queue[1:]
	s.call.delivered = true
	return event, nil
}

// read reads and decodes one event. A body that ends is told to the Decoder,
// which may know that the reply was complete; if it does not, the reply was
// cut off.
func (s *stream) read() {
	if s.end = s.call.over(); s.end != nil {
		return
	}
	event, err := readSSEEvent(s.reader)
	if err == nil {
		s.decode(event)
		return
	}
	if errors.Is(err, io.EOF) {
		s.decode(SSEEvent{End: true})
		if s.end != nil {
			return
		}
	}
	if _, final := errors.AsType[*models.RuntimeError](err); final {
		s.end = err
		return
	}
	s.recover(err)
}

// decode hands one event to the Decoder and takes what it yields. An error the
// stream carried is not a cut: it ends the reply, classified, so an overflow
// is reported as one.
func (s *stream) decode(event SSEEvent) {
	events, done, err := s.decoder.Decode(event)
	s.queue = append(s.queue, events...)
	if failure, ok := errors.AsType[Failure](err); ok {
		err = s.call.client.fail(failure)
	}
	if done && err == nil {
		err = io.EOF
	}
	s.end = err
}

// recover goes on with a reply sent again after a cut, or ends the stream with
// the failure the cut becomes.
func (s *stream) recover(cut error) {
	// [FAILURE-CLASS] the cause keeps the text but not the chain: an Error that unwrapped to io.EOF would read as a clean end.
	failure := Failure{Message: streamInterruptedMessage, Err: errors.New(cut.Error())}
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
