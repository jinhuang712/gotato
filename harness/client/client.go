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
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// socketBaseURL is the base URL of requests sent over a Unix socket; its host
// is never resolved.
const socketBaseURL = "http://daemon"

// errorBodyBytes caps how much of an error answer is read.
const errorBodyBytes = 1 << 20

// writerHeader is the HTTP header carrying the live writer's advertised
// address on a 409 not_writer response.
const writerHeader = "Gotato-Writer"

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
}

const (
	// maxRedirects matches net/http's default cap for same-origin redirects.
	maxRedirects = 10
	// streamHeaderTimeout bounds waiting for SSE response headers on the
	// default remote transport.
	streamHeaderTimeout = 30 * time.Second
	// socketIdleTimeout bounds idle Unix-socket keepalive connections.
	socketIdleTimeout = 90 * time.Second
)

var sharedStreamTransport = defaultStreamTransport()

// New returns a Client of the Daemon cfg names.
func New(cfg Config) *Client {
	if cfg.Socket == "" {
		base := strings.TrimRight(cfg.BaseURL, "/")
		baseURL, _ := url.Parse(base)
		hc := &http.Client{}
		if cfg.HTTPClient != nil {
			copied := *cfg.HTTPClient
			hc = &copied
		}
		if hc.CheckRedirect == nil {
			hc.CheckRedirect = sameOriginRedirect(baseURL)
		}
		stream := *hc
		stream.Timeout = 0
		if cfg.HTTPClient == nil {
			stream.Transport = sharedStreamTransport
		}
		return &Client{
			base:       base,
			http:       hc,
			streamHTTP: &stream,
			headers:    canonicalHeaders(cfg.Headers),
		}
	}
	c := newSocketClient(newSocketDialer(cfg.Socket, nil))
	c.headers = canonicalHeaders(cfg.Headers)
	return c
}

func defaultStreamTransport() *http.Transport {
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr := base.Clone()
		tr.ResponseHeaderTimeout = streamHeaderTimeout
		return tr
	}
	return &http.Transport{ResponseHeaderTimeout: streamHeaderTimeout}
}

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
	return &Client{base: socketBaseURL, http: hc, streamHTTP: hc}
}

func sameOriginRedirect(base *url.URL) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("stopped after 10 redirects")
		}
		if !sameOrigin(base, req.URL) {
			return http.ErrUseLastResponse
		}
		return nil
	}
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

// pathOf fills the {id} of a route pattern with an escaped id.
func pathOf(pattern, id string) string {
	return strings.Replace(pattern, "{id}", url.PathEscape(id), 1)
}

// send sends one request with an optional JSON body and returns the answer
// when its status is 2xx; any other answer becomes an *Error.
func (c *Client) send(ctx context.Context, method, path string, body any) (*http.Response, error) {
	return c.sendWith(ctx, c.http, method, path, body)
}

func (c *Client) sendWith(ctx context.Context, hc *http.Client, method, path string, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("client: encode the body of %s %s: %w", method, path, err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return nil, fmt.Errorf("client: build %s %s: %w", method, path, err)
	}
	for k, vals := range c.headers {
		req.Header[k] = append([]string(nil), vals...)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("client: %s %s: %w", method, path, err)
	}
	if resp.StatusCode/100 != 2 {
		defer func() { _ = resp.Body.Close() }()
		return nil, errorOf(resp)
	}
	return resp, nil
}

// call sends one request and decodes a 2xx answer into out, when out is not
// nil.
func (c *Client) call(ctx context.Context, method, path string, body, out any) error {
	resp, err := c.send(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("client: decode the answer of %s %s: %w", method, path, err)
	}
	return nil
}

// Error is an answer of the Daemon that is not 2xx, or an error frame of a
// stream (Status 0), read from the runtime's error JSON.
type Error struct {
	Status    int    `json:"-"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	NotRun    bool   `json:"not_run"`
	Retryable bool   `json:"retryable"`
	Epoch     string `json:"record_epoch"`
	Writer    string `json:"writer"`
}

// Error reports the code and the message.
func (e *Error) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("client: %d %s", e.Status, e.Message)
	}
	return fmt.Sprintf("client: %s: %s", e.Code, e.Message)
}

// IsCode reports whether err is, or wraps, an *Error with the code.
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// errorOf reads the *Error of an answer that is not 2xx.
func errorOf(resp *http.Response) *Error {
	e := &Error{Status: resp.StatusCode}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyBytes))
	// [CONTRACT] an answer whose body is not the error JSON still names its status.
	if json.Unmarshal(data, e) != nil || e.Message == "" {
		e.Message = http.StatusText(resp.StatusCode)
	}
	e.Status = resp.StatusCode
	if e.Writer == "" {
		e.Writer = resp.Header.Get(writerHeader)
	}
	return e
}
