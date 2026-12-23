package client

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// maxSSEFrameBytes caps one incoming SSE frame to protect client memory
	// while accommodating large valid events such as SessionRewound transcripts.
	maxSSEFrameBytes = 64 << 20
	// eventStreamType is the MIME type required on SSE stream responses.
	eventStreamType = "text/event-stream"
)

// frame is one server-sent event.
type frame struct {
	event string
	id    string
	data  string
}

// frameReader reads server-sent events with a per-frame size cap.
type frameReader struct {
	r        *bufio.Reader
	maxBytes int
}

// newFrameReader reads the frames of body, each of at most maxBytes.
func newFrameReader(body io.Reader, maxBytes int) *frameReader {
	return &frameReader{r: bufio.NewReader(body), maxBytes: maxBytes}
}

// next returns the next frame with an event or data, skipping comments and
// empty frames. It returns io.EOF when the body ends.
func (f *frameReader) next() (frame, error) {
	var b frameBuilder
	remaining := f.maxBytes
	for {
		line, n, err := f.line(remaining)
		if err != nil {
			return frame{}, err
		}
		remaining -= n
		switch {
		case line != "":
			b.add(line)
		case b.started():
			return b.frame(), nil
		default:
			remaining = f.maxBytes
		}
	}
}

// line returns the next line without its line end, bounded by limit bytes. A
// last line with no line end is returned before the EOF that ended the body.
func (f *frameReader) line(limit int) (string, int, error) {
	var buf []byte
	for {
		frag, err := f.r.ReadSlice('\n')
		if len(buf)+len(frag) > limit {
			return "", 0, errFrameTooLarge
		}
		buf = append(buf, frag...)
		if err == nil {
			return strings.TrimRight(string(buf), "\r\n"), len(buf), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if len(buf) > 0 && errors.Is(err, io.EOF) {
			return strings.TrimRight(string(buf), "\r\n"), len(buf), nil
		}
		return "", 0, err
	}
}

// frameBuilder collects the fields of one frame.
type frameBuilder struct {
	fr   frame
	data []string
}

// add reads one line of a frame; a comment line is skipped.
func (b *frameBuilder) add(line string) {
	if strings.HasPrefix(line, ":") {
		return
	}
	field, value, _ := strings.Cut(line, ":")
	value = strings.TrimPrefix(value, " ")
	switch field {
	case "event":
		b.fr.event = value
	case "id":
		b.fr.id = value
	case "data":
		b.data = append(b.data, value)
	}
}

// started reports whether the frame holds an event or data.
func (b *frameBuilder) started() bool {
	return b.fr.event != "" || b.data != nil
}

// frame returns the frame and starts a new one.
func (b *frameBuilder) frame() frame {
	fr := b.fr
	fr.data = strings.Join(b.data, "\n")
	*b = frameBuilder{}
	return fr
}

// read is one frame, or the error that ended the body.
type read struct {
	frame frame
	err   error
}

// frames reads the frames of a body in a goroutine of its own, so a reader
// can stop waiting when its ctx ends.
type frames struct {
	// epoch is the epoch of the Record the answer's header names, if any.
	epoch     string
	body      io.ReadCloser
	cancel    context.CancelFunc
	ch        chan read
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
	endErr    error
}

// newFrames starts reading the body of resp; cancel ends the request it answers.
func newFrames(resp *http.Response, cancel context.CancelFunc) *frames {
	f := &frames{epoch: resp.Header.Get(contract.RuntimeHeaderEpoch), body: resp.Body, cancel: cancel, ch: make(chan read), done: make(chan struct{})}
	go f.run()
	return f
}

func (f *frames) run() {
	defer close(f.ch)
	reader := newFrameReader(f.body, maxSSEFrameBytes)
	for {
		fr, err := reader.next()
		select {
		case f.ch <- read{frame: fr, err: err}:
		case <-f.done:
			return
		}
		if err != nil {
			return
		}
	}
}

// next waits for the next frame. After the body ended it keeps returning the
// error that ended it.
func (f *frames) next(ctx context.Context) (frame, error) {
	select {
	case r, ok := <-f.ch:
		if !ok {
			if f.endErr != nil {
				return frame{}, f.endErr
			}
			return frame{}, io.EOF
		}
		if r.err != nil {
			f.endErr = r.err
			return frame{}, r.err
		}
		return r.frame, nil
	case <-ctx.Done():
		return frame{}, ctx.Err()
	case <-f.done:
		return frame{}, io.EOF
	}
}

// close ends the request and the reading goroutine. It is safe to call
// concurrently or multiple times.
func (f *frames) close() error {
	f.closeOnce.Do(func() {
		close(f.done)
		f.cancel()
		f.closeErr = f.body.Close()
	})
	return f.closeErr
}

// openStream sends a GET for a server-sent-event stream that lives until the
// returned frames are closed.
func (c *Client) openStream(ctx context.Context, path string) (*frames, error) {
	streamCtx, cancel := context.WithCancel(ctx)
	resp, err := c.do(streamCtx, c.streamHTTP, http.MethodGet, path, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mediaType != eventStreamType {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("client: stream %s returned content-type %q, want %s", path, resp.Header.Get("Content-Type"), eventStreamType)
	}
	return newFrames(resp, cancel), nil
}
