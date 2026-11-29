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
	"net"
	"net/http"
	"net/url"
	"strings"
)

// socketBaseURL is the base URL of requests sent over a Unix socket; its host
// is never resolved.
const socketBaseURL = "http://daemon"

// errorBodyBytes caps how much of an error answer is read.
const errorBodyBytes = 1 << 20

// Config says where the Daemon listens. Socket wins when both are set.
type Config struct {
	// Socket is the path of the Daemon's Unix socket.
	Socket string
	// BaseURL is http://host:port, for tests and a remote Daemon.
	BaseURL string
}

// Client sends requests to one Daemon. It is safe for concurrent use.
type Client struct {
	base string
	http *http.Client
}

// New returns a Client of the Daemon cfg names.
func New(cfg Config) *Client {
	if cfg.Socket == "" {
		return &Client{base: strings.TrimRight(cfg.BaseURL, "/"), http: &http.Client{}}
	}
	socket := cfg.Socket
	var dialer net.Dialer
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		},
	}
	return &Client{base: socketBaseURL, http: &http.Client{Transport: transport}}
}

// pathOf fills the {id} of a route pattern with an escaped id.
func pathOf(pattern, id string) string {
	return strings.Replace(pattern, "{id}", url.PathEscape(id), 1)
}

// send sends one request with an optional JSON body and returns the answer
// when its status is 2xx; any other answer becomes an *Error.
func (c *Client) send(ctx context.Context, method, path string, body any) (*http.Response, error) {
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
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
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
	return e
}
