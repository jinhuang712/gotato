package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// The frames of a Session's stream that carry no Event.
const (
	frameStream    = "stream"
	frameError     = "error"
	frameReconnect = "reconnect"
)

// errMoved ends a stream whose Session started or ended a Run in another
// Daemon of the desk. It is a clean end (io.EOF), and the stream goes on where
// it is opened again.
var errMoved = fmt.Errorf("client: the stream moved to another Daemon: %w", io.EOF)

// reconnect is the advice that ends a stream.
type reconnect struct {
	Why string `json:"why"`
}

// Position is where a Session's stream resumes: after the stored Event
// number After of the Record whose epoch is Epoch. The zero Position is the
// start of the Record.
type Position struct {
	After uint64
	Epoch string
}

// Stream is a Session's stream: every stored Event after a Position, and then
// the live Events across Runs. Its methods are not for concurrent use.
type Stream struct {
	frames *frames
	epoch  string
	head   uint64
}

// streamStart is the first frame of a Session's stream.
type streamStart struct {
	RecordEpoch string `json:"record_epoch"`
	Head        uint64 `json:"head"`
}

// streamHandshakeTimeout bounds waiting for the opening "stream" SSE frame
// after HTTP 200 headers arrive.
const streamHandshakeTimeout = 30 * time.Second

// Stream opens the Session's stream from a Position. It answers an *Error
// before streaming: not_found for a Session that does not exist, and
// cannot_resume (with the current Epoch) when the Position does not fit the
// Record. It reads the first frame, so Epoch is known when it returns.
func (c *Client) Stream(ctx context.Context, session string, from Position) (*Stream, error) {
	resp, frames, err := c.openStream(ctx, streamPath(session, from))
	if err != nil {
		return nil, err
	}
	s := &Stream{frames: frames, epoch: resp.Header.Get("Record-Epoch")}
	firstCtx, cancelFirst := context.WithTimeout(ctx, streamHandshakeTimeout)
	first, err := frames.next(firstCtx)
	cancelFirst()
	if err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("client: read the first frame of the stream of %s: %w", session, err)
	}
	if first.event != frameStream {
		_ = s.Close()
		return nil, fmt.Errorf("client: the stream of %s opened with %q, not %q", session, first.event, frameStream)
	}
	var start streamStart
	if err := json.Unmarshal([]byte(first.data), &start); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("client: decode the first frame of the stream of %s: %w", session, err)
	}
	if start.RecordEpoch != "" {
		s.epoch = start.RecordEpoch
	}
	s.head = start.Head
	return s, nil
}

// Epoch returns the epoch of the Record the stream reads.
func (s *Stream) Epoch() string {
	return s.epoch
}

// Head returns the number of the last stored Event the Record held when the
// stream opened: 0 for an empty Record. A Client that wants only what happens
// after it opened ignores the stored Events up to this number.
func (s *Stream) Head() uint64 {
	return s.head
}

// Next returns the next Event. It returns io.EOF when the stream ends
// cleanly (the server closed it, or advised a reconnect), an *Error for an
// error frame, and ctx's error when ctx ends first; the Stream stays usable
// after a ctx error.
func (s *Stream) Next(ctx context.Context) (core.Event, error) {
	for {
		fr, err := s.frames.next(ctx)
		if err != nil {
			return nil, err
		}
		if fr.event == frameStream {
			continue
		}
		if end := endOf(fr); end != nil {
			_ = s.Close()
			return nil, end
		}
		event, err := core.UnmarshalEvent([]byte(fr.data))
		if err != nil {
			return nil, fmt.Errorf("client: decode the %q frame: %w", fr.event, err)
		}
		return event, nil
	}
}

// endOf is the error a frame ends the stream with, or nil for a frame that
// ends none.
func endOf(fr frame) error {
	switch fr.event {
	case frameReconnect:
		var advice reconnect
		if json.Unmarshal([]byte(fr.data), &advice) == nil && advice.Why == contract.WhyMoved {
			return errMoved
		}
		return io.EOF
	case frameError:
		e := &Error{}
		if err := json.Unmarshal([]byte(fr.data), e); err != nil {
			return fmt.Errorf("client: decode an error frame: %w", err)
		}
		return e
	}
	return nil
}

// Close ends the stream.
func (s *Stream) Close() error {
	return s.frames.close()
}
