// Package client is the typed Go client of the Daemon: plain HTTP with JSON
// and server-sent events, over the Daemon's Unix socket or a base URL. It
// covers the Daemon's own routes and the runtime's routes the Daemon serves,
// follows a Session's stream across dropped connections (Watch), and finds or
// starts the Daemon (Find, Start, Connect).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/sameorigin"
)

// socketBaseURL is the base URL of requests sent over a Unix socket; its host
// is never resolved.
const socketBaseURL = "http://daemon"

// Config says where the Daemon listens. Socket wins when both are set.
type Config struct {
	// Socket is the path of the Daemon's Unix socket.
	Socket string
	// BaseURL is http://host:port or https://host, for tests and a remote Daemon.
	BaseURL string
	// HTTPClient is used for BaseURL requests when non-nil (for example to
	// configure TLS, proxies, or timeouts). Streaming requests copy its
	// Transport with no request timeout so long SSE streams stay open. When
	// HTTPClient or its CheckRedirect is nil, redirects are restricted to the
	// BaseURL origin so credentials and bodies are never sent to another host.
	// Ignored when Socket is set.
	HTTPClient *http.Client
	// Headers are sent on every request (for example Authorization).
	Headers http.Header
}

// Client sends requests to one Daemon. It is safe for concurrent use.
type Client struct {
	base       string
	http       *http.Client
	streamHTTP *http.Client
	headers    http.Header
	// daemon is how the Client reaches its Daemon over a socket, and nil for
	// one with a BaseURL.
	daemon *socketDialer
}

const (
	// streamHeaderTimeout bounds waiting for SSE response headers on the
	// default remote transport.
	streamHeaderTimeout = 30 * time.Second
	// socketIdleTimeout bounds idle Unix-socket keepalive connections.
	socketIdleTimeout = 90 * time.Second
)

// sharedStreamTransport keeps the connections of every stream from a BaseURL.
var sharedStreamTransport = defaultStreamTransport()

// New returns a Client of the Daemon cfg names. A BaseURL that does not parse
// fails the first request.
func New(cfg Config) *Client {
	var c *Client
	if cfg.Socket != "" {
		c = newSocketClient(newSocketDialer(cfg.Socket, nil))
	} else {
		c = newRemoteClient(cfg)
	}
	c.headers = canonicalHeaders(cfg.Headers)
	return c
}

// newRemoteClient returns a Client whose requests go to cfg.BaseURL.
func newRemoteClient(cfg Config) *Client {
	base := strings.TrimRight(cfg.BaseURL, "/")
	hc := http.Client{}
	if cfg.HTTPClient != nil {
		hc = *cfg.HTTPClient
	}
	if hc.CheckRedirect == nil {
		hc.CheckRedirect = sameorigin.Redirects(base, func(*url.URL) error { return http.ErrUseLastResponse })
	}
	stream := hc
	stream.Timeout = 0
	if cfg.HTTPClient == nil {
		stream.Transport = sharedStreamTransport
	}
	return &Client{base: base, http: &hc, streamHTTP: &stream}
}

// defaultStreamTransport is the transport of streams from a BaseURL: the
// default one, with a bound on the wait for the headers.
func defaultStreamTransport() *http.Transport {
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr := base.Clone()
		tr.ResponseHeaderTimeout = streamHeaderTimeout
		return tr
	}
	return &http.Transport{ResponseHeaderTimeout: streamHeaderTimeout}
}

// canonicalHeaders is a copy of src under canonical names, nil for none.
func canonicalHeaders(src http.Header) http.Header {
	if len(src) == 0 {
		return nil
	}
	dst := make(http.Header, len(src))
	for k, vals := range src {
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
	return dst
}

// newSocketClient returns a Client whose requests go through d.
func newSocketClient(d *socketDialer) *Client {
	hc := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{DialContext: d.dial, IdleConnTimeout: socketIdleTimeout},
	}
	return &Client{base: socketBaseURL, http: hc, streamHTTP: hc, daemon: d}
}

// pathOf fills the {…} of a route pattern with the escaped ids, in order.
func pathOf(pattern string, ids ...string) string {
	for _, id := range ids {
		before, rest, _ := strings.Cut(pattern, "{")
		_, after, _ := strings.Cut(rest, "}")
		pattern = before + url.PathEscape(id) + after
	}
	return pattern
}

// given is a query of the pairs of name and value whose value is not empty.
func given(pairs ...string) url.Values {
	query := url.Values{}
	for pair := range slices.Chunk(pairs, 2) {
		if name, value := pair[0], pair[1]; value != "" {
			query.Set(name, value)
		}
	}
	return query
}

// withQuery is path with a query, when there is one.
func withQuery(path string, query url.Values) string {
	if len(query) == 0 {
		return path
	}
	return path + "?" + query.Encode()
}

// do sends one request with an optional JSON body through hc and returns the
// answer when its status is 2xx; any other answer becomes an *Error. A request
// that the Daemon refused because it ends is sent to the one that takes its place.
func (c *Client) do(ctx context.Context, hc *http.Client, method, path string, body any) (*http.Response, error) {
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return nil, fmt.Errorf("client: encode the body of %s %s: %w", method, path, err)
		}
	}
	resp, err := c.send(ctx, hc, method, path, data)
	if IsCode(err, contract.RuntimeCodeDraining) && c.daemon.moves() {
		return c.send(ctx, hc, method, path, data)
	}
	return resp, err
}

// send sends one request once, with the JSON of data as its body when there is
// any.
func (c *Client) send(ctx context.Context, hc *http.Client, method, path string, data []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("client: build %s %s: %w", method, path, err)
	}
	for k, vals := range c.headers {
		req.Header[k] = slices.Clone(vals)
	}
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("client: %s %s: %w", method, path, err)
	}
	if resp.StatusCode/100 != 2 {
		defer func() { _ = resp.Body.Close() }()
		return nil, c.heard(errorOf(resp))
	}
	return resp, nil
}

// heard takes note of what the Daemon said in err, which it returns: after the
// word that it ends, the next connection is with another one.
func (c *Client) heard(err error) error {
	if c.daemon != nil && LossOf(err) == LossDaemon {
		c.daemon.leave()
	}
	return err
}

// call sends one request whose answer holds nothing to read.
func (c *Client) call(ctx context.Context, method, path string, body any) error {
	resp, err := c.do(ctx, c.http, method, path, body)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return nil
}

// ask sends one request and returns its answer.
func (c *Client) ask[T any](ctx context.Context, method, path string, body any) (T, error) {
	var out T
	resp, err := c.do(ctx, c.http, method, path, body)
	if err != nil {
		return out, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, fmt.Errorf("client: decode the answer of %s %s: %w", method, path, err)
	}
	return out, nil
}
