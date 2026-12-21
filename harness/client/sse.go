package client

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// frame is one server-sent event.
type frame struct {
	event string
	id    string
	data  string
}

// frameReader reads server-sent events. It reads lines of any length, since
// one frame can hold a reply's whole text.
type frameReader struct {
	r *bufio.Reader
}

// next returns the next frame with an event or data, skipping comments and
// empty frames. It returns io.EOF when the body ends.
func (f *frameReader) next() (frame, error) {
	var b frameBuilder
	for {
		line, err := f.line()
		if err != nil {
			return frame{}, err
		}
		if line != "" {
			b.add(line)
		} else if b.started() {
			return b.frame(), nil
		}
	}
}

// line returns the next line without its line end. A last line with no line
// end is returned before the error that ended the body.
func (f *frameReader) line() (string, error) {
	line, err := f.r.ReadString('\n')
	if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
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
	body   io.ReadCloser
	cancel context.CancelFunc
	ch     chan read
	done   chan struct{}
}

// newFrames starts reading body; cancel ends the request it belongs to.
func newFrames(body io.ReadCloser, cancel context.CancelFunc) *frames {
	f := &frames{body: body, cancel: cancel, ch: make(chan read), done: make(chan struct{})}
	go f.run()
	return f
}

func (f *frames) run() {
	reader := &frameReader{r: bufio.NewReader(f.body)}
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
			return frame{}, io.EOF
		}
		if r.err != nil {
			close(f.ch)
			return frame{}, r.err
		}
		return r.frame, nil
	case <-ctx.Done():
		return frame{}, ctx.Err()
	case <-f.done:
		return frame{}, io.EOF
	}
}

// close ends the request and the reading goroutine.
func (f *frames) close() error {
	select {
	case <-f.done:
		return nil
	default:
	}
	close(f.done)
	f.cancel()
	return f.body.Close()
}

// openStream sends a GET for a server-sent-event stream that lives until the
// returned frames are closed.
func (c *Client) openStream(ctx context.Context, path string) (*http.Response, *frames, error) {
	streamCtx, cancel := context.WithCancel(ctx)
	hc := c.streamHTTP
	if hc == nil {
		hc = c.http
	}
	resp, err := c.sendWith(streamCtx, hc, http.MethodGet, path, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return resp, newFrames(resp.Body, cancel), nil
}

// formatUint writes n in decimal.
func formatUint(n uint64) string {
	return strconv.FormatUint(n, 10)
}
