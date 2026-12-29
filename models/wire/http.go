package wire

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
)

// post sends the request once. It returns the body of a reply that streams
// events, or a Failure that says what went wrong; any other error is a request
// that can never be sent.
func (c *Client) post(ctx context.Context, body []byte, header http.Header) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.conn.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = header.Clone()
	response, err := c.httpClient.Do(req)
	if err != nil {
		return nil, Failure{Message: transportMessage, Err: err}
	}
	guarded := newIdleReader(response.Body, c.streamIdleTimeout())
	reply := replyBody{Reader: bufio.NewReader(guarded), Closer: guarded}
	status := response.StatusCode
	if status >= 200 && status < 300 {
		if body, err, done := openReplyStream(ctx, reply, guarded); done {
			return body, err
		}
		// A 2xx whose body is a JSON object, not a stream of events, is a
		// provider's error told with a success status.
		status = 0
	}
	defer func() { _ = guarded.Close() }()
	if status >= 300 && status < 400 {
		return nil, Failure{Status: status, Message: redirectMessage, Header: response.Header, Err: errors.New("redirected to " + response.Header.Get("Location"))}
	}
	refusal := readErrorBody(reply)
	refusal.Status, refusal.Header = status, response.Header
	return nil, refusal
}

// openReplyStream inspects the start of a 2xx response to distinguish an SSE
// stream from an inline JSON error body while honoring the stream idle bound.
func openReplyStream(ctx context.Context, reply replyBody, guarded *idleReader) (io.ReadCloser, error, bool) {
	if reply.startsWithJSONObject() {
		return nil, nil, false
	}
	if ctx.Err() == nil && guarded.timedOut.Load() {
		_ = guarded.Close()
		return nil, Failure{Message: streamInterruptedMessage, Err: errStreamIdle}, true
	}
	return reply, nil, true
}

// replyBody is the body of a response, whose first bytes can be looked at.
type replyBody struct {
	*bufio.Reader
	io.Closer
}

// maxLeadingSpace is how much white space may stand before a body's first
// byte: the size of what startsWithJSONObject looks at.
const maxLeadingSpace = 256

// startsWithJSONObject reports whether the body begins with '{' after white
// space, which no event stream does: a stream begins with data:, event:, id:,
// retry: or a comment. The bytes looked at stay in the body.
func (b replyBody) startsWithJSONObject() bool {
	// [LIVENESS] one byte at a time: a Peek of many bytes would block until they arrived and stall the first event of a stream.
	for size := 1; size <= maxLeadingSpace; size++ {
		peeked, err := b.Peek(size)
		if err != nil {
			return false
		}
		switch peeked[size-1] {
		case ' ', '\t', '\r', '\n':
		case '{':
			return true
		default:
			return false
		}
	}
	return false
}
