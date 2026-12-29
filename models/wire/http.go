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
	attemptCtx, attemptCancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, c.conn.Endpoint, bytes.NewReader(body))
	if err != nil {
		attemptCancel()
		return nil, err
	}
	req.Header = header.Clone()
	response, err := c.httpClient.Do(req)
	if err != nil {
		attemptCancel()
		return nil, Failure{Message: transportMessage, Err: err}
	}
	guarded := newIdleReader(response.Body, c.streamIdleTimeout(), attemptCancel)
	reply := replyBody{Reader: bufio.NewReader(guarded), Closer: guarded}
	status := response.StatusCode
	if status >= 200 && status < 300 {
		if !reply.startsWithJSONObject() {
			if ctx.Err() == nil && guarded.timedOut.Load() {
				attemptCancel()
				_ = response.Body.Close()
				return nil, Failure{Message: streamInterruptedMessage, Err: errStreamIdle}
			}
			return reply, nil
		}
		// A 2xx whose body is a JSON object, not a stream of events, is a
		// provider's error told with a success status.
		status = 0
	}
	defer func() {
		attemptCancel()
		_ = response.Body.Close()
	}()
	return nil, refusalFrom(status, response.Header, reply)
}

func refusalFrom(status int, header http.Header, reply replyBody) Failure {
	if status >= 300 && status < 400 {
		return Failure{Status: status, Message: redirectMessage, Header: header, Err: errors.New("redirected to " + header.Get("Location"))}
	}
	refusal := readErrorBody(reply)
	refusal.Status, refusal.Header = status, header
	return refusal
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
